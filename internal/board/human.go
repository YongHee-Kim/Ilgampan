package board

import (
	"context"
	"errors"
	"io"

	"ilgampan/internal/db"
)

// CreateProject adds a project. A slug that is in use is a conflict.
func (b *Board) CreateProject(ctx context.Context, n db.NewProject) (db.Project, error) {
	c := checker{}
	c.slug(&n.Slug)
	c.required(&n.Name, "project name", maxName)
	c.line(&n.RepoTag, "repo tag", maxName)
	if c.err != nil {
		return db.Project{}, c.err
	}
	p, err := b.db.CreateProject(ctx, n)
	err = b.inDataFolder(err)
	if errors.Is(err, db.ErrConflict) {
		return db.Project{}, problem(KindConflict, err, `The slug "%s" is already in use.`, n.Slug)
	}
	if err != nil {
		return db.Project{}, err
	}
	b.projectChanged(p.ID)
	return p, nil
}

// DeleteProject deletes a project with its issues and their files. A file that
// is locked stays, and the next start moves it to the orphans folder.
func (b *Board) DeleteProject(ctx context.Context, id int64) error {
	var issueIDs []int64
	var files []db.Attachment
	err := b.update(ctx, func(w *db.Writer) error {
		issues, err := w.ListIssues(ctx, db.IssueFilter{ProjectID: id})
		if err != nil {
			return err
		}
		ids, err := w.AttachmentIDs(ctx) // Drafts too
		if err != nil {
			return err
		}
		for _, i := range issues {
			for _, attachmentID := range ids[i.ID] {
				a, err := w.GetAttachment(ctx, attachmentID)
				if err != nil {
					return err
				}
				files = append(files, a)
			}
		}
		issueIDs, err = w.DeleteProject(ctx, id)
		return orNotFound(err, "There is no project %d.", id)
	})
	if err != nil {
		return err
	}
	b.projectChanged(id)
	for _, a := range files {
		b.discard(storedPath(a))
	}
	for _, issueID := range issueIDs {
		b.removeIfEmpty(folderName(issueID))
	}
	return nil
}

// NewIssue holds the values for [Board.CreateIssue].
type NewIssue struct {
	ProjectID int64
	Title     string
	Body      string
	Labels    []string
	RepoRef   string
}

// CreateIssue adds an issue written by the user.
func (b *Board) CreateIssue(ctx context.Context, n NewIssue) (IssueDetail, error) {
	return b.createIssue(ctx, db.NewIssue{
		ProjectID: n.ProjectID, Author: db.AuthorHuman,
		Title: n.Title, Body: n.Body, Labels: n.Labels, RepoRef: n.RepoRef,
	}, func(r *db.Reader) (db.Project, error) {
		p, err := r.GetProject(ctx, n.ProjectID)
		return p, orNotFound(err, "There is no project %d.", n.ProjectID)
	})
}

func (b *Board) createIssue(ctx context.Context, n db.NewIssue, project func(*db.Reader) (db.Project, error)) (IssueDetail, error) {
	c := checker{}
	c.line(&n.AgentName, "agent name", maxAgentName)
	c.required(&n.Title, "title", maxTitle)
	c.prose(&n.Body, "body", maxBody)
	c.line(&n.RepoRef, "repo ref", maxRef)
	n.Labels = c.labels(n.Labels)
	if c.err != nil {
		return IssueDetail{}, c.err
	}
	var d IssueDetail
	err := b.update(ctx, func(w *db.Writer) error {
		p, err := project(w.Reader)
		if err != nil {
			return err
		}
		n.ProjectID = p.ID
		i, err := w.CreateIssue(ctx, n)
		if err != nil {
			return err
		}
		d, err = b.readIssue(ctx, w.Reader, i.ID, CommentRange{})
		return err
	})
	if err != nil {
		return IssueDetail{}, err
	}
	b.issueChanged(d.IssueSummary)
	return d, nil
}

