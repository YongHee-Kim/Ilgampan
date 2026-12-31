package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSettingsApplyToEveryConnection(t *testing.T) {
	d, _ := openTest(t)
	want := map[string]string{
		"foreign_keys": "1",
		"busy_timeout": "5000",
		"journal_mode": "wal",
		"synchronous":  "1", // NORMAL
	}
	// Holding the connections open forces the pool to create new ones.
	for i := range 5 {
		conn := must[*sql.Conn](t)(d.pool.Conn(t.Context()))
		defer conn.Close()
		for name, value := range want {
			var got string
			if err := conn.QueryRowContext(t.Context(), "PRAGMA "+name).Scan(&got); err != nil {
				t.Fatal(err)
			}
			if got != value {
				t.Errorf("connection %d: %s = %q, want %q", i, name, got, value)
			}
		}
	}
	if n := d.pool.Stats().OpenConnections; n < 5 {
		t.Errorf("only %d connections were open", n)
	}
}

func TestDeleteProjectCascadesOnEveryConnection(t *testing.T) {
	d, _ := openTest(t)
	ctx := t.Context()
	const projects = 4
	var ids []int64
	var issues []int64
	for i := range projects {
		p := addProject(t, d, fmt.Sprintf("p%d", i))
		addLabels(t, d, p.ID, "a", "b")
		is := must[Issue](t)(d.CreateIssue(ctx, NewIssue{ProjectID: p.ID, Author: AuthorAgent, Title: "x", Labels: []string{"a", "b"}}))
		setStatus(t, d, is.ID, StatusReview)
		r := addReview(t, d, is.ID, NewChecklistItem{Text: "one"})
		addVerdict(t, d, is.ID, r.ID, VerdictRed)
		addFile(t, d, NewAttachment{IssueID: is.ID, CommentID: &r.ID})
		addFile(t, d, NewAttachment{IssueID: is.ID, Draft: true})
		ids = append(ids, p.ID)
		issues = append(issues, is.ID)
	}

	// Delete each project on its own connection by keeping the others busy.
	for i, id := range ids {
		conn := must[*sql.Conn](t)(d.pool.Conn(ctx))
		defer conn.Close()
		deleted := must[[]int64](t)(d.DeleteProject(ctx, id))
		if len(deleted) != 1 || deleted[0] != issues[i] {
			t.Errorf("DeleteProject returned issues %v, want [%d]", deleted, issues[i])
		}
	}
	for _, table := range []string{"projects", "labels", "issues", "issue_labels", "issue_events", "comments", "checklist_items", "attachments"} {
		if n := count(t, d, table); n != 0 {
			t.Errorf("%s still has %d rows", table, n)
		}
	}
	if _, err := d.DeleteProject(ctx, ids[0]); !errors.Is(err, ErrNotFound) {
		t.Errorf("second delete: %v, want ErrNotFound", err)
	}
}

func userVersion(t *testing.T, d *DB) int {
	t.Helper()
	var v int
	if err := d.pool.QueryRowContext(t.Context(), "PRAGMA user_version").Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestMigrateFromEmptyAndReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "board.db")
	d, err := Open(t.Context(), path, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	if v := userVersion(t, d); v != len(migrations) {
		t.Errorf("version = %d, want %d", v, len(migrations))
	}
	addProject(t, d, "kept")
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}

	d = openAt(t, path, time.Now)
	if v := userVersion(t, d); v != len(migrations) {
		t.Errorf("version after reopening = %d, want %d", v, len(migrations))
	}
	must[Project](t)(d.GetProjectBySlug(t.Context(), "kept"))
}

// Switching a new file to WAL mode ignores busy_timeout, so Open must retry.
func TestOpenTogether(t *testing.T) {
	path := filepath.Join(t.TempDir(), "board.db")
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			d, err := Open(t.Context(), path, time.Now)
			if err != nil {
				t.Errorf("Open: %v", err)
				return
			}
			d.Close()
		})
	}
	wg.Wait()
}

func TestOpenRefusesNewerVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "board.db")
	d, err := Open(t.Context(), path, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.pool.Exec("PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	d.Close()

	_, err = Open(t.Context(), path, time.Now)
	if !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("got %v, want ErrNewerSchema", err)
	}
	for _, part := range []string{path, "99", fmt.Sprintf("up to %d", len(migrations))} {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("message %q doesn't mention %q", err, part)
		}
	}
}

func TestFailedMigrationIsUndone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "board.db")
	d := openAt(t, path, time.Now)
	steps := slices.Concat(migrations, []string{"CREATE TABLE extra (x);", "SELECT * FROM missing;"})
	if err := migrate(t.Context(), d.pool, path, time.Now, steps); err == nil {
		t.Fatal("want an error")
	}
	if v := userVersion(t, d); v != len(migrations) {
		t.Errorf("version = %d, want %d", v, len(migrations))
	}
	var n int
	d.pool.QueryRow("SELECT COUNT(*) FROM sqlite_schema WHERE name = 'extra'").Scan(&n)
	if n != 0 {
		t.Error("the failed step left a table behind")
	}
	steps = steps[:len(migrations)+1]
	if err := migrate(t.Context(), d.pool, path, time.Now, steps); err != nil {
		t.Fatal(err)
	}
	if v := userVersion(t, d); v != len(migrations)+1 {
		t.Errorf("version = %d, want %d", v, len(migrations)+1)
	}
}

