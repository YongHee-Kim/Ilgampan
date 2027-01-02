package db

import (
	"context"
	"slices"
	"strconv"
	"strings"
)

// inInbox is the only definition of the agent inbox. In it, i is the issue and
// last is its latest comment, whose columns are null if there is none. An issue
// is waiting on an agent if one of these is true:
//
//   - Its latest comment is a verdict, whoever is assigned and whatever its
//     status. This is how agents learn that work was approved.
//   - It isn't assigned to the user, and the last thing written on it came from
//     the user: the latest comment or, without comments, the issue itself unless
//     it is closed.
//   - The user handed it over, and it isn't closed.
//   - An agent created it and it is open and assigned to an agent (status-driven
//     work queue; claiming via in_progress takes it out of the inbox).
const inInbox = `(COALESCE(last.verdict, '') <> ''
	OR i.assignee <> 'human' AND COALESCE(last.author = 'human', i.author = 'human' AND i.status <> 'closed')
	OR i.handed_over = 1 AND i.status <> 'closed'
	OR i.author = 'agent' AND i.assignee = 'agent' AND i.status = 'open')`

const fromIssues = `
	FROM issues i
	JOIN projects p ON p.id = i.project_id
	LEFT JOIN comments last ON last.id = (SELECT MAX(id) FROM comments WHERE issue_id = i.id)`

const summaryColumns = `
	i.id, i.number, i.project_id, p.slug, i.author, i.agent_name, i.title, i.status,
	(SELECT json_group_array(json_object('name', l.name, 'colour', l.colour, 'description', l.description) ORDER BY l.name)
		FROM issue_labels il JOIN labels l ON l.id = il.label_id WHERE il.issue_id = i.id),
	i.assignee,
	i.repo_ref, i.created_at, i.updated_at,
	(SELECT COUNT(*) FROM comments WHERE issue_id = i.id),
	(SELECT COUNT(*) FROM attachments WHERE issue_id = i.id AND draft = 0),
	COALESCE((SELECT verdict FROM comments
		WHERE issue_id = i.id AND verdict <> '' ORDER BY id DESC LIMIT 1), ''),
	CASE WHEN ` + inInbox + ` THEN 'agent' WHEN i.status = 'review' THEN 'human' ELSE '' END`

// summaryFields returns the scan targets for summaryColumns.
func summaryFields(s *IssueSummary) []any {
	return []any{
		&s.ID, &s.Number, &s.ProjectID, &s.ProjectSlug, &s.Author, &s.AgentName, &s.Title, &s.Status,
		listColumn[IssueLabel]{&s.Labels}, &s.Assignee,
		&s.RepoRef, timeColumn{&s.CreatedAt}, timeColumn{&s.UpdatedAt},
		&s.CommentCount, &s.AttachmentCount, &s.LatestVerdict, &s.WaitingOn,
	}
}

