package db

import (
	"context"
	"strings"
)

// inInbox is the only definition of the agent inbox: an issue is waiting on an
// agent when the last thing written on it came from the user. In it, i is the
// issue and last is its latest comment, whose columns are null if there is none.
//
//   - With comments: the user wrote the latest one, whatever the status. This is
//     how agents learn that work was approved.
//   - Without comments: the user created the issue and it isn't closed.
const inInbox = `COALESCE(last.author = 'human', i.author = 'human' AND i.status <> 'closed')`

const fromIssues = `
	FROM issues i
	JOIN projects p ON p.id = i.project_id
	LEFT JOIN comments last ON last.id = (SELECT MAX(id) FROM comments WHERE issue_id = i.id)`

const summaryColumns = `
	i.id, i.project_id, p.slug, i.author, i.agent_name, i.title, i.status,
	(SELECT json_group_array(label ORDER BY label) FROM issue_labels WHERE issue_id = i.id),
	i.repo_ref, i.created_at, i.updated_at,
	(SELECT COUNT(*) FROM comments WHERE issue_id = i.id),
	(SELECT COUNT(*) FROM attachments WHERE issue_id = i.id AND draft = 0),
	COALESCE((SELECT verdict FROM comments
		WHERE issue_id = i.id AND verdict <> '' ORDER BY id DESC LIMIT 1), ''),
	CASE WHEN ` + inInbox + ` THEN 'agent' WHEN i.status = 'review' THEN 'human' ELSE '' END`

// summaryFields returns the scan targets for summaryColumns.
func summaryFields(s *IssueSummary) []any {
	return []any{
		&s.ID, &s.ProjectID, &s.ProjectSlug, &s.Author, &s.AgentName, &s.Title, &s.Status,
		listColumn{&s.Labels},
		&s.RepoRef, timeColumn{&s.CreatedAt}, timeColumn{&s.UpdatedAt},
		&s.CommentCount, &s.AttachmentCount, &s.LatestVerdict, &s.WaitingOn,
	}
}

// ListIssues returns the issues that match f, latest update first. Issues
// updated in the same second are ordered by id, newest first, so the order
// never varies between calls.
func (r *Reader) ListIssues(ctx context.Context, f IssueFilter) ([]IssueSummary, error) {
	var where []string
	var args []any
	add := func(condition string, values ...any) {
		where = append(where, condition)
		args = append(args, values...)
	}
	if f.ProjectID != 0 {
		add(`i.project_id = ?`, f.ProjectID)
	}
	if f.Status != "" {
		add(`i.status = ?`, f.Status)
	}
	if f.Label != "" {
		add(`EXISTS (SELECT 1 FROM issue_labels WHERE issue_id = i.id AND label = ?)`, f.Label)
	}
	if f.Query != "" {
		pattern := "%" + escapeLike(f.Query) + "%"
		add(`(i.title LIKE ? ESCAPE '\' OR i.body LIKE ? ESCAPE '\')`, pattern, pattern)
	}
	if f.Inbox {
		add(inInbox)
	}

	query := `SELECT ` + summaryColumns + fromIssues
	if len(where) > 0 {
		query += ` WHERE ` + strings.Join(where, ` AND `)
	}
	query += ` ORDER BY i.updated_at DESC, i.id DESC`
	if f.Limit > 0 {
		query += ` LIMIT ?`
		args = append(args, f.Limit)
	}

	rows, err := r.q.QueryContext(ctx, query, args...)
	issues, err := collect(rows, err, func(r row) (IssueSummary, error) {
		var s IssueSummary
		err := r.Scan(summaryFields(&s)...)
		return s, err
	})
	return issues, wrap(err, "list issues")
}

// escapeLike makes LIKE treat its wildcards as ordinary text. The query must
// say ESCAPE '\'.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// GetIssue returns an issue, or [ErrNotFound].
func (r *Reader) GetIssue(ctx context.Context, id int64) (Issue, error) {
	var i Issue
	err := r.q.QueryRowContext(ctx,
		`SELECT `+summaryColumns+`, i.body`+fromIssues+` WHERE i.id = ?`, id,
	).Scan(append(summaryFields(&i.IssueSummary), &i.Body)...)
	return i, wrap(err, "issue %d", id)
}

// CreateIssue adds an issue. It returns [ErrNotFound] if the project doesn't
// exist.
func (w *Writer) CreateIssue(ctx context.Context, n NewIssue) (Issue, error) {
	if n.Status == "" {
		n.Status = StatusOpen
	}
	var i Issue
	err := w.atomic(ctx, func(w *Writer) error {
		now := formatTime(w.now())
		id, err := scanID(w.q.QueryRowContext(ctx, `
			INSERT INTO issues (project_id, author, agent_name, title, status, repo_ref, body, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
			n.ProjectID, n.Author, n.AgentName, n.Title, n.Status, n.RepoRef, n.Body, now, now))
		if err != nil {
			return wrap(err, "create issue in project %d", n.ProjectID)
		}
		if err := w.addLabels(ctx, id, n.Labels); err != nil {
			return err
		}
		i, err = w.GetIssue(ctx, id)
		return err
	})
	return i, err
}

// UpdateIssue changes the fields set in u and the time of the last update, and
// returns the result. An empty u changes nothing. It returns [ErrNotFound] if
// the issue doesn't exist.
func (w *Writer) UpdateIssue(ctx context.Context, id int64, u IssueUpdate) (Issue, error) {
	if u == (IssueUpdate{}) {
		return w.GetIssue(ctx, id)
	}
	var i Issue
	err := w.atomic(ctx, func(w *Writer) error {
		res, err := w.q.ExecContext(ctx, `
			UPDATE issues SET
				title = COALESCE(?, title),
				status = COALESCE(?, status),
				repo_ref = COALESCE(?, repo_ref),
				body = COALESCE(?, body),
				updated_at = ?
			WHERE id = ?`,
			u.Title, u.Status, u.RepoRef, u.Body, formatTime(w.now()), id)
		if err := mustAffect(res, err, "update issue %d", id); err != nil {
			return err
		}
		if u.Labels != nil {
			if _, err := w.q.ExecContext(ctx, `DELETE FROM issue_labels WHERE issue_id = ?`, id); err != nil {
				return wrap(err, "replace labels of issue %d", id)
			}
			if err := w.addLabels(ctx, id, *u.Labels); err != nil {
				return err
			}
		}
		i, err = w.GetIssue(ctx, id)
		return err
	})
	return i, err
}

// addLabels stores labels exactly as given, ignoring duplicates.
func (w *Writer) addLabels(ctx context.Context, issueID int64, labels []string) error {
	list, err := jsonArray(labels)
	if err != nil {
		return wrap(err, "encode labels")
	}
	_, err = w.q.ExecContext(ctx, `
		INSERT INTO issue_labels (issue_id, label)
		SELECT DISTINCT ?, value FROM json_each(?)`, issueID, list)
	return wrap(err, "add labels to issue %d", issueID)
}

// touchIssue records that something was added to an issue.
func (w *Writer) touchIssue(ctx context.Context, id int64) error {
	res, err := w.q.ExecContext(ctx, `UPDATE issues SET updated_at = ? WHERE id = ?`, formatTime(w.now()), id)
	return mustAffect(res, err, "update time of issue %d", id)
}
