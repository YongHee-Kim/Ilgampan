package db

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

// defaultLabels are GitHub's own. Every new project gets them. Migration 2 has
// the same list for the projects that existed before labels had colours.
var defaultLabels = []IssueLabel{
	{"bug", "#d73a4a", "Something isn't working"},
	{"documentation", "#0075ca", "Improvements or additions to documentation"},
	{"duplicate", "#cfd3d7", "This issue or pull request already exists"},
	{"enhancement", "#a2eeef", "New feature or request"},
	{"invalid", "#e4e669", "This doesn't seem right"},
	{"question", "#d876e3", "Further information is requested"},
	{"wontfix", "#ffffff", "This will not be worked on"},
}

const selectLabels = `
	SELECT l.id, l.project_id, l.name, l.colour, l.description,
		(SELECT COUNT(*) FROM issue_labels WHERE label_id = l.id)
	FROM labels l`

func scanLabel(r row) (Label, error) {
	var l Label
	err := r.Scan(&l.ID, &l.ProjectID, &l.Name, &l.Colour, &l.Description, &l.IssueCount)
	return l, err
}

// ListLabels returns the labels of a project by name. An unknown project has
// none.
func (r *Reader) ListLabels(ctx context.Context, projectID int64) ([]Label, error) {
	rows, err := r.q.QueryContext(ctx, selectLabels+` WHERE l.project_id = ? ORDER BY l.name`, projectID)
	labels, err := collect(rows, err, scanLabel)
	return labels, wrap(err, "list labels of project %d", projectID)
}

// GetLabel returns a label, or [ErrNotFound].
func (r *Reader) GetLabel(ctx context.Context, id int64) (Label, error) {
	l, err := scanLabel(r.q.QueryRowContext(ctx, selectLabels+` WHERE l.id = ?`, id))
	return l, wrap(err, "label %d", id)
}

// CreateLabel adds a label to a project. It returns [ErrConflict] if the project
// has one with that name, and [ErrNotFound] if there is no such project.
func (w *Writer) CreateLabel(ctx context.Context, projectID int64, n IssueLabel) (Label, error) {
	var l Label
	err := w.atomic(ctx, func(w *Writer) error {
		id, err := scanID(w.q.QueryRowContext(ctx, `
			INSERT INTO labels (project_id, name, colour, description, created_at)
			VALUES (?, ?, ?, ?, ?) RETURNING id`,
			projectID, n.Name, n.Colour, n.Description, formatTime(w.now())))
		if err != nil {
			return wrap(err, "create label %q in project %d", n.Name, projectID)
		}
		l, err = w.GetLabel(ctx, id)
		return err
	})
	return l, err
}

// UpdateLabel changes the fields set in u, on every issue that has the label. It
// returns [ErrConflict] if the project has another label with the new name, and
// [ErrNotFound] if there is no such label.
func (w *Writer) UpdateLabel(ctx context.Context, id int64, u LabelUpdate) (Label, error) {
	var l Label
	err := w.atomic(ctx, func(w *Writer) error {
		res, err := w.q.ExecContext(ctx, `
			UPDATE labels SET
				name = COALESCE(?, name),
				colour = COALESCE(?, colour),
				description = COALESCE(?, description)
			WHERE id = ?`, u.Name, u.Colour, u.Description, id)
		if err := mustAffect(res, err, "update label %d", id); err != nil {
			return err
		}
		l, err = w.GetLabel(ctx, id)
		return err
	})
	return l, err
}

// DeleteLabel deletes a label and removes it from its issues, which their
// history shows. It returns [ErrNotFound] if there is no such label.
func (w *Writer) DeleteLabel(ctx context.Context, by Actor, id int64) error {
	return w.atomic(ctx, func(w *Writer) error {
		if _, err := w.q.ExecContext(ctx, `
			INSERT INTO issue_events (issue_id, author, agent_name, kind, old, created_at)
			SELECT il.issue_id, ?, ?, ?, l.name, ?
			FROM issue_labels il JOIN labels l ON l.id = il.label_id
			WHERE l.id = ? ORDER BY il.issue_id`,
			by.Author, by.AgentName, EventLabelRemoved, formatTime(w.now()), id); err != nil {
			return wrap(err, "add events for label %d", id)
		}
		res, err := w.q.ExecContext(ctx, `DELETE FROM labels WHERE id = ?`, id)
		return mustAffect(res, err, "delete label %d", id)
	})
}