// UpdateIssue changes the fields that are set in u. The user may set any status
// except review, which only a new review can start.
func (b *Board) UpdateIssue(ctx context.Context, id int64, u db.IssueUpdate) (IssueDetail, error) {
	if u == (db.IssueUpdate{}) {
		return IssueDetail{}, invalid("There is nothing to change.")
	}
	// Tidy copies, so that the caller's values stay as they are.
	c := checker{}
	if u.Title != nil {
		u.Title = new(*u.Title)
		c.required(u.Title, "title", maxTitle)
	}
	if u.Status != nil {
		c.status(*u.Status)
	}
	if u.Labels != nil {
		u.Labels = new(c.labels(*u.Labels))
	}
	if u.RepoRef != nil {
		u.RepoRef = new(*u.RepoRef)
		c.line(u.RepoRef, "repo ref", maxRef)
	}
	if u.Body != nil {
		u.Body = new(*u.Body)
		c.prose(u.Body, "body", maxBody)
	}
	if c.err != nil {
		return IssueDetail{}, c.err
	}
	var d IssueDetail
	err := b.update(ctx, func(w *db.Writer) error {
		issue, err := getIssue(ctx, w.Reader, id)
		if err != nil {
			return err
		}
		if u.Status != nil && *u.Status == db.StatusReview && issue.Status != db.StatusReview {
			return invalid("Only an agent can start a review, by posting one.")
		}
		if _, err := w.UpdateIssue(ctx, id, u); err != nil {
			return err
		}
		d, err = b.readIssue(ctx, w.Reader, id, CommentRange{})
		return err
	})
	if err != nil {
		return IssueDetail{}, err
	}
	b.issueChanged(d.IssueSummary)
	return d, nil
}

// NewNote holds the values for [Board.AddNote]. The body may be empty if there
// are attachments.
type NewNote struct {
	Body          string
	AttachmentIDs []int64 // Drafts on the same issue
}

// AddNote adds a comment by the user. The status stays as it is.
func (b *Board) AddNote(ctx context.Context, issueID int64, n NewNote) (db.Comment, error) {
	c := checker{}
	c.prose(&n.Body, "comment", maxBody)
	c.count(len(n.AttachmentIDs), "attachments", maxAttachments)
	if n.Body == "" && len(n.AttachmentIDs) == 0 {
		c.fail("Write something or attach a file.")
	}
	if c.err != nil {
		return db.Comment{}, c.err
	}
	var issue db.Issue
	var comment db.Comment
	err := b.update(ctx, func(w *db.Writer) (err error) {
		if issue, err = getIssue(ctx, w.Reader, issueID); err != nil {
			return err
		}
		comment, err = w.AddComment(ctx, db.NewComment{IssueID: issueID, Author: db.AuthorHuman, Kind: db.KindNote, Body: n.Body})
		if err != nil {
			return err
		}
		return claimDrafts(ctx, w, comment.ID, n.AttachmentIDs)
	})
	if err != nil {
		return db.Comment{}, err
	}
	b.commentCreated(issue.IssueSummary, comment.Kind)
	return comment, nil
}

func claimDrafts(ctx context.Context, w *db.Writer, commentID int64, ids []int64) error {
	err := w.ClaimDrafts(ctx, commentID, ids)
	switch {
	case errors.Is(err, db.ErrNotDraft):
		return problem(KindInvalid, err, "An attachment isn't a draft on this issue. It may have been posted already, or removed after 24 hours. Attach the file again.")
	case errors.Is(err, db.ErrDuplicateVersion):
		return problem(KindInvalid, err, "Two attachments have the same set and version.")
	}
	return err
}

// NewVerdict holds the values for [Board.PostVerdict].
type NewVerdict struct {
	ReviewID      int64 // The review that the user looked at
	Verdict       db.Verdict
	Body          string
	Answers       []Answer // Items left out keep an empty mark
	AttachmentIDs []int64  // Drafts on the same issue
}

// Answer is the user's answer to one checklist item.
type Answer struct {
	ItemID int64
	Mark   db.Mark
	Note   string
}

