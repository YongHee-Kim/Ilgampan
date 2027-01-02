package board

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"

	"ilgampan/internal/db"
)

// How much agents get when they don't ask for a number.
const (
	AgentListLimit    = 20 // For IssueFilter.Limit
	AgentCommentLimit = 10 // For CommentRange.Latest, unless AfterID is set
)

// IssueFilter selects issues. Conditions are combined, and a zero field sets no
// condition.
type IssueFilter struct {
	ProjectID int64
	Project   string // A slug, as agents use. An unknown one is an error.
	Status    db.Status
	Label     string
	Assignee  db.Assignee
	Query     string // Text to find in the title or body
	Inbox     bool   // Only issues waiting on an agent
	Limit     int    // Zero means all
	Offset    int    // Number of matching issues to skip
	ByNumber  bool   // Lowest number first. Updates don't change this order
}

// CommentRange selects comments of one issue. The zero value means all.
type CommentRange struct {
	AfterID int64 // Only comments with a higher id
	Latest  int   // Of those, only this many of the newest
}

// IssueDetail is an issue with its comments and attachments.
type IssueDetail struct {
	db.Issue
	Comments []db.Comment // Oldest first, never nil
	// Omitted is how many comments CommentRange.Latest left out.
	Omitted int
	// Edited has the ids of the comments up to CommentRange.AfterID that were
	// edited after the last of them was posted.
	Edited []int64
	// Attachments has the files of Comments and, unless AfterID is set, those of
	// the issue body. They are in id order, without drafts, and never nil.
	Attachments []Attachment
	// MediaDir is the absolute path of the folder with the files, each under its
	// Attachment.StoredName. It doesn't exist until the issue has a file.
	MediaDir string

	// Events is the history, oldest first. It is nil if CommentRange.AfterID is
	// set.
	Events []db.IssueEvent
	// MentionedIn has the other issues of the project that mention this one, by
	// number. It is only for the page, so it is nil unless all comments were
	// asked for.
	MentionedIn []IssueRef
}

// Projects returns all projects by name, with their issue counts.
func (b *Board) Projects(ctx context.Context) ([]db.Project, error) {
	return b.db.ListProjects(ctx)
}

// Issues returns the issues that match f, in the order of [db.Reader.ListIssues].
func (b *Board) Issues(ctx context.Context, f IssueFilter) ([]db.IssueSummary, error) {
	c := checker{}
	c.line(&f.Label, "label", maxLabel)
	c.prose(&f.Query, "search text", maxQuery)
	if f.Status != "" {
		c.status(f.Status)
	}
	c.assignee(f.Assignee)
	if f.Limit < 0 {
		c.fail("The limit can't be negative.")
	}
	if f.Offset < 0 {
		c.fail("The offset can't be negative.")
	}
	if c.err != nil {
		return nil, c.err
	}
	var issues []db.IssueSummary
	err := b.db.View(ctx, func(r *db.Reader) error {
		if f.Project != "" {
			p, err := projectBySlug(ctx, r, f.Project)
			if err != nil {
				return err
			}
			if f.ProjectID != 0 && f.ProjectID != p.ID {
				issues = []db.IssueSummary{}
				return nil
			}
			f.ProjectID = p.ID
		}
		if f.Label != "" {
			f.Label = strings.ToLower(strings.TrimSpace(f.Label))
			if f.ProjectID != 0 {
				if err := knowsLabels(ctx, r, f.ProjectID, []string{f.Label}); err != nil {
					return err
				}
			}
		}
		var err error
		issues, err = r.ListIssues(ctx, db.IssueFilter{
			ProjectID: f.ProjectID,
			Status:    f.Status,
			Label:     strings.ToLower(f.Label),
			Assignee:  f.Assignee,
			Query:     strings.TrimSpace(f.Query),
			Inbox:     f.Inbox,
			Limit:     f.Limit,
			Offset:    f.Offset,
			ByNumber:  f.ByNumber,
		})
		return err
	})
	return issues, err
}

// Issue returns one issue, by its internal id, with the chosen comments.
func (b *Board) Issue(ctx context.Context, id int64, comments CommentRange) (IssueDetail, error) {
	if comments.Latest < 0 {
		return IssueDetail{}, invalid("The number of comments can't be negative.")
	}
	var d IssueDetail
	err := b.db.View(ctx, func(r *db.Reader) (err error) {
		d, err = b.readIssue(ctx, r, id, comments)
		return err
	})
	return d, err
}

