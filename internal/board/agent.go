package board

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"

	"ilgampan/internal/db"
)

// AgentIssue holds the values for [Board.AgentCreateIssue].
type AgentIssue struct {
	AgentName string // Optional, such as "claude"
	Project   string // A slug
	Title     string
	Body      string
	Labels    []string // Names that the project has
	Assignee  db.Assignee
	RepoRef   string
}

// AgentCreateIssue adds an issue written by an agent. If the project doesn't
// exist, the error lists the valid slugs.
func (b *Board) AgentCreateIssue(ctx context.Context, n AgentIssue) (IssueDetail, error) {
	return b.createIssue(ctx, db.NewIssue{
		Author: db.AuthorAgent, AgentName: n.AgentName,
		Title: n.Title, Body: n.Body, Labels: n.Labels, Assignee: n.Assignee, RepoRef: n.RepoRef,
	}, func(r *db.Reader) (db.Project, error) {
		return projectBySlug(ctx, r, n.Project)
	}, nil)
}

// Posted is what an agent wrote, and the issue as it is afterwards.
type Posted struct {
	Issue       db.IssueSummary
	Comment     db.Comment
	Attachments []Attachment // In the order given
}

// AgentReview holds the values for [Board.AgentPostReview]. The summary may be
// empty if there are attachments.
type AgentReview struct {
	AgentName   string
	SessionID   string // Optional. The agent's own Orca session, which the verdict wakes
	Summary     string
	Attachments []LocalFile
	Checklist   []Criterion
}

// LocalFile is a file on this PC to copy into the board.
type LocalFile struct {
	Path    string // Absolute, on a local drive
	Set     string // Set and Version go together, or are both empty
	Version string
}

// Criterion is one checklist item, with the sets to compare for it. Each set
// must be in the same review.
type Criterion struct {
	Text string
	Sets []string
}

// AgentPostReview asks the user to review something and sets the status to
// review, whatever it was. A review that is still waiting is replaced. If any
// file can't be copied, nothing is posted. If the project doesn't exist, the
// error lists the valid slugs.
func (b *Board) AgentPostReview(ctx context.Context, projectSlug string, number int64, n AgentReview) (Posted, error) {
	files, checklist, err := checkReview(&n)
	if err != nil {
		return Posted{}, err
	}
	project, err := projectBySlug(ctx, b.db.Reader, projectSlug)
	if err != nil {
		return Posted{}, err
	}
	// Don't copy large files only to refuse them.
	if _, err := getIssueByNumber(ctx, b.db.Reader, project.ID, project.Slug, number); err != nil {
		return Posted{}, err
	}
	by := db.Actor{Author: db.AuthorAgent, AgentName: n.AgentName}
	defer func() {
		for _, f := range files {
			if f.temp != "" {
				b.discard(f.temp)
			}
		}
	}()
	if err := b.copyLocalFiles(ctx, n.Attachments, files); err != nil {
		return Posted{}, err
	}

	var p Posted
	err = b.updateWithFiles(ctx, func(t *filingTx) (err error) {
		p = Posted{Attachments: []Attachment{}}
		issue, err := getIssueByNumber(ctx, t.Reader, project.ID, project.Slug, number)
		if err != nil {
			return err
		}
		p.Comment, err = t.AddComment(ctx, db.NewComment{
			IssueID: issue.ID, Author: db.AuthorAgent, AgentName: n.AgentName,
			SessionID: n.SessionID, Kind: db.KindReviewRequest, Body: n.Summary, Checklist: checklist,
		})
		if err != nil {
			return err
		}
		for _, f := range files {
			a, err := t.store(ctx, f, issue.ID, &p.Comment.ID, false)
			if err != nil {
				return err
			}
			p.Attachments = append(p.Attachments, a)
		}
		issue, err = t.UpdateIssue(ctx, by, issue.ID, db.IssueUpdate{Status: new(db.StatusReview)})
		p.Issue = issue.IssueSummary
		return err
	})
	if err != nil {
		return Posted{}, err
	}
	b.commentCreated(p.Issue, db.KindReviewRequest)
	b.issueChanged(p.Issue)
	return p, nil
}