func TestOddPaths(t *testing.T) {
	names := []string{"with space", "hash#tag", "100% done %41 %2", "한글 ünï 🎹", "a&b=c+d;e'f", "_pragma=foreign_keys(0)"}
	if runtime.GOOS != "windows" {
		names = append(names, "what?mode=memory")
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), name)
			if err := os.Mkdir(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, name+".db")
			d := openAt(t, path, time.Now)
			addProject(t, d, "p")
			if _, err := os.Stat(path); err != nil {
				t.Errorf("the database is somewhere else: %v", err)
			}
			var fk int
			if err := d.pool.QueryRow("PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
				t.Errorf("foreign_keys = %d, %v", fk, err)
			}
			entries := must[[]os.DirEntry](t)(os.ReadDir(filepath.Dir(dir)))
			if len(entries) != 1 {
				t.Errorf("stray files beside the folder: %v", entries)
			}
		})
	}
}

func TestRelativePath(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	openAt(t, "board.db", time.Now)
	if _, err := os.Stat(filepath.Join(dir, "board.db")); err != nil {
		t.Error(err)
	}
}

// Windows doesn't allow '?' in a file name, so check the connection string.
func TestDataSourceEscapesPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a?b#c%20.db")
	dsn := must[string](t)(dataSource(path))
	if strings.Count(dsn, "?") != 1 || strings.Contains(dsn, "#") {
		t.Errorf("unescaped characters in %s", dsn)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimPrefix(u.Path, "/"); got != strings.TrimPrefix(filepath.ToSlash(path), "/") {
		t.Errorf("path = %q, want %q", got, path)
	}
	if u.Query().Get("_txlock") != "immediate" {
		t.Errorf("_txlock is missing from %s", dsn)
	}
}

func TestOpenMissingFolder(t *testing.T) {
	d, err := Open(t.Context(), filepath.Join(t.TempDir(), "missing", "board.db"), time.Now)
	if err == nil {
		d.Close()
		t.Fatal("want an error")
	}
	if strings.Contains(err.Error(), "memory") {
		t.Errorf("misleading message: %v", err)
	}
}

func TestConcurrentWriters(t *testing.T) {
	d, _ := openTest(t)
	ctx := t.Context()
	p := addProject(t, d, "p")
	is := addIssue(t, d, p.ID, "busy")
	const workers, rounds = 12, 25

	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			for range rounds {
				var err error
				if w%2 == 0 {
					_, err = d.AddComment(ctx, NewComment{IssueID: is.ID, Author: AuthorAgent, Body: "x"})
				} else {
					// Reading before writing fails with a deferred transaction.
					err = d.Update(ctx, func(w *Writer) error {
						i, err := w.GetIssue(ctx, is.ID)
						if err != nil {
							return err
						}
						title := i.Title + "."
						if _, err := w.UpdateIssue(ctx, user, is.ID, IssueUpdate{Title: &title}); err != nil {
							return err
						}
						_, err = w.AddComment(ctx, NewComment{IssueID: is.ID, Author: AuthorHuman, Body: "x"})
						return err
					})
				}
				if err != nil {
					t.Errorf("writer %d: %v", w, err)
					return
				}
				if _, err := d.ListIssues(ctx, IssueFilter{}); err != nil {
					t.Errorf("reader %d: %v", w, err)
					return
				}
			}
		})
	}
	wg.Wait()

	got := must[Issue](t)(d.GetIssue(ctx, is.ID))
	if got.CommentCount != workers*rounds {
		t.Errorf("%d comments, want %d", got.CommentCount, workers*rounds)
	}
	if dots := strings.Count(got.Title, "."); dots != workers/2*rounds {
		t.Errorf("%d title updates, want %d: some were lost", dots, workers/2*rounds)
	}
}

func TestReadsDontTakeTheWriteLock(t *testing.T) {
	d, _ := openTest(t)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second) // Less than busy_timeout
	defer cancel()
	addProject(t, d, "p")

	err := d.Update(ctx, func(w *Writer) error {
		if _, err := w.CreateProject(ctx, NewProject{Slug: "q", Name: "q"}); err != nil {
			return err
		}
		// These use other connections while this one holds the write lock.
		projects, err := d.ListProjects(ctx)
		if err != nil {
			return fmt.Errorf("plain read: %w", err)
		}
		if len(projects) != 1 {
			t.Errorf("a plain read saw %d projects, want 1", len(projects))
		}
		return d.View(ctx, func(r *Reader) error {
			_, err := r.ListProjects(ctx)
			return err
		})
	})
	if err != nil {
		t.Fatal(err)
	}

	// A write must succeed while a View is open, and the View must not see it.
	err = d.View(ctx, func(r *Reader) error {
		before, err := r.ListProjects(ctx)
		if err != nil {
			return err
		}
		if _, err := d.CreateProject(ctx, NewProject{Slug: "r", Name: "r"}); err != nil {
			return fmt.Errorf("write during View: %w", err)
		}
		after, err := r.ListProjects(ctx)
		if len(before) != 2 || len(after) != 2 {
			t.Errorf("View saw %d then %d projects, want 2 both times", len(before), len(after))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestUpdateRollsBack(t *testing.T) {
	d, _ := openTest(t)
	ctx := t.Context()
	stop := errors.New("stop")
	add := func(w *Writer) {
		if _, err := w.CreateProject(ctx, NewProject{Slug: "p", Name: "p"}); err != nil {
			t.Fatal(err)
		}
	}

	if err := d.Update(ctx, func(w *Writer) error { add(w); return stop }); err != stop {
		t.Errorf("got %v, want the callback's own error", err)
	}
	if n := count(t, d, "projects"); n != 0 {
		t.Errorf("%d projects after an error, want 0", n)
	}

	func() {
		defer func() { recover() }()
		d.Update(ctx, func(w *Writer) error { add(w); panic("boom") })
	}()
	if n := count(t, d, "projects"); n != 0 {
		t.Errorf("%d projects after a panic, want 0", n)
	}
	addProject(t, d, "p") // The write lock was released.
}