// setLabels replaces the labels of an issue, ignoring duplicate names. It returns
// [ErrUnknownLabel] if the issue's project doesn't have one of them.
func (w *Writer) setLabels(ctx context.Context, issueID int64, names []string) error {
	names = slices.Compact(slices.Sorted(slices.Values(names)))
	list, err := jsonArray(names)
	if err != nil {
		return wrap(err, "encode labels")
	}
	if _, err := w.q.ExecContext(ctx, `DELETE FROM issue_labels WHERE issue_id = ?`, issueID); err != nil {
		return wrap(err, "replace labels of issue %d", issueID)
	}
	res, err := w.q.ExecContext(ctx, `
		INSERT INTO issue_labels (issue_id, label_id)
		SELECT i.id, l.id FROM issues i JOIN labels l ON l.project_id = i.project_id
		WHERE i.id = ? AND l.name IN (SELECT value FROM json_each(?))`, issueID, list)
	if err != nil {
		return wrap(err, "add labels to issue %d", issueID)
	}
	n, err := res.RowsAffected()
	if err == nil && n != int64(len(names)) {
		err = ErrUnknownLabel
	}
	return wrap(err, "add labels to issue %d", issueID)
}

// ListIssueEvents returns the history of an issue, oldest first.
func (r *Reader) ListIssueEvents(ctx context.Context, issueID int64) ([]IssueEvent, error) {
	rows, err := r.q.QueryContext(ctx, `
		SELECT id, author, agent_name, kind, old, new, created_at
		FROM issue_events WHERE issue_id = ? ORDER BY id`, issueID)
	events, err := collect(rows, err, func(r row) (IssueEvent, error) {
		var e IssueEvent
		err := r.Scan(&e.ID, &e.By.Author, &e.By.AgentName, &e.Kind, &e.Old, &e.New, timeColumn{&e.CreatedAt})
		return e, err
	})
	return events, wrap(err, "list events of issue %d", issueID)
}

// AddClaim records that an agent started work on an issue that already was in
// progress, such as after the user asked for changes.
func (w *Writer) AddClaim(ctx context.Context, by Actor, issueID int64) error {
	_, err := w.q.ExecContext(ctx, `
		INSERT INTO issue_events (issue_id, author, agent_name, kind, old, new, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		issueID, by.Author, by.AgentName, EventStatus, StatusInProgress, StatusInProgress, formatTime(w.now()))
	return wrap(err, "add claim of issue %d", issueID)
}

// addChanges adds an event for each difference between two states of an issue.
func (w *Writer) addChanges(ctx context.Context, by Actor, before, after Issue) error {
	add := func(kind EventKind, old, new string) error {
		_, err := w.q.ExecContext(ctx, `
			INSERT INTO issue_events (issue_id, author, agent_name, kind, old, new, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			after.ID, by.Author, by.AgentName, kind, old, new, formatTime(w.now()))
		return wrap(err, "add %s event to issue %d", kind, after.ID)
	}
	var errs []error
	if before.Title != after.Title {
		errs = append(errs, add(EventTitle, before.Title, after.Title))
	}
	if before.Body != after.Body {
		errs = append(errs, add(EventBody, before.Body, ""))
	}
	if before.RepoRef != after.RepoRef {
		errs = append(errs, add(EventRepoRef, before.RepoRef, after.RepoRef))
	}
	if before.Status != after.Status {
		errs = append(errs, add(EventStatus, string(before.Status), string(after.Status)))
	}
	if before.Assignee != after.Assignee {
		errs = append(errs, add(EventAssignee, string(before.Assignee), string(after.Assignee)))
	}
	had, has := before.LabelNames(), after.LabelNames()
	for _, name := range had {
		if !slices.Contains(has, name) {
			errs = append(errs, add(EventLabelRemoved, name, ""))
		}
	}
	for _, name := range has {
		if !slices.Contains(had, name) {
			errs = append(errs, add(EventLabelAdded, "", name))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("write the history: %w", err)
	}
	return nil
}