// checkReview checks everything about a review that doesn't need the disk.
func checkReview(n *AgentReview) ([]stagedFile, []db.NewChecklistItem, error) {
	c := checker{}
	c.line(&n.AgentName, "agent name", maxAgentName)
	c.session(&n.SessionID)
	c.prose(&n.Summary, "summary", maxBody)
	c.count(len(n.Attachments), "attachments", maxAttachments)
	c.count(len(n.Checklist), "checklist items", maxChecklist)
	if n.Summary == "" && len(n.Attachments) == 0 {
		c.fail("Write a summary or attach a file.")
	}

	type key struct{ set, version string }
	versions := map[key]bool{}
	sets := map[string]bool{}
	files := make([]stagedFile, len(n.Attachments))
	for i, a := range n.Attachments {
		f := &files[i]
		// Windows ignores these endings when it opens the file.
		f.filename, f.ext = c.filename(strings.TrimRight(a.Path, `\/. `))
		f.set, f.version = a.Set, a.Version
		c.version(&f.set, &f.version)
		if f.set == "" {
			continue
		}
		if versions[key{f.set, f.version}] {
			c.fail(`Two attachments have the set "%s" and the version "%s".`, f.set, f.version)
		}
		versions[key{f.set, f.version}] = true
		sets[f.set] = true
	}

	checklist := make([]db.NewChecklistItem, len(n.Checklist))
	for i, item := range n.Checklist {
		c.required(&item.Text, "text of a checklist item", maxCriterion)
		names := []string{}
		for _, set := range item.Sets {
			c.line(&set, "set", maxName)
			if !sets[set] {
				c.fail(`Checklist item %d names the set "%s", but no attachment in this review has it.`, i+1, set)
			}
			if !slices.Contains(names, set) {
				names = append(names, set)
			}
		}
		checklist[i] = db.NewChecklistItem{Text: item.Text, Sets: names}
	}
	return files, checklist, c.err
}

// copyLocalFiles opens and checks every file before it copies the first one. It
// fills in the temporary names and sizes in staged; after an error, the caller
// discards those that are set.
func (b *Board) copyLocalFiles(ctx context.Context, files []LocalFile, staged []stagedFile) error {
	sources := make([]*source, 0, len(files))
	defer func() {
		for _, s := range sources {
			s.Close()
		}
	}()
	for _, f := range files {
		s, err := b.openSource(f.Path)
		if err != nil {
			return err
		}
		sources = append(sources, s)
	}
	if b.afterCheck != nil {
		b.afterCheck()
	}
	for i, s := range sources {
		temp, size, err := b.stage(ctx, s)
		if _, ok := errors.AsType[readError](err); ok {
			return problem(KindInvalid, err, `Can't read all of "%s". Another program may be using it.`, s.path)
		}
		if err != nil {
			return err
		}
		staged[i].temp, staged[i].size = temp, size
		if err := s.unchanged(size); err != nil {
			return err
		}
	}
	return nil
}

// AgentReply holds the values for [Board.AgentReply].
type AgentReply struct {
	AgentName string
	Body      string
	Status    db.Status // Optional
	Labels    *[]string // Names. Replaces all labels, unless it is nil
	Assignee  *db.Assignee
}

