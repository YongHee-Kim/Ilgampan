package board

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"reflect"
	"slices"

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

// UpdateProject changes the fields that are set in u. The slug always stays,
// because agents' prompts use it.
func (b *Board) UpdateProject(ctx context.Context, id int64, u db.ProjectUpdate) (db.Project, error) {
	if u == (db.ProjectUpdate{}) {
		return db.Project{}, invalid("There is nothing to change.")
	}
	c := checker{}
	if u.Name != nil {
		u.Name = new(*u.Name)
		c.required(u.Name, "project name", maxName)
	}
	if u.RepoTag != nil {
		u.RepoTag = new(*u.RepoTag)
		c.line(u.RepoTag, "repo tag", maxName)
	}
	if c.err != nil {
		return db.Project{}, c.err
	}
	var before, after db.Project
	err := b.update(ctx, func(w *db.Writer) (err error) {
		if before, err = getProject(ctx, w.Reader, id); err != nil {
			return err
		}
		after, err = w.UpdateProject(ctx, id, u)
		return err
	})
	if err != nil {
		return db.Project{}, err
	}
	if after != before {
		b.projectChanged(id)
	}
	return after, nil
}

// DeleteProject deletes a project with its issues and their files. A file that
// is locked stays, and the next start moves it to the orphans folder.
func (b *Board) DeleteProject(ctx context.Context, id int64) error {
	var folders []string
	var files []db.Attachment
	err := b.update(ctx, func(w *db.Writer) error {
		issues, err := w.ListIssues(ctx, db.IssueFilter{ProjectID: id})
		if err != nil {
			return err
		}
		var issueIDs []int64
		for _, i := range issues {
			issueIDs = append(issueIDs, i.ID)
			folders = append(folders, folderName(i.ProjectSlug, i.Number))
		}
		if files, err = filesOf(ctx, w.Reader, issueIDs...); err != nil {
			return err
		}
		_, err = w.DeleteProject(ctx, id)
		return orNotFound(err, "There is no project %d.", id)
	})
	if err != nil {
		return err
	}
	b.projectChanged(id)
	b.removeFiles(files, folders...)
	return nil
}

// DeleteIssue deletes an issue with its comments and files. A file that is
// locked stays, and the next start moves it to the orphans folder.
func (b *Board) DeleteIssue(ctx context.Context, id int64) error {
	var issue db.Issue
	var files []db.Attachment
	err := b.update(ctx, func(w *db.Writer) (err error) {
		if issue, err = getIssue(ctx, w.Reader, id); err != nil {
			return err
		}
		if files, err = filesOf(ctx, w.Reader, id); err != nil {
			return err
		}
		return w.DeleteIssue(ctx, id)
	})
	if err != nil {
		return err
	}
	b.issueDeleted(issue.IssueSummary)
	b.removeFiles(files, folderName(issue.ProjectSlug, issue.Number))
	return nil
}

// filesOf returns every attachment of the issues, drafts too.
func filesOf(ctx context.Context, r *db.Reader, issueIDs ...int64) ([]db.Attachment, error) {
	ids, err := r.AttachmentIDs(ctx)
	if err != nil {
		return nil, err
	}
	var files []db.Attachment
	for _, issueID := range issueIDs {
		for _, id := range ids[issueID] {
			a, err := r.GetAttachment(ctx, id)
			if err != nil {
				return nil, err
			}
			files = append(files, a)
		}
	}
	return files, nil
}

// removeFiles removes the files of deleted issues. Call it only after the rows
// are gone for good. A file that isn't in the list is left alone.
func (b *Board) removeFiles(files []db.Attachment, folders ...string) {
	for _, a := range files {
		b.discard(storedPath(a))
	}
	for _, folder := range folders {
		b.removeIfEmpty(folder)
	}
}

// NewIssue holds the values for [Board.CreateIssue].
type NewIssue struct {
	ProjectID int64
	Title     string
	Body      string
	Labels    []string // Names that the project has
	Assignee  db.Assignee
	RepoRef   string

	// Files is optional. They become the files of the description, where
	// upload:1 as the address of a link or picture stands for the first one. Each
	// file is read to its end before the next one is asked for. An error from
	// here ends the call.
	Files iter.Seq2[NewFile, error]
}

// NewFile is a file for [NewIssue]. The size limit applies to what is read.
type NewFile struct {
	Filename string // The original name. Any folders in it are ignored.
	Content  io.Reader
}

