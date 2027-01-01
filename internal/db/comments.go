package db

import "context"

const selectComments = `
	SELECT id, issue_id, author, agent_name, session_id, kind, body, verdict, review_id, created_at, edited_at
	FROM comments`

func scanComment(r row) (Comment, error) {
	c := Comment{Checklist: []ChecklistItem{}}
	err := r.Scan(&c.ID, &c.IssueID, &c.Author, &c.AgentName, &c.SessionID, &c.Kind, &c.Body,
		&c.Verdict, &c.ReviewID, timeColumn{&c.CreatedAt}, optionalTime{&c.EditedAt})
	return c, err
}

// ListComments returns the comments of an issue that match f, oldest first,
// with their checklists. An unknown issue has no comments.
func (r *Reader) ListComments(ctx context.Context, issueID int64, f CommentFilter) ([]Comment, error) {
	limit := -1 // No limit
	if f.Latest > 0 {
		limit = f.Latest
	}
	rows, err := r.q.QueryContext(ctx, `
		SELECT * FROM (`+selectComments+`
			WHERE issue_id = ? AND id > ? ORDER BY id DESC LIMIT ?)
		ORDER BY id`, issueID, f.AfterID, limit)
	comments, err := collect(rows, err, scanComment)
	if err != nil {
		return nil, wrap(err, "list comments of issue %d", issueID)
	}
	if err := r.loadChecklists(ctx, comments); err != nil {
		return nil, err
	}
	return comments, nil
}

// GetComment returns a comment with its checklist, or [ErrNotFound].
func (r *Reader) GetComment(ctx context.Context, id int64) (Comment, error) {
	c, err := scanComment(r.q.QueryRowContext(ctx, selectComments+` WHERE id = ?`, id))
	if err != nil {
		return Comment{}, wrap(err, "comment %d", id)
	}
	comments := []Comment{c}
	if err := r.loadChecklists(ctx, comments); err != nil {
		return Comment{}, err
	}
	return comments[0], nil
}

// loadChecklists fills in the checklists of all comments with one query.
func (r *Reader) loadChecklists(ctx context.Context, comments []Comment) error {
	var reviews []int64
	index := map[int64]int{}
	for i, c := range comments {
		if c.Kind == KindReviewRequest {
			reviews = append(reviews, c.ID)
			index[c.ID] = i
		}
	}
	if len(reviews) == 0 {
		return nil
	}
	ids, err := jsonArray(reviews)
	if err != nil {
		return wrap(err, "encode comment ids")
	}
	rows, err := r.q.QueryContext(ctx, `
		SELECT id, comment_id, position, text, sets, mark, note
		FROM checklist_items
		WHERE comment_id IN (SELECT value FROM json_each(?))
		ORDER BY comment_id, position`, ids)
	items, err := collect(rows, err, func(r row) (ChecklistItem, error) {
		var it ChecklistItem
		err := r.Scan(&it.ID, &it.CommentID, &it.Position, &it.Text, listColumn[string]{&it.Sets}, &it.Mark, &it.Note)
		return it, err
	})
	if err != nil {
		return wrap(err, "list checklist items")
	}
	for _, it := range items {
		c := &comments[index[it.CommentID]]
		c.Checklist = append(c.Checklist, it)
	}
	return nil
}

// LatestReview returns the newest review request on an issue and the verdict
// that answers it, or [ErrNotFound] if the issue has no reviews.
func (r *Reader) LatestReview(ctx context.Context, issueID int64) (ReviewState, error) {
	var s ReviewState
	err := r.q.QueryRowContext(ctx, `
		SELECT review.id, COALESCE((SELECT verdict FROM comments
			WHERE issue_id = review.issue_id AND review_id = review.id ORDER BY id DESC LIMIT 1), '')
		FROM comments review
		WHERE review.issue_id = ? AND review.kind = 'review_request'
		ORDER BY review.id DESC LIMIT 1`, issueID).Scan(&s.ReviewID, &s.Verdict)
	return s, wrap(err, "latest review of issue %d", issueID)
}