// AgentReply adds a note by an agent, which takes the issue out of the inbox.
//
// The status may be open or in_progress, or closed if the user's verdict on the
// latest review was amber. An issue assigned to the user stays so. While a review is waiting for the user, any status is
// a conflict. So is in_progress while another agent has claimed the issue, see
// [claimedBy]. A closed issue stays closed whatever status is given, so check
// Issue.Status in the result. If the project doesn't exist, the error lists the
// valid slugs.
func (b *Board) AgentReply(ctx context.Context, projectSlug string, number int64, n AgentReply) (Posted, error) {
	c := checker{}
	c.line(&n.AgentName, "agent name", maxAgentName)
	c.prose(&n.Body, "reply", maxBody)
	if n.Body == "" {
		c.fail("The reply can't be empty.")
	}
	if n.Status != "" {
		c.status(n.Status)
	}
	if n.Labels != nil {
		n.Labels = new(c.labels(*n.Labels))
	}
	if n.Assignee != nil {
		c.assignee(*n.Assignee)
	}
	if n.Status == db.StatusReview {
		c.fail("A reply can't set the status to review. Use post_review instead.")
	}
	if c.err != nil {
		return Posted{}, c.err
	}

	p := Posted{Attachments: []Attachment{}}
	changed := false
	err := b.update(ctx, func(w *db.Writer) error {
		project, err := projectBySlug(ctx, w.Reader, projectSlug)
		if err != nil {
			return err
		}
		before, err := getIssueByNumber(ctx, w.Reader, project.ID, project.Slug, number)
		if err != nil {
			return err
		}
		if n.Status != "" && before.Status == db.StatusReview {
			return problem(KindConflict, nil, "This issue is waiting for the user's review, so a reply can't change its status. Reply without a status, or post a new review instead.")
		}
		if n.Assignee != nil && *n.Assignee != before.Assignee && before.Assignee == db.AssigneeHuman {
			return invalid("This issue is assigned to the user, so only the user can change the assignee.")
		}
		claims := false
		if n.Status == db.StatusInProgress && before.Status != db.StatusClosed {
			events, err := w.ListIssueEvents(ctx, before.ID)
			if err != nil {
				return err
			}
			holder, claimed := claimedBy(events)
			if claimed && !strings.EqualFold(holder, n.AgentName) {
				if holder == "" {
					holder = "An agent that gave no name"
				}
				return problem(KindConflict, nil, "%s has already claimed this issue. Pick another one, or reply without a status. To hand it over, set it to open first.", holder)
			}
			claims = !claimed
		}
		if n.Labels != nil {
			if err := knowsLabels(ctx, w.Reader, before.ProjectID, *n.Labels); err != nil {
				return err
			}
		}
		u := db.IssueUpdate{Labels: n.Labels, Assignee: n.Assignee}
		if n.Status != "" && n.Status != before.Status && before.Status != db.StatusClosed {
			u.Status = &n.Status
		}
		if u.Status != nil && n.Status == db.StatusClosed {
			review, err := w.LatestReview(ctx, before.ID)
			if err != nil && !errors.Is(err, db.ErrNotFound) {
				return err
			}
			canClose := review.Verdict == db.VerdictAmber
			if !canClose && before.Author == db.AuthorAgent && errors.Is(err, db.ErrNotFound) {
				if before.Assignee == db.AssigneeHuman {
					return invalid("This issue is assigned to the user, so an agent can't close it.")
				}
				comments, err := w.ListComments(ctx, before.ID, db.CommentFilter{Latest: 1})
				if err != nil {
					return err
				}
				if len(comments) > 0 && comments[len(comments)-1].Author == db.AuthorHuman {
					return invalid("The user wrote the latest comment on this issue. Reply first instead of closing it.")
				}
				events, err := w.ListIssueEvents(ctx, before.ID)
				if err != nil {
					return err
				}
				for _, ev := range events {
					if ev.Kind == db.EventStatus && ev.By.Author == db.AuthorHuman && ev.Old == string(db.StatusClosed) {
						return invalid("The user reopened this issue, so only the user can close it.")
					}
				}
				canClose = true
			}
			if !canClose {
				return invalid("Only the user can close this issue. An agent may close one only after an amber verdict on its latest review, or if an agent created it and it has never been in review.")
			}
		}
		p.Comment, err = w.AddComment(ctx, db.NewComment{
			IssueID: before.ID, Author: db.AuthorAgent, AgentName: n.AgentName, Kind: db.KindNote, Body: n.Body,
		})
		if err != nil {
			return err
		}
		by := db.Actor{Author: db.AuthorAgent, AgentName: n.AgentName}
		if claims && before.Status == db.StatusInProgress {
			if err := w.AddClaim(ctx, by, before.ID); err != nil {
				return err
			}
		}
		after, err := w.UpdateIssue(ctx, by, before.ID, u)
		p.Issue = after.IssueSummary
		changed = after.Status != before.Status || after.Assignee != before.Assignee || !slices.Equal(after.Labels, before.Labels)
		return err
	})
	if err != nil {
		return Posted{}, err
	}
	b.commentCreated(p.Issue, db.KindNote)
	if changed {
		b.issueChanged(p.Issue)
	}
	return p, nil
}

