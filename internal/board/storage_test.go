package board

import (
	"database/sql"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"ilgampan/internal/db"
)

// denyWrite stops everyone from creating or changing files in a test's folder,
// as a read-only data folder does.
func denyWrite(t *testing.T, dir string) {
	t.Helper()
	const everyone = "*S-1-1-0"
	icacls := func(args ...string) {
		if out, err := exec.Command("icacls", append([]string{dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("icacls: %v: %s", err, out)
		}
	}
	t.Cleanup(func() { icacls("/remove:d", everyone) })
	icacls("/deny", everyone+":(OI)(CI)(WD,AD)")
}

// wantNamed checks that an error names the problem and the data folder.
func (e *env) wantNamed(err error, problem string) {
	e.t.Helper()
	wantErr(e.t, err, KindInternal, problem)
	if _, message := Explain(err); !strings.Contains(message, e.dataDir) {
		e.t.Errorf("%q doesn't name the data folder %s", message, e.dataDir)
	}
}

func TestReadOnlyDataFolderIsNamed(t *testing.T) {
	e := newEnv(t)
	issue := e.issue()
	denyWrite(t, e.dataDir)

	_, err := e.Upload(t.Context(), issue.ID, Upload{Filename: "a.png"}, strings.NewReader("x"))
	e.wantNamed(err, "can't write to its data folder")
}

func TestReadOnlyDatabaseIsNamed(t *testing.T) {
	e := newEnv(t)
	issue := e.issue()
	if err := e.d.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(e.dataDir, "board.db")
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(path, 0o644) })
	var err error
	if e.d, err = db.Open(t.Context(), path, e.clock); err != nil {
		t.Fatal(err)
	}
	e.reopen()

	_, err = e.CreateProject(t.Context(), db.NewProject{Slug: "new", Name: "New"})
	e.wantNamed(err, "can't write to its data folder")
	_, err = e.AddNote(t.Context(), issue.ID, NewNote{Body: "Hello"})
	e.wantNamed(err, "can't write to its data folder")
	_, err = e.AgentReply(t.Context(), issue.ID, AgentReply{Body: "Hello"})
	e.wantNamed(err, "can't write to its data folder")
}

// fullDatabase is SQLite's own error for a full disk, which a page limit also
// gives.
func fullDatabase(t *testing.T) error {
	t.Helper()
	d, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	d.SetMaxOpenConns(1) // Each connection has its own memory.
	for _, query := range []string{"CREATE TABLE t (b BLOB)", "PRAGMA max_page_count = 2"} {
		if _, err := d.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	_, err = d.Exec("INSERT INTO t VALUES (zeroblob(100000))")
	if err == nil {
		t.Fatal("the database didn't fill up")
	}
	return err
}

func TestFullDiskIsNamed(t *testing.T) {
	e := newEnv(t)
	e.wantNamed(e.inDataFolder(fullDatabase(t)), "The disk is full")
	for _, code := range []syscall.Errno{errorDiskFull, errorHandleDiskFull, errorDiskQuota} {
		e.wantNamed(e.inDataFolder(&fs.PathError{Op: "write", Path: "upload.tmp", Err: code}), "The disk is full")
	}
	e.wantNamed(e.inDataFolder(&fs.PathError{Op: "write", Path: "upload.tmp", Err: errorWriteProtect}), "can't write")
}

func TestOtherFailuresAreNotBlamedOnTheFolder(t *testing.T) {
	e := newEnv(t)
	for _, err := range []error{
		e.inDataFolder(io.ErrUnexpectedEOF),
		// The source, such as an agent's file, couldn't be read.
		e.inDataFolder(readError{&fs.PathError{Op: "read", Path: "a.wav", Err: syscall.ERROR_ACCESS_DENIED}}),
	} {
		wantErr(t, err, KindInternal, "Its log has the details")
	}
	if err := e.inDataFolder(nil); err != nil {
		t.Errorf("no error became %v", err)
	}
}
