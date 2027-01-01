package db

import (
	"context"
	"fmt"
	"slices"
	"time"
)

const selectAttachments = `
	SELECT a.id, a.issue_id, i.number, p.slug, a.comment_id, a.set_name, a.version,
		a.filename, a.ext, a.mime_type, a.size_bytes, a.draft, a.created_at
	FROM attachments a
	JOIN issues i ON i.id = a.issue_id
	JOIN projects p ON p.id = i.project_id`

func scanAttachment(r row) (Attachment, error) {
	var a Attachment
	err := r.Scan(&a.ID, &a.IssueID, &a.IssueNumber, &a.ProjectSlug, &a.CommentID, &a.Set, &a.Version, &a.Filename, &a.Ext,
		&a.MimeType, &a.SizeBytes, &a.Draft, timeColumn{&a.CreatedAt})
	return a, err
}

// ListAttachments returns the attachments of an issue by id, without drafts.
func (r *Reader) ListAttachments(ctx context.Context, issueID int64) ([]Attachment, error) {
	rows, err := r.q.QueryContext(ctx, selectAttachments+`
		WHERE a.issue_id = ? AND a.draft = 0 ORDER BY a.id`, issueID)
	attachments, err := collect(rows, err, scanAttachment)
	return attachments, wrap(err, "list attachments of issue %d", issueID)
}

// ListDraftsBefore returns the drafts created before t, by id.
func (r *Reader) ListDraftsBefore(ctx context.Context, t time.Time) ([]Attachment, error) {
	rows, err := r.q.QueryContext(ctx, selectAttachments+`
		WHERE a.draft = 1 AND a.created_at < ? ORDER BY a.id`, formatTime(t))
	drafts, err := collect(rows, err, scanAttachment)
	return drafts, wrap(err, "list old drafts")
}

// AttachmentIDs returns the ids of all attachments, drafts included, by issue
// id. Issues without attachments are left out. Use it to find orphaned files.
func (r *Reader) AttachmentIDs(ctx context.Context) (map[int64][]int64, error) {
	rows, err := r.q.QueryContext(ctx, `SELECT issue_id, id FROM attachments ORDER BY id`)
	pairs, err := collect(rows, err, func(r row) (pair [2]int64, err error) {
		err = r.Scan(&pair[0], &pair[1])
		return pair, err
	})
	if err != nil {
		return nil, wrap(err, "list attachment ids")
	}
	ids := map[int64][]int64{}
	for _, pair := range pairs {
		ids[pair[0]] = append(ids[pair[0]], pair[1])
	}
	return ids, nil
}

// GetAttachment returns an attachment, which may be a draft, or [ErrNotFound].
func (r *Reader) GetAttachment(ctx context.Context, id int64) (Attachment, error) {
	a, err := scanAttachment(r.q.QueryRowContext(ctx, selectAttachments+` WHERE a.id = ?`, id))
	return a, wrap(err, "attachment %d", id)
}