// PostVerdict answers the latest review and moves the issue on: green closes
// it, and amber and red give it back to the agent. It is a conflict if the
// review was answered, withdrawn or replaced in the meantime.
func (b *Board) PostVerdict(ctx context.Context, issueID int64, v NewVerdict) (IssueDetail, error) {
	c := checker{}
	status := db.StatusInProgress
	switch v.Verdict {
	case db.VerdictGreen:
		status = db.StatusClosed
	case db.VerdictAmber, db.VerdictRed:
	default:
		c.fail("The verdict must be green, amber or red.")
	}
	c.prose(&v.Body, "comment", maxBody)
	c.count(len(v.AttachmentIDs), "attachments", maxAttachments)

	explained := v.Body != ""
	answers := map[int64]Answer{}
	for _, a := range v.Answers {
		switch a.Mark {
		case db.MarkNone, db.MarkPass, db.MarkFail:
		default:
			c.fail("A mark must be pass, fail or empty.")
		}
		c.prose(&a.Note, "checklist note", maxNote)
		if _, twice := answers[a.ItemID]; twice {
			c.fail("Checklist item %d is listed twice.", a.ItemID)
		}
		answers[a.ItemID] = a
		explained = explained || a.Note != ""
	}
	if v.Verdict != db.VerdictGreen && !explained {
		c.fail("Say what needs to change, in the comment or in a checklist note.")
	}
	if c.err != nil {
		return IssueDetail{}, c.err
	}

	var d IssueDetail
	err := b.update(ctx, func(w *db.Writer) error {
		issue, err := getIssue(ctx, w.Reader, issueID)
		if err != nil {
			return err
		}
		if issue.Status != db.StatusReview {
			return problem(KindConflict, nil, "This issue is no longer in review.")
		}
		review, err := w.LatestReview(ctx, issueID)
		if err != nil && !errors.Is(err, db.ErrNotFound) {
			return err
		}
		if err != nil || review.ReviewID != v.ReviewID {
			return problem(KindConflict, err, "This isn't the latest review. Check the newest one before you answer.")
		}

		for id, a := range answers {
			err := w.AnswerChecklistItem(ctx, v.ReviewID, id, a.Mark, a.Note)
			if errors.Is(err, db.ErrNotFound) {
				return problem(KindInvalid, err, "Checklist item %d isn't part of this review.", id)
			}
			if err != nil {
				return err
			}
		}
		comment, err := w.AddComment(ctx, db.NewComment{
			IssueID: issueID, Author: db.AuthorHuman, Kind: db.KindFeedback,
			Body: v.Body, Verdict: v.Verdict, ReviewID: &v.ReviewID,
		})
		if err != nil {
			return err
		}
		if err := claimDrafts(ctx, w, comment.ID, v.AttachmentIDs); err != nil {
			return err
		}
		if _, err := w.UpdateIssue(ctx, issueID, db.IssueUpdate{Status: &status}); err != nil {
			return err
		}
		d, err = b.readIssue(ctx, w.Reader, issueID, CommentRange{})
		return err
	})
	if err != nil {
		return IssueDetail{}, err
	}
	b.commentCreated(d.IssueSummary, db.KindFeedback)
	b.issueChanged(d.IssueSummary)
	return d, nil
}

// Upload describes a file for [Board.Upload].
type Upload struct {
	Filename string // The original name. Any folders in it are ignored.
	Set      string // Set and Version go together, or are both empty
	Version  string
	Draft    bool // Keep it out of sight until a comment claims it
}

// Upload stores a file from the user, reading content to its end. Without
// Draft, the file belongs to the issue body. The size limit applies to what is
// really read, so the caller doesn't need to check a declared size.
func (b *Board) Upload(ctx context.Context, issueID int64, u Upload, content io.Reader) (Attachment, error) {
	c := checker{}
	f := stagedFile{set: u.Set, version: u.Version}
	f.filename, f.ext = c.filename(u.Filename)
	c.version(&f.set, &f.version)
	if c.err != nil {
		return Attachment{}, c.err
	}
	// Don't receive a large file only to refuse it.
	if _, err := getIssue(ctx, b.db.Reader, issueID); err != nil {
		return Attachment{}, err
	}

	var err error
	f.temp, f.size, err = b.stage(ctx, content)
	if _, ok := errors.AsType[readError](err); ok {
		return Attachment{}, problem(KindInvalid, err, "The upload stopped before the whole file arrived. Try again.")
	}
	if err != nil {
		return Attachment{}, err
	}
	defer b.discard(f.temp)

	var issue db.Issue
	var a Attachment
	err = b.updateWithFiles(ctx, func(t *filingTx) (err error) {
		if issue, err = getIssue(ctx, t.Reader, issueID); err != nil {
			return err
		}
		if !u.Draft && f.set != "" {
			if err := checkBodyVersion(ctx, t.Reader, issueID, f); err != nil {
				return err
			}
		}
		a, err = t.store(ctx, f, issueID, nil, u.Draft)
		return err
	})
	if err != nil {
		return Attachment{}, err
	}
	if !u.Draft {
		b.attachmentCreated(issue.IssueSummary)
	}
	return a, nil
}

// checkBodyVersion refuses a second file with the same set and version on the
// issue body. The database only checks this for files that have a comment.
func checkBodyVersion(ctx context.Context, r *db.Reader, issueID int64, f stagedFile) error {
	files, err := r.ListAttachments(ctx, issueID)
	if err != nil {
		return err
	}
	for _, a := range files {
		if a.CommentID == nil && a.Set == f.set && a.Version == f.version {
			return invalid(`The issue already has version "%s" of the set "%s".`, f.version, f.set)
		}
	}
	return nil
}