// CreateIssue adds an issue written by the user, with its files. If anything
// fails, there is neither an issue nor a file.
func (b *Board) CreateIssue(ctx context.Context, n NewIssue) (IssueDetail, error) {
	return b.createIssue(ctx, db.NewIssue{
		ProjectID: n.ProjectID, Author: db.AuthorHuman,
		Title: n.Title, Body: n.Body, Labels: n.Labels, Assignee: n.Assignee, RepoRef: n.RepoRef,
	}, func(r *db.Reader) (db.Project, error) {
		return getProject(ctx, r, n.ProjectID)
	}, n.Files)
}

func (b *Board) createIssue(ctx context.Context, n db.NewIssue, project func(*db.Reader) (db.Project, error), files iter.Seq2[NewFile, error]) (IssueDetail, error) {
	c := checker{}
	c.line(&n.AgentName, "agent name", maxAgentName)
	c.required(&n.Title, "title", maxTitle)
	c.prose(&n.Body, "body", maxBody)
	c.line(&n.RepoRef, "repo ref", maxRef)
	c.assignee(n.Assignee)
	n.Labels = c.labels(n.Labels)
	if c.err != nil {
		return IssueDetail{}, c.err
	}
	check := func(r *db.Reader) error {
		p, err := project(r)
		if err != nil {
			return err
		}
		n.ProjectID = p.ID
		return knowsLabels(ctx, r, p.ID, n.Labels)
	}

	var staged []stagedFile
	defer func() {
		for _, f := range staged {
			b.discard(f.temp)
		}
	}()
	if files != nil {
		// Don't receive large files only to refuse them.
		if err := b.db.View(ctx, check); err != nil {
			return IssueDetail{}, err
		}
		for file, err := range files {
			if err != nil {
				return IssueDetail{}, err
			}
			c.count(len(staged)+1, "files", maxAttachments)
			f := stagedFile{}
			f.filename, f.ext = c.filename(file.Filename)
			if c.err != nil {
				return IssueDetail{}, c.err
			}
			if f.temp, f.size, err = b.receive(ctx, file.Content); err != nil {
				return IssueDetail{}, err
			}
			staged = append(staged, f)
		}
	}

	var d IssueDetail
	err := b.updateWithFiles(ctx, func(t *filingTx) error {
		if err := check(t.Reader); err != nil {
			return err
		}
		i, err := t.CreateIssue(ctx, n)
		if err != nil {
			return err
		}
		if files != nil {
			urls := make([]string, len(staged))
			for j, f := range staged {
				a, err := t.store(ctx, f, i.ID, nil, false)
				if err != nil {
					return err
				}
				urls[j] = fmt.Sprintf("/api/media/%d", a.ID)
			}
			c := checker{}
			body := c.uploads(n.Body, urls)
			c.length(body, "body", maxBody)
			if c.err != nil {
				return c.err
			}
			by := db.Actor{Author: n.Author, AgentName: n.AgentName}
			if _, err := t.UpdateIssue(ctx, by, i.ID, db.IssueUpdate{Body: &body, SkipHistory: true}); err != nil {
				return err
			}
		}
		d, err = b.readIssue(ctx, t.Reader, i.ID, CommentRange{})
		return err
	})
	if err != nil {
		return IssueDetail{}, err
	}
	b.issueChanged(d.IssueSummary)
	return d, nil
}

// IssueEdit holds the changes for [Board.UpdateIssue].
type IssueEdit struct {
	db.IssueUpdate
	ExpectedBody  *string // Optional. Another description than this is a conflict.
	AttachmentIDs []int64 // Drafts on the issue that become files of its description
}

