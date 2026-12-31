package db

import (
	"bytes"
	"database/sql"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// useMigrations makes Open behave as a version of the program with these steps.
// To add steps to the released ones, use later.
func useMigrations(t *testing.T, steps ...string) {
	released := migrations
	migrations = steps
	t.Cleanup(func() { migrations = released })
}

func later(steps ...string) []string { return slices.Concat(migrations, steps) }

func captureLog(t *testing.T) *bytes.Buffer {
	var b bytes.Buffer
	log.SetOutput(&b)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return &b
}

func backups(t *testing.T, path string) []string {
	t.Helper()
	return must[[]string](t)(filepath.Glob(filepath.Join(filepath.Dir(path), "*backup*")))
}

// wantBackup checks that a backup is a complete old database: one file, with
// the version and the projects that it had.
func wantBackup(t *testing.T, backup string, version, projects int) {
	t.Helper()
	// Read-only, as anything else would add files beside it.
	uri := url.URL{Scheme: "file", Path: "/" + filepath.ToSlash(backup), RawQuery: "mode=ro"}
	pool := must[*sql.DB](t)(sql.Open("sqlite", uri.String()))
	defer pool.Close()
	var v, n, extra int
	var check string
	if err := pool.QueryRow(`SELECT (SELECT user_version FROM pragma_user_version), (SELECT COUNT(*) FROM projects),
		(SELECT COUNT(*) FROM sqlite_schema WHERE name = 'extra'), (SELECT integrity_check FROM pragma_integrity_check)`).
		Scan(&v, &n, &extra, &check); err != nil {
		t.Fatal(err)
	}
	if v != version || n != projects || extra != 0 || check != "ok" {
		t.Errorf("backup has version %d, %d projects, %d new tables, check %q; want version %d, %d projects", v, n, extra, check, version, projects)
	}
}

func TestUpgradeMakesABackup(t *testing.T) {
	logged := captureLog(t)
	path := filepath.Join(t.TempDir(), "board 한글 #1.db")
	clock := newClock()
	d := openAt(t, path, clock.Now)
	addProject(t, d, "first")
	if got := backups(t, path); len(got) != 0 || logged.Len() != 0 {
		t.Errorf("a new database: backups %q, log %q", got, logged)
	}

	// Leave d open, so that the last change is only in the -wal file.
	addProject(t, d, "second")
	if data := must[[]byte](t)(os.ReadFile(path)); bytes.Contains(data, []byte("second")) {
		t.Fatal("the change is in the main file already, so this proves nothing")
	}
	base := len(migrations)
	useMigrations(t, later("CREATE TABLE extra (x);")...)
	upgraded := openAt(t, path, clock.Now)
	if v := userVersion(t, upgraded); v != base+1 {
		t.Errorf("version = %d, want %d", v, base+1)
	}
	first := fmt.Sprintf("%s.v%d-2026-12-29-213000.backup", path, base)
	if got := backups(t, path); len(got) != 1 || got[0] != first {
		t.Fatalf("backups %q, want %q", got, first)
	}
	wantBackup(t, first, base, 2)
	if s := logged.String(); strings.Count(s, "\n") != 1 || !strings.Contains(s, first) {
		t.Errorf("logged %q", s)
	}

	openAt(t, path, clock.Now) // Nothing to upgrade
	if got := backups(t, path); len(got) != 1 {
		t.Errorf("backups after reopening: %q", got)
	}
}

func TestFailedUpgradeLeavesTheOldDatabase(t *testing.T) {
	captureLog(t)
	path := filepath.Join(t.TempDir(), "board.db")
	clock := newClock()
	d := openAt(t, path, clock.Now)
	addProject(t, d, "kept")

	// The first new step works, but must not stay without the second one.
	released := migrations
	base := len(released)
	useMigrations(t, later("CREATE TABLE extra (x); DELETE FROM projects;", "SELECT * FROM missing;")...)
	for range 2 { // At the same second, so that the names would be the same.
		if _, err := Open(t.Context(), path, clock.Now); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("migration %d", base+2)) {
			t.Fatalf("got %v", err)
		}
	}
	got := backups(t, path)
	if len(got) != 2 {
		t.Fatalf("backups: %q", got)
	}
	for _, b := range got {
		wantBackup(t, b, base, 1)
	}

	migrations = released
	old := openAt(t, path, clock.Now)
	must[Project](t)(old.GetProjectBySlug(t.Context(), "kept"))
}

func TestNoUpgradeWithoutABackup(t *testing.T) {
	captureLog(t)
	path := filepath.Join(t.TempDir(), "board.db")
	d := openAt(t, path, newClock().Now)
	addProject(t, d, "kept")
	// A folder with this name can't be replaced by the unfinished copy.
	if err := os.MkdirAll(filepath.Join(path+".backup.tmp", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	base := len(migrations)
	useMigrations(t, later("CREATE TABLE extra (x);")...)
	if _, err := Open(t.Context(), path, newClock().Now); err == nil || !strings.Contains(err.Error(), "backing it up failed") {
		t.Fatalf("got %v", err)
	}
	if v := userVersion(t, d); v != base {
		t.Errorf("version = %d, want %d", v, base)
	}
}

// TestDropCascades backs the warning at migrations.
func TestDropCascades(t *testing.T) {
	d, _ := openTest(t)
	addIssue(t, d, addProject(t, d, "p").ID, "x")
	if _, err := d.pool.Exec("DROP TABLE projects"); err != nil {
		t.Fatal(err)
	}
	if n := count(t, d, "issues"); n != 0 {
		t.Errorf("%d issues left; the warning is out of date", n)
	}
}