// ListIssues returns the issues that match f. With a query, the issue with that
// number comes first, then matching titles, then matching bodies. Otherwise, and
// within each of these, the latest update is first, then the highest id.
//
// The order doesn't depend on the offset, so pages fit together. But an update
// between two calls can still move an issue to another page. ByNumber avoids
// that.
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
		add(`EXISTS (SELECT 1 FROM issue_labels il JOIN labels l ON l.id = il.label_id
			WHERE il.issue_id = i.id AND l.name = ?)`, f.Label)
	}
	if f.Assignee != "" {
		add(`i.assignee = ?`, f.Assignee)
	}
	var orderParts []string
	var orderArgs []any
	if f.Query != "" {
		pattern := "%" + escapeLike(f.Query) + "%"
		numStr := strings.TrimPrefix(strings.TrimSpace(f.Query), "#")
		if num, err := strconv.ParseInt(numStr, 10, 64); err == nil && num > 0 {
			add(`(i.number = ? OR i.title LIKE ? ESCAPE '\' OR i.body LIKE ? ESCAPE '\')`, num, pattern, pattern)
			orderParts = append(orderParts, `CASE WHEN i.number = ? THEN 0 WHEN i.title LIKE ? ESCAPE '\' THEN 1 ELSE 2 END`)
			orderArgs = append(orderArgs, num, pattern)
		} else {
			add(`(i.title LIKE ? ESCAPE '\' OR i.body LIKE ? ESCAPE '\')`, pattern, pattern)
			orderParts = append(orderParts, `CASE WHEN i.title LIKE ? ESCAPE '\' THEN 0 ELSE 1 END`)
			orderArgs = append(orderArgs, pattern)
		}
	}
	if f.Inbox {
		add(inInbox)
	}

	query := `SELECT ` + summaryColumns + fromIssues
	if len(where) > 0 {
		query += ` WHERE ` + strings.Join(where, ` AND `)
	}
	if f.ByNumber {
		orderParts, orderArgs = []string{`i.number`, `i.id`}, nil
	} else {
		orderParts = append(orderParts, `i.updated_at DESC`, `i.id DESC`)
	}
	query += ` ORDER BY ` + strings.Join(orderParts, `, `)
	args = append(args, orderArgs...)
	if f.Limit > 0 {
		query += ` LIMIT ?`
		args = append(args, f.Limit)
	} else if f.Offset > 0 {
		query += ` LIMIT -1`
	}
	if f.Offset > 0 {
		query += ` OFFSET ?`
		args = append(args, f.Offset)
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

// GetIssueByNumber returns the issue with a number in a project, or
// [ErrNotFound].
func (r *Reader) GetIssueByNumber(ctx context.Context, projectID, number int64) (Issue, error) {
	var i Issue
	err := r.q.QueryRowContext(ctx,
		`SELECT `+summaryColumns+`, i.body`+fromIssues+` WHERE i.project_id = ? AND i.number = ?`, projectID, number,
	).Scan(append(summaryFields(&i.IssueSummary), &i.Body)...)
	return i, wrap(err, "issue %d of project %d", number, projectID)
}

// CreateIssue adds an issue with the project's next number. It returns
// [ErrNotFound] if the project doesn't exist, and [ErrUnknownLabel] if the
// project doesn't have one of the labels.
func (w *Writer) CreateIssue(ctx context.Context, n NewIssue) (Issue, error) {
	if n.Status == "" {
		n.Status = StatusOpen
	}
	var i Issue
	err := w.atomic(ctx, func(w *Writer) error {
		number, err := scanID(w.q.QueryRowContext(ctx, `
			UPDATE projects SET next_issue_number = next_issue_number + 1
			WHERE id = ? RETURNING next_issue_number - 1`, n.ProjectID))
		if err != nil {
			return wrap(err, "number an issue in project %d", n.ProjectID)
		}
		now := formatTime(w.now())
		id, err := scanID(w.q.QueryRowContext(ctx, `
			INSERT INTO issues (project_id, number, author, agent_name, title, status, assignee, repo_ref, body, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
			n.ProjectID, number, n.Author, n.AgentName, n.Title, n.Status, n.Assignee, n.RepoRef, n.Body, now, now))
		if err != nil {
			return wrap(err, "create issue in project %d", n.ProjectID)
		}
		if err := w.setLabels(ctx, id, n.Labels); err != nil {
			return err
		}
		i, err = w.GetIssue(ctx, id)
		return err
	})
	return i, err
}

// UpdateIssue changes the fields set in u and the time of the last update, and
// returns the result. It adds what really changed to the issue's history. If
// nothing did, not even the time changes. It returns [ErrNotFound] if the issue
// doesn't exist, and [ErrUnknownLabel] if its project doesn't have one of the
// labels.
//
// If the user assigns the issue to an agent, that hands it over. Any other new
// assignee ends a hand-over.
func (w *Writer) UpdateIssue(ctx context.Context, by Actor, id int64, u IssueUpdate) (Issue, error) {
	var i Issue
	err := w.atomic(ctx, func(w *Writer) error {
		before, err := w.GetIssue(ctx, id)
		if err != nil {
			return err
		}
		if !u.changes(before) {
			i = before
			return nil
		}
		handOver := by.Author == AuthorHuman && u.Assignee != nil && *u.Assignee == AssigneeAgent
		res, err := w.q.ExecContext(ctx, `
			UPDATE issues SET
				title = COALESCE(?, title),
				status = COALESCE(?, status),
				handed_over = CASE WHEN COALESCE(?, assignee) = assignee THEN handed_over ELSE ? END,
				assignee = COALESCE(?, assignee),
				repo_ref = COALESCE(?, repo_ref),
				body = COALESCE(?, body),
				updated_at = ?
			WHERE id = ?`,
			u.Title, u.Status, u.Assignee, handOver, u.Assignee, u.RepoRef, u.Body, formatTime(w.now()), id)
		if err := mustAffect(res, err, "update issue %d", id); err != nil {
			return err
		}
		if u.Labels != nil {
			if err := w.setLabels(ctx, id, *u.Labels); err != nil {
				return err
			}
		}
		if i, err = w.GetIssue(ctx, id); err != nil {
			return err
		}
		if u.SkipHistory {
			return nil
		}
		return w.addChanges(ctx, by, before, i)
	})
	return i, err
}

// changes reports whether u has a value that i doesn't.
func (u IssueUpdate) changes(i Issue) bool {
	return u.Title != nil && *u.Title != i.Title ||
		u.Status != nil && *u.Status != i.Status ||
		u.Assignee != nil && *u.Assignee != i.Assignee ||
		u.RepoRef != nil && *u.RepoRef != i.RepoRef ||
		u.Body != nil && *u.Body != i.Body ||
		u.Labels != nil && !slices.Equal(slices.Compact(slices.Sorted(slices.Values(*u.Labels))), i.LabelNames())
}

// DeleteIssue deletes an issue and everything in it, or returns [ErrNotFound].
// The caller removes its files after the transaction commits.
func (w *Writer) DeleteIssue(ctx context.Context, id int64) error {
	res, err := w.q.ExecContext(ctx, `DELETE FROM issues WHERE id = ?`, id)
	return mustAffect(res, err, "delete issue %d", id)
}

// FindIssues returns the ids of up to limit issues: first those whose number
// starts with q, then those whose title contains it, ignoring ASCII case. An
// empty q finds the newest. Unless projectID is 0, it finds only issues of that
// project.
func (r *Reader) FindIssues(ctx context.Context, q string, projectID int64, limit int) ([]int64, error) {
	like := escapeLike(q)
	rows, err := r.q.QueryContext(ctx, `
		SELECT id FROM (
			SELECT id, number, title, ?1 <> '' AND number LIKE ?1 || '%' ESCAPE '\' AS by_number
			FROM issues WHERE ?2 = 0 OR project_id = ?2)
		WHERE by_number OR title LIKE '%' || ?1 || '%' ESCAPE '\'
		ORDER BY by_number DESC, CASE WHEN by_number THEN number WHEN ?2 <> 0 THEN -number ELSE -id END, id
		LIMIT ?3`, like, projectID, limit)
	ids, err := collect(rows, err, scanID)
	return ids, wrap(err, "find issues")
}

// Text is the description of an issue, or a comment on it.
type Text struct {
	IssueID int64
	Body    string
}

// TextsWith returns the texts on other issues of a project that contain s, by
// issue.
func (r *Reader) TextsWith(ctx context.Context, projectID int64, s string, exceptIssue int64) ([]Text, error) {
	rows, err := r.q.QueryContext(ctx, `
		SELECT id, body FROM issues WHERE project_id = ?1 AND id <> ?2 AND instr(body, ?3)
		UNION ALL
		SELECT c.issue_id, c.body FROM comments c JOIN issues i ON i.id = c.issue_id
		WHERE i.project_id = ?1 AND c.issue_id <> ?2 AND instr(c.body, ?3)
		ORDER BY 1`, projectID, exceptIssue, s)
	texts, err := collect(rows, err, func(r row) (t Text, err error) {
		err = r.Scan(&t.IssueID, &t.Body)
		return t, err
	})
	return texts, wrap(err, "find texts")
}

// touchIssue records that something was added to an issue.
func (w *Writer) touchIssue(ctx context.Context, id int64) error {
	res, err := w.q.ExecContext(ctx, `UPDATE issues SET updated_at = ? WHERE id = ?`, formatTime(w.now()), id)
	return mustAffect(res, err, "update time of issue %d", id)
}
