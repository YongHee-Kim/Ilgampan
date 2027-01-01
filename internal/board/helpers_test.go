package board

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"ilgampan/internal/db"
	"ilgampan/internal/events"
)

const testLimit = 1000 // Bytes per file

type env struct {
	*Board
	t       *testing.T
	d       *db.DB
	hub     *events.Hub
	sub     *events.Subscription
	dataDir string
	work    string // Where agents keep their files

	mu  sync.Mutex
	now time.Time
}

func (e *env) clock() time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.now
}

func (e *env) advance(d time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.now = e.now.Add(d)
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, dataDir: t.TempDir(), work: t.TempDir(), hub: events.NewHub(),
		now: time.Date(2026, 12, 29, 21, 30, 0, 0, time.UTC)}
	var err error
	if e.d, err = db.Open(t.Context(), filepath.Join(e.dataDir, "board.db"), e.clock); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.d.Close() })
	e.sub = e.hub.Subscribe()
	e.reopen()
	t.Cleanup(func() { e.Board.Close() })
	return e
}

// reopen restarts the board on the same data.
func (e *env) reopen() {
	e.t.Helper()
	if e.Board != nil {
		e.Board.Close()
	}
	b, err := Open(e.t.Context(), Config{DB: e.d, Events: e.hub, DataDir: e.dataDir, MaxFileBytes: testLimit, Now: e.clock})
	if err != nil {
		e.t.Fatal(err)
	}
	e.Board = b
}

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatalf("unexpected error: %v (cause: %v)", err, errors.Unwrap(err))
		}
		return v
	}
}

// wantErr checks the kind of an error and that its message contains text.
func wantErr(t *testing.T, err error, kind Kind, text string) {
	t.Helper()
	if err == nil {
		t.Fatalf("no error, want one with %q", text)
	}
	got, message := Explain(err)
	if got != kind || !strings.Contains(message, text) {
		t.Fatalf("got kind %d, %q; want kind %d with %q (error: %v)", got, message, kind, text, err)
	}
}

func (e *env) project(slug string) db.Project {
	e.t.Helper()
	return must[db.Project](e.t)(e.CreateProject(e.t.Context(), db.NewProject{Slug: slug, Name: slug}))
}

// issue creates a project and an issue by the user.
func (e *env) issue() IssueDetail {
	e.t.Helper()
	projects := must[[]db.Project](e.t)(e.Projects(e.t.Context()))
	if len(projects) == 0 {
		projects = append(projects, e.project("audio"))
	}
	return must[IssueDetail](e.t)(e.CreateIssue(e.t.Context(), NewIssue{ProjectID: projects[0].ID, Title: "Echo"}))
}

// edit is for the many updates that only set fields of the issue.
func edit(u db.IssueUpdate) IssueEdit { return IssueEdit{IssueUpdate: u} }

func (e *env) change(id int64, u db.IssueUpdate) IssueDetail {
	e.t.Helper()
	return must[IssueDetail](e.t)(e.UpdateIssue(e.t.Context(), id, edit(u)))
}

func (e *env) get(id int64) IssueDetail {
	e.t.Helper()
	return must[IssueDetail](e.t)(e.Issue(e.t.Context(), id, CommentRange{}))
}

// postReview is AgentPostReview for an id.
func (e *env) postReview(ctx context.Context, id int64, n AgentReview) (Posted, error) {
	i, err := e.d.GetIssue(context.Background(), id)
	if err != nil {
		return Posted{}, err
	}
	return e.AgentPostReview(ctx, i.ProjectSlug, i.Number, n)
}

// postReply is AgentReply for an id.
func (e *env) postReply(ctx context.Context, id int64, n AgentReply) (Posted, error) {
	i, err := e.d.GetIssue(context.Background(), id)
	if err != nil {
		return Posted{}, err
	}
	return e.AgentReply(ctx, i.ProjectSlug, i.Number, n)
}

func (e *env) review(id int64, checklist ...Criterion) Posted {
	e.t.Helper()
	return must[Posted](e.t)(e.postReview(e.t.Context(), id, AgentReview{Summary: "Please listen", Checklist: checklist}))
}

