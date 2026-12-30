package db

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// testClock is a clock that moves only when told to.
type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func newClock() *testClock {
	return &testClock{t: time.Date(2026, 12, 29, 21, 30, 0, 0, time.UTC)}
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func openAt(t *testing.T, path string, now func() time.Time) *DB {
	t.Helper()
	d, err := Open(t.Context(), path, now)
	if err != nil {
		t.Fatalf("Open(%q): %v", path, err)
	}
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return d
}

func openTest(t *testing.T) (*DB, *testClock) {
	t.Helper()
	clock := newClock()
	return openAt(t, filepath.Join(t.TempDir(), "board.db"), clock.Now), clock
}

// must returns a function that fails the test on an error and otherwise passes
// the value through: must[Issue](t)(d.CreateIssue(ctx, n)).
func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func addProject(t *testing.T, d *DB, slug string) Project {
	t.Helper()
	return must[Project](t)(d.CreateProject(t.Context(), NewProject{Slug: slug, Name: slug}))
}

var user = Actor{Author: AuthorHuman}

// addLabels adds labels in one colour.
func addLabels(t *testing.T, d *DB, projectID int64, names ...string) {
	t.Helper()
	for _, name := range names {
		must[Label](t)(d.CreateLabel(t.Context(), projectID, IssueLabel{Name: name, Colour: "#123456"}))
	}
}

func addIssue(t *testing.T, d *DB, projectID int64, title string) Issue {
	t.Helper()
	return must[Issue](t)(d.CreateIssue(t.Context(), NewIssue{ProjectID: projectID, Author: AuthorHuman, Title: title}))
}

func addComment(t *testing.T, d *DB, n NewComment) Comment {
	t.Helper()
	return must[Comment](t)(d.AddComment(t.Context(), n))
}

func addReview(t *testing.T, d *DB, issueID int64, checklist ...NewChecklistItem) Comment {
	t.Helper()
	return addComment(t, d, NewComment{IssueID: issueID, Author: AuthorAgent, Kind: KindReviewRequest, Body: "review", Checklist: checklist})
}

func addVerdict(t *testing.T, d *DB, issueID, reviewID int64, v Verdict) Comment {
	t.Helper()
	return addComment(t, d, NewComment{IssueID: issueID, Author: AuthorHuman, Kind: KindFeedback, Body: "verdict", Verdict: v, ReviewID: &reviewID})
}

func addFile(t *testing.T, d *DB, n NewAttachment) Attachment {
	t.Helper()
	if n.Filename == "" {
		n.Filename, n.Ext, n.MimeType, n.SizeBytes = "shot.png", ".png", "image/png", 10
	}
	return must[Attachment](t)(d.AddAttachment(t.Context(), n))
}

func setStatus(t *testing.T, d *DB, issueID int64, s Status) {
	t.Helper()
	must[Issue](t)(d.UpdateIssue(t.Context(), user, issueID, IssueUpdate{Status: &s}))
}

func assign(t *testing.T, d *DB, by Actor, issueID int64, a Assignee) {
	t.Helper()
	must[Issue](t)(d.UpdateIssue(t.Context(), by, issueID, IssueUpdate{Assignee: &a}))
}

func listIDs(t *testing.T, d *DB, f IssueFilter) []int64 {
	t.Helper()
	ids := []int64{}
	for _, s := range must[[]IssueSummary](t)(d.ListIssues(t.Context(), f)) {
		ids = append(ids, s.ID)
	}
	return ids
}

func count(t *testing.T, d *DB, table string) int {
	t.Helper()
	var n int
	if err := d.pool.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM "+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