// IssueByNumber is Issue for the number that people and agents use. If the
// project doesn't exist, the error lists the valid slugs.
func (b *Board) IssueByNumber(ctx context.Context, projectSlug string, number int64, comments CommentRange) (IssueDetail, error) {
	if comments.Latest < 0 {
		return IssueDetail{}, invalid("The number of comments can't be negative.")
	}
	var d IssueDetail
	err := b.db.View(ctx, func(r *db.Reader) error {
		p, err := projectBySlug(ctx, r, projectSlug)
		if err != nil {
			return err
		}
		issue, err := getIssueByNumber(ctx, r, p.ID, p.Slug, number)
		if err != nil {
			return err
		}
		d, err = b.readIssue(ctx, r, issue.ID, comments)
		return err
	})
	return d, err
}

func (b *Board) readIssue(ctx context.Context, r *db.Reader, id int64, cr CommentRange) (IssueDetail, error) {
	d := IssueDetail{Attachments: []Attachment{}}
	var err error
	if d.Issue, err = getIssue(ctx, r, id); err != nil {
		return IssueDetail{}, err
	}
	d.MediaDir = b.mediaPath(d.ProjectSlug, d.Number)
	if d.Comments, err = r.ListComments(ctx, id, db.CommentFilter{AfterID: cr.AfterID}); err != nil {
		return IssueDetail{}, err
	}
	if cr.Latest > 0 && len(d.Comments) > cr.Latest {
		d.Omitted = len(d.Comments) - cr.Latest
		d.Comments = d.Comments[d.Omitted:]
	}
	if cr.AfterID > 0 {
		if d.Edited, err = r.EditedComments(ctx, id, cr.AfterID); err != nil {
			return IssueDetail{}, err
		}
	}
	if cr.AfterID == 0 {
		if d.Events, err = r.ListIssueEvents(ctx, id); err != nil {
			return IssueDetail{}, err
		}
	}
	if cr == (CommentRange{}) {
		if d.MentionedIn, err = mentionedIn(ctx, r, d.Issue); err != nil {
			return IssueDetail{}, err
		}
	}
	files, err := r.ListAttachments(ctx, id)
	if err != nil {
		return IssueDetail{}, err
	}
	for _, a := range files {
		wanted := cr.AfterID == 0
		if a.CommentID != nil {
			wanted = slices.ContainsFunc(d.Comments, func(c db.Comment) bool { return c.ID == *a.CommentID })
		}
		if wanted {
			d.Attachments = append(d.Attachments, newAttachment(a))
		}
	}
	return d, nil
}

// OpenMedia returns an attachment, which may be a draft, and its open file. The
// caller must close the file.
func (b *Board) OpenMedia(ctx context.Context, id int64) (Attachment, *os.File, error) {
	a, err := b.db.GetAttachment(ctx, id)
	if err != nil {
		return Attachment{}, nil, orNotFound(err, "There is no attachment %d.", id)
	}
	f, err := b.media.Open(storedPath(a))
	if errors.Is(err, fs.ErrNotExist) {
		return Attachment{}, nil, problem(KindNotFound, err, "The file of attachment %d is missing from the media folder.", id)
	}
	if err != nil {
		return Attachment{}, nil, fmt.Errorf("open attachment %d: %w", id, err)
	}
	return newAttachment(a), f, nil
}

func getProject(ctx context.Context, r *db.Reader, id int64) (db.Project, error) {
	p, err := r.GetProject(ctx, id)
	return p, orNotFound(err, "There is no project %d.", id)
}

func getIssue(ctx context.Context, r *db.Reader, id int64) (db.Issue, error) {
	i, err := r.GetIssue(ctx, id)
	return i, orNotFound(err, "There is no issue #%d.", id)
}

func getIssueByNumber(ctx context.Context, r *db.Reader, projectID int64, slug string, number int64) (db.Issue, error) {
	i, err := r.GetIssueByNumber(ctx, projectID, number)
	return i, orNotFound(err, `There is no issue #%d in project "%s".`, number, slug)
}

// projectBySlug finds a project for an agent. The error lists the valid slugs,
// so that the agent can correct itself without another call.
func projectBySlug(ctx context.Context, r *db.Reader, slug string) (db.Project, error) {
	slug = strings.TrimSpace(slug)
	p, err := r.GetProjectBySlug(ctx, slug)
	if !errors.Is(err, db.ErrNotFound) {
		return p, err
	}
	projects, listErr := r.ListProjects(ctx)
	if listErr != nil {
		return db.Project{}, listErr
	}
	if len(projects) == 0 {
		return db.Project{}, problem(KindNotFound, err, "There are no projects yet. Ask the user to create one on the board.")
	}
	slugs := make([]string, len(projects))
	for i, p := range projects {
		slugs[i] = p.Slug
	}
	slices.Sort(slugs)
	return db.Project{}, problem(KindNotFound, err, "There is no such project. Use one of: %s.", strings.Join(slugs, ", "))
}