func (e *env) verdict(id int64, v db.Verdict) IssueDetail {
	e.t.Helper()
	review := must[db.ReviewState](e.t)(e.d.LatestReview(e.t.Context(), id))
	return must[IssueDetail](e.t)(e.PostVerdict(e.t.Context(), id, NewVerdict{ReviewID: review.ReviewID, Verdict: v, Body: "My answer"}))
}

func (e *env) reply(id int64, s db.Status) Posted {
	e.t.Helper()
	return must[Posted](e.t)(e.postReply(e.t.Context(), id, AgentReply{Body: "Working on it", Status: s}))
}

func (e *env) note(id int64) db.Comment {
	e.t.Helper()
	return must[db.Comment](e.t)(e.AddNote(e.t.Context(), id, NewNote{Body: "One more thing"}))
}

func (e *env) draft(id int64, name string) Attachment {
	e.t.Helper()
	return must[Attachment](e.t)(e.Upload(e.t.Context(), id, Upload{Filename: name, Draft: true}, strings.NewReader("draft")))
}

func (e *env) inbox() []int64 {
	e.t.Helper()
	ids := []int64{}
	for _, i := range must[[]db.IssueSummary](e.t)(e.Issues(e.t.Context(), IssueFilter{Inbox: true})) {
		ids = append(ids, i.ID)
	}
	return ids
}

// file writes a file of an agent and returns its path.
func (e *env) file(name string, size int) string {
	e.t.Helper()
	path := filepath.Join(e.work, name)
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), size), 0o644); err != nil {
		e.t.Fatal(err)
	}
	return path
}

// events returns the events since the last call, such as "comment.created note".
func (e *env) events() []string {
	e.t.Helper()
	list := []string{}
	for {
		select {
		case ev, ok := <-e.sub.C:
			if !ok {
				e.t.Fatal("too many events since the last look, so the hub ended the subscription")
			}
			list = append(list, strings.TrimSpace(ev.Name+" "+ev.Kind))
		default:
			return list
		}
	}
}

func (e *env) wantEvents(want ...string) {
	e.t.Helper()
	if got := e.events(); !slices.Equal(got, want) {
		e.t.Fatalf("events %q, want %q", got, want)
	}
}

// exec runs SQL on the board's database from outside, to plant failures.
func (e *env) exec(query string) {
	e.t.Helper()
	pool, err := sql.Open("sqlite", filepath.Join(e.dataDir, "board.db"))
	if err != nil {
		e.t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec("PRAGMA busy_timeout(5000);" + query); err != nil {
		e.t.Fatal(err)
	}
}

// tree lists everything in the media folder.
func (e *env) tree() []string {
	e.t.Helper()
	names := []string{}
	err := filepath.WalkDir(e.mediaDir, func(path string, _ fs.DirEntry, err error) error {
		if path != e.mediaDir {
			rel, _ := filepath.Rel(e.mediaDir, path)
			names = append(names, filepath.ToSlash(rel))
		}
		return err
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return names
}

func (e *env) wantTree(want ...string) {
	e.t.Helper()
	if got := e.tree(); !slices.Equal(got, want) {
		e.t.Fatalf("media folder has %q, want %q", got, want)
	}
}

// wantAgreement checks that every row has its complete file, and that there is
// nothing else in the media folder.
func (e *env) wantAgreement() {
	e.t.Helper()
	ctx := context.Background()
	wantSet := map[string]bool{}
	for _, ids := range must[map[int64][]int64](e.t)(e.d.AttachmentIDs(ctx)) {
		for _, id := range ids {
			a := must[db.Attachment](e.t)(e.d.GetAttachment(ctx, id))
			wantSet[a.ProjectSlug] = true
			wantSet[filepath.ToSlash(folderName(a.ProjectSlug, a.IssueNumber))] = true
			wantSet[filepath.ToSlash(storedPath(a))] = true
			info, err := os.Stat(filepath.Join(e.mediaDir, storedPath(a)))
			if err != nil {
				e.t.Fatal(err)
			}
			if info.Size() != a.SizeBytes {
				e.t.Fatalf("%s has %d bytes, but its row says %d", storedPath(a), info.Size(), a.SizeBytes)
			}
		}
	}
	want := make([]string, 0, len(wantSet))
	for p := range wantSet {
		want = append(want, p)
	}
	got := e.tree()
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		e.t.Fatalf("media folder has %q, but the rows say %q", got, want)
	}
}