// claimedBy returns the name of the agent that is working on an issue, which may
// be empty, and whether there is one. An agent claims an issue by setting it to
// in_progress. The claim lasts while the issue is in progress or blocked. It
// also ends when the user sets in_progress with a verdict.
//
// Names are only what agents say, so two sessions with the same name can't be
// told apart.
func claimedBy(events []db.IssueEvent) (name string, claimed bool) {
	for _, e := range events {
		if e.Kind != db.EventStatus {
			continue
		}
		switch {
		case e.New == string(db.StatusInProgress) && e.By.Author == db.AuthorAgent:
			name, claimed = e.By.AgentName, true
		case e.New == string(db.StatusBlocked), e.New == string(db.StatusInProgress) && e.Old == string(db.StatusBlocked):
			// Blocked work still belongs to the agent that started it.
		default:
			name, claimed = "", false
		}
	}
	return name, claimed
}

// AgentIssueEdit holds the fields for [Board.AgentUpdateIssue].
type AgentIssueEdit struct {
	AgentName    string
	Title        *string
	Body         *string
	RepoRef      *string
	ExpectedBody *string // Optional. Another description than this is a conflict.
}

// AgentUpdateIssue lets an agent update title, body, or repo_ref on an issue
// that was originally created by an agent. Human-created issues are read-only
// for agents so agents cannot rewrite user specifications.
func (b *Board) AgentUpdateIssue(ctx context.Context, projectSlug string, number int64, n AgentIssueEdit) (IssueDetail, error) {
	if n.Title == nil && n.Body == nil && n.RepoRef == nil {
		return IssueDetail{}, invalid("There is nothing to change. Provide title, body, or repo_ref.")
	}
	c := checker{}
	c.line(&n.AgentName, "agent name", maxAgentName)
	if n.Title != nil {
		n.Title = new(*n.Title)
		c.required(n.Title, "title", maxTitle)
	}
	if n.Body != nil {
		n.Body = new(*n.Body)
		c.prose(n.Body, "body", maxBody)
	}
	if n.RepoRef != nil {
		n.RepoRef = new(*n.RepoRef)
		c.line(n.RepoRef, "repo ref", maxRef)
	}
	if c.err != nil {
		return IssueDetail{}, c.err
	}

	by := db.Actor{Author: db.AuthorAgent, AgentName: n.AgentName}
	var d IssueDetail
	changed := false
	err := b.update(ctx, func(w *db.Writer) error {
		project, err := projectBySlug(ctx, w.Reader, projectSlug)
		if err != nil {
			return err
		}
		before, err := getIssueByNumber(ctx, w.Reader, project.ID, project.Slug, number)
		if err != nil {
			return err
		}
		if before.Author != db.AuthorAgent {
			return invalid("Only agent-created issues can be edited by an agent.")
		}
		if (n.Title != nil || n.Body != nil) && (before.Status == db.StatusReview || before.Status == db.StatusClosed) {
			return invalid("Title and body can't be edited while the issue is in review or closed. You can still update repo_ref.")
		}
		if n.Body != nil {
			if *n.Body == "" && before.Body != "" {
				return invalid("The description can't be cleared with update_issue.")
			}
			if n.ExpectedBody == nil && before.Body != "" {
				return invalid("Provide expected_body when updating an existing description so concurrent edits aren't overwritten.")
			}
		}
		if n.ExpectedBody != nil && *n.ExpectedBody != before.Body {
			return problem(KindConflict, nil, "The description has changed since you read it. Look at the new one before you change it.")
		}
		if _, err := w.UpdateIssue(ctx, by, before.ID, db.IssueUpdate{
			Title:   n.Title,
			Body:    n.Body,
			RepoRef: n.RepoRef,
		}); err != nil {
			return err
		}
		d, err = b.readIssue(ctx, w.Reader, before.ID, CommentRange{})
		changed = !reflect.DeepEqual(d.Issue, before)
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