// UpdateIssue changes the fields that are set in u. The user may set any status
// except review, which only a new review can start.
func (b *Board) UpdateIssue(ctx context.Context, id int64, u IssueEdit) (IssueDetail, error) {
	if u.IssueUpdate == (db.IssueUpdate{}) && len(u.AttachmentIDs) == 0 {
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
	if u.Assignee != nil {
		c.assignee(*u.Assignee)
	}
	if u.RepoRef != nil {
		u.RepoRef = new(*u.RepoRef)
		c.line(u.RepoRef, "repo ref", maxRef)
	}
	if u.Body != nil {
		u.Body = new(*u.Body)
		c.prose(u.Body, "body", maxBody)
	}
	c.count(len(u.AttachmentIDs), "attachments", maxAttachments)
	if c.err != nil {
		return IssueDetail{}, c.err
	}
	var d IssueDetail
	changed := false
	err := b.update(ctx, func(w *db.Writer) error {
		issue, err := getIssue(ctx, w.Reader, id)
		if err != nil {
			return err
		}
		if u.ExpectedBody != nil && *u.ExpectedBody != issue.Body {
			return problem(KindConflict, nil, "The description has changed since you read it. Look at the new one before you change it.")
		}
		if u.Status != nil && *u.Status == db.StatusReview && issue.Status != db.StatusReview {
			if _, err := w.LatestReview(ctx, id); errors.Is(err, db.ErrNotFound) {
				return invalid("Only an agent can start a review, by posting one.")
			} else if err != nil {
				return err
			}
		}
		if u.Labels != nil {
			if err := knowsLabels(ctx, w.Reader, issue.ProjectID, *u.Labels); err != nil {
				return err
			}
		}
		if err := draftProblem(w.ClaimDraftsForBody(ctx, id, u.AttachmentIDs)); err != nil {
			return err
		}
		if _, err := w.UpdateIssue(ctx, user, id, u.IssueUpdate); err != nil {
			return err
		}
		d, err = b.readIssue(ctx, w.Reader, id, CommentRange{})
		changed = !reflect.DeepEqual(d.Issue, issue)
		return err
	})
	if err != nil {
		return IssueDetail{}, err
	}
	if changed {
		b.issueChanged(d.IssueSummary)
	}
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

// EditNote replaces the text of the user's own comment and adds files to it. The
// issue's place in the inbox stays. A verdict can't be edited, because agents may
// have acted on it.
func (b *Board) EditNote(ctx context.Context, id int64, n NewNote) (db.Comment, error) {
	c := checker{}
	c.prose(&n.Body, "comment", maxBody)
	c.count(len(n.AttachmentIDs), "attachments", maxAttachments)
	if c.err != nil {
		return db.Comment{}, c.err
	}
	var issue db.Issue
	var comment db.Comment
	changed := false
	err := b.update(ctx, func(w *db.Writer) (err error) {
		if comment, err = w.GetComment(ctx, id); err != nil {
			return orNotFound(err, "There is no comment %d.", id)
		}
		if comment.Author != db.AuthorHuman {
			return invalid("Only your own comments can be edited, not an agent's.")
		}
		if comment.Verdict != db.VerdictNone {
			return invalid("A verdict can't be edited. Add a comment instead.")
		}
		if issue, err = getIssue(ctx, w.Reader, comment.IssueID); err != nil {
			return err
		}
		if err := claimDrafts(ctx, w, id, n.AttachmentIDs); err != nil {
			return err
		}
		if n.Body == "" {
			files, err := w.ListAttachments(ctx, comment.IssueID)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(files, func(a db.Attachment) bool { return a.CommentID != nil && *a.CommentID == id }) {
				return invalid("Write something or attach a file.")
			}
		}
		if changed = n.Body != comment.Body || len(n.AttachmentIDs) > 0; !changed {
			return nil
		}
		comment, err = w.EditComment(ctx, id, n.Body)
		return err
	})
	if err != nil {
		return db.Comment{}, err
	}
	if changed {
		b.issueChanged(issue.IssueSummary)
	}
	return comment, nil
}

func claimDrafts(ctx context.Context, w *db.Writer, commentID int64, ids []int64) error {
	return draftProblem(w.ClaimDrafts(ctx, commentID, ids))
}

// draftProblem explains why drafts couldn't be claimed.
func draftProblem(err error) error {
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
	var request db.Comment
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
		if request, err = w.GetComment(ctx, v.ReviewID); err != nil {
			return err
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
		if _, err := w.UpdateIssue(ctx, user, issueID, db.IssueUpdate{Status: &status}); err != nil {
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
	if b.answered != nil && request.SessionID != "" {
		b.answered(Answered{SessionID: request.SessionID, ProjectSlug: d.ProjectSlug, IssueNumber: d.Number})
	}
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
	f.temp, f.size, err = b.receive(ctx, content)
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

// receive is stage for a file that the user sends.
func (b *Board) receive(ctx context.Context, content io.Reader) (temp string, size int64, err error) {
	temp, size, err = b.stage(ctx, content)
	if _, ok := errors.AsType[readError](err); ok {
		err = problem(KindInvalid, err, "The upload stopped before the whole file arrived. Try again.")
	}
	return temp, size, err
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