// AddAttachment adds the record of a media file and, unless it is a draft,
// updates the issue's time. It returns [ErrNotFound] if the issue doesn't exist
// or the comment isn't on it, and [ErrDuplicateVersion] if the comment already
// has that version of the set.
func (w *Writer) AddAttachment(ctx context.Context, n NewAttachment) (Attachment, error) {
	var a Attachment
	err := w.atomic(ctx, func(w *Writer) error {
		if n.CommentID != nil {
			var found int
			err := w.q.QueryRowContext(ctx, `SELECT 1 FROM comments WHERE id = ? AND issue_id = ?`,
				*n.CommentID, n.IssueID).Scan(&found)
			if err != nil {
				return wrap(err, "comment %d on issue %d", *n.CommentID, n.IssueID)
			}
		}
		id, err := scanID(w.q.QueryRowContext(ctx, `
			INSERT INTO attachments (issue_id, comment_id, set_name, version, filename, ext,
				mime_type, size_bytes, draft, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
			n.IssueID, n.CommentID, n.Set, n.Version, n.Filename, n.Ext,
			n.MimeType, n.SizeBytes, n.Draft, formatTime(w.now())))
		if err != nil {
			return wrapVersion(err, "add attachment to issue %d", n.IssueID)
		}
		if !n.Draft {
			if err := w.touchIssue(ctx, n.IssueID); err != nil {
				return err
			}
		}
		a, err = w.GetAttachment(ctx, id)
		return err
	})
	return a, err
}

// ClaimDrafts attaches drafts to a comment, all or none. It returns
// [ErrNotDraft] if any id isn't a draft on the comment's issue,
// [ErrDuplicateVersion] if the comment would have two attachments with the same
// set and version, and [ErrNotFound] if the comment doesn't exist. Repeated ids
// count once.
func (w *Writer) ClaimDrafts(ctx context.Context, commentID int64, attachmentIDs []int64) error {
	ids := slices.Compact(slices.Sorted(slices.Values(attachmentIDs)))
	list, err := jsonArray(ids)
	if err != nil {
		return wrap(err, "encode attachment ids")
	}
	return w.atomic(ctx, func(w *Writer) error {
		var issueID int64
		if err := w.q.QueryRowContext(ctx, `SELECT issue_id FROM comments WHERE id = ?`, commentID).Scan(&issueID); err != nil {
			return wrap(err, "comment %d", commentID)
		}
		if err := w.checkDrafts(ctx, issueID, ids, list); err != nil {
			return err
		}
		_, err = w.q.ExecContext(ctx, `
			UPDATE attachments SET comment_id = ?, draft = 0
			WHERE id IN (SELECT value FROM json_each(?))`, commentID, list)
		return wrapVersion(err, "claim drafts for comment %d", commentID)
	})
}

// ClaimDraftsForBody is like [Writer.ClaimDrafts], for the issue's own text.
func (w *Writer) ClaimDraftsForBody(ctx context.Context, issueID int64, attachmentIDs []int64) error {
	ids := slices.Compact(slices.Sorted(slices.Values(attachmentIDs)))
	list, err := jsonArray(ids)
	if err != nil {
		return wrap(err, "encode attachment ids")
	}
	return w.atomic(ctx, func(w *Writer) error {
		if err := w.checkDrafts(ctx, issueID, ids, list); err != nil {
			return err
		}
		// The unique index only covers files that have a comment.
		var twice bool
		if err := w.q.QueryRowContext(ctx, `
			SELECT EXISTS (SELECT 1 FROM attachments
				WHERE issue_id = ? AND comment_id IS NULL AND set_name <> ''
					AND (draft = 0 OR id IN (SELECT value FROM json_each(?)))
				GROUP BY set_name, version HAVING COUNT(*) > 1)`, issueID, list).Scan(&twice); err != nil {
			return wrap(err, "compare the files of issue %d", issueID)
		}
		if twice {
			return fmt.Errorf("claim drafts for issue %d: %w", issueID, ErrDuplicateVersion)
		}
		_, err := w.q.ExecContext(ctx, `
			UPDATE attachments SET draft = 0 WHERE id IN (SELECT value FROM json_each(?))`, list)
		return wrap(err, "claim drafts for issue %d", issueID)
	})
}

// checkDrafts returns [ErrNotDraft] unless every id is a draft on the issue. The
// list has the same ids as JSON. It runs before a claim, so that a failed one
// changes nothing even if the caller goes on to commit.
func (w *Writer) checkDrafts(ctx context.Context, issueID int64, ids []int64, list string) error {
	rows, err := w.q.QueryContext(ctx, `
		SELECT id FROM attachments
		WHERE draft = 1 AND issue_id = ? AND id IN (SELECT value FROM json_each(?))`, issueID, list)
	drafts, err := collect(rows, err, scanID)
	if err != nil {
		return wrap(err, "find drafts")
	}
	for _, id := range ids {
		if !slices.Contains(drafts, id) {
			return fmt.Errorf("attachment %d: %w", id, ErrNotDraft)
		}
	}
	return nil
}

// DeleteAttachment deletes the record of an attachment, or returns
// [ErrNotFound]. The caller removes the file.
func (w *Writer) DeleteAttachment(ctx context.Context, id int64) error {
	res, err := w.q.ExecContext(ctx, `DELETE FROM attachments WHERE id = ?`, id)
	return mustAffect(res, err, "delete attachment %d", id)
}