// AddComment adds a comment with its checklist and updates the issue's time. It
// doesn't change the issue's status. A comment by an agent also ends a hand-over
// by the user. It returns [ErrNotFound] if the issue or
// the review doesn't exist.
func (w *Writer) AddComment(ctx context.Context, n NewComment) (Comment, error) {
	if n.Kind == "" {
		n.Kind = KindNote
	}
	var c Comment
	err := w.atomic(ctx, func(w *Writer) error {
		id, err := scanID(w.q.QueryRowContext(ctx, `
			INSERT INTO comments (issue_id, author, agent_name, session_id, kind, body, verdict, review_id, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
			n.IssueID, n.Author, n.AgentName, n.SessionID, n.Kind, n.Body, n.Verdict, n.ReviewID, formatTime(w.now())))
		if err != nil {
			return wrap(err, "add comment to issue %d", n.IssueID)
		}
		for i, item := range n.Checklist {
			sets, err := jsonArray(item.Sets)
			if err != nil {
				return wrap(err, "encode sets")
			}
			if _, err := w.q.ExecContext(ctx, `
				INSERT INTO checklist_items (comment_id, position, text, sets)
				VALUES (?, ?, ?, ?)`, id, i+1, item.Text, sets); err != nil {
				return wrap(err, "add checklist item %d to comment %d", i+1, id)
			}
		}
		if err := w.touchIssue(ctx, n.IssueID); err != nil {
			return err
		}
		if n.Author == AuthorAgent {
			if _, err := w.q.ExecContext(ctx, `UPDATE issues SET handed_over = 0 WHERE id = ?`, n.IssueID); err != nil {
				return wrap(err, "end the hand-over of issue %d", n.IssueID)
			}
		}
		c, err = w.GetComment(ctx, id)
		return err
	})
	return c, err
}

// EditComment replaces the text of a comment, marks it as edited and updates the
// issue's time. It returns [ErrNotFound] if there is no such comment.
func (w *Writer) EditComment(ctx context.Context, id int64, body string) (Comment, error) {
	var c Comment
	err := w.atomic(ctx, func(w *Writer) error {
		res, err := w.q.ExecContext(ctx, `UPDATE comments SET body = ?, edited_at = ? WHERE id = ?`,
			body, formatTime(w.now()), id)
		if err := mustAffect(res, err, "edit comment %d", id); err != nil {
			return err
		}
		if c, err = w.GetComment(ctx, id); err != nil {
			return err
		}
		return w.touchIssue(ctx, c.IssueID)
	})
	return c, err
}

// EditedComments returns the ids of the comments up to lastID that were edited
// after the newest of them was posted. An edit in the same second counts, as it
// may have come later.
func (r *Reader) EditedComments(ctx context.Context, issueID, lastID int64) ([]int64, error) {
	rows, err := r.q.QueryContext(ctx, `
		SELECT id FROM comments
		WHERE issue_id = ?1 AND id <= ?2 AND edited_at <> '' AND edited_at >= (
			SELECT created_at FROM comments WHERE issue_id = ?1 AND id <= ?2 ORDER BY id DESC LIMIT 1)
		ORDER BY id`, issueID, lastID)
	ids, err := collect(rows, err, scanID)
	return ids, wrap(err, "list edited comments of issue %d", issueID)
}

// AnswerChecklistItem stores the user's mark and note on an item of the given
// review. It returns [ErrNotFound] if the review has no such item.
func (w *Writer) AnswerChecklistItem(ctx context.Context, reviewID, itemID int64, mark Mark, note string) error {
	res, err := w.q.ExecContext(ctx, `
		UPDATE checklist_items SET mark = ?, note = ? WHERE id = ? AND comment_id = ?`,
		mark, note, itemID, reviewID)
	return mustAffect(res, err, "checklist item %d of review %d", itemID, reviewID)
}
