package board

import (
	"bytes"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ilgampan/internal/db"
)

// wantOrphans checks which files are in the orphans folder.
func (e *env) wantOrphans(want ...string) {
	e.t.Helper()
	root := filepath.Join(e.dataDir, "orphans")
	got := []string{}
	filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(root, path)
			got = append(got, filepath.ToSlash(rel))
		}
		return nil
	})
	if !slices.Equal(got, want) {
		e.t.Fatalf("orphans %q, want %q", got, want)
	}
}

func (e *env) wantContent(path, want string) {
	e.t.Helper()
	if got, err := os.ReadFile(filepath.Join(e.dataDir, path)); err != nil || string(got) != want {
		e.t.Fatalf("%s has %q (%v), want %q", path, got, err, want)
	}
}

func captureLog(t *testing.T) *bytes.Buffer {
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(old) })
	return &buf
}

// The reason for keeping orphans: with a new database, all media is orphaned.
func TestLostDatabase(t *testing.T) {
	e := newEnv(t)
	upload := func(content string) {
		t.Helper()
		id := e.issue().ID
		must[Attachment](t)(e.Upload(t.Context(), id, Upload{Filename: "a.wav"}, strings.NewReader(content)))
	}
	lose := func() {
		t.Helper()
		e.Board.Close()
		e.d.Close()
		for _, suffix := range []string{"", "-wal", "-shm"} {
			if err := os.Remove(filepath.Join(e.dataDir, "board.db"+suffix)); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
		}
		e.d = must[*db.DB](t)(db.Open(t.Context(), filepath.Join(e.dataDir, "board.db"), e.clock))
		t.Cleanup(func() { e.d.Close() })
		e.reopen()
	}
	upload("first")
	upload("second")
	logged := captureLog(t)
	lose()
	e.wantTree()
	e.wantOrphans("audio/1/1.wav", "audio/2/2.wav")
	summary := logged.String()
	if !strings.Contains(summary, "database: 2.") || !strings.Contains(summary, filepath.Join(e.dataDir, "orphans")) {
		t.Errorf("unclear log: %q", summary)
	}

	// The new database uses the same ids again. Older orphans aren't replaced.
	upload("third")
	e.wantContent("media/audio/1/1.wav", "third")
	lose()
	upload("fourth")
	lose()
	e.wantOrphans("audio/1/1 (2).wav", "audio/1/1 (3).wav", "audio/1/1.wav", "audio/2/2.wav")
	e.wantContent("orphans/audio/1/1.wav", "first")
	e.wantContent("orphans/audio/1/1 (2).wav", "third")
	e.wantContent("orphans/audio/1/1 (3).wav", "fourth")

	logged.Reset()
	e.reopen()
	if logged.Len() > 0 {
		t.Errorf("logged without a reason: %q", logged)
	}
}

func TestExpiredDraftIsDeleted(t *testing.T) {
	e := newEnv(t)
	e.draft(e.issue().ID, "a.png")
	e.advance(draftLifetime + 1e9)
	e.reopen()
	e.wantTree()
	e.wantOrphans()
}

func TestStoringNeverOverwrites(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	id := e.issue().ID
	upload := func() error {
		_, err := e.Upload(ctx, id, Upload{Filename: "a.wav"}, strings.NewReader("new"))
		return err
	}
	old := func() { // At the place of the first attachment
		if err := os.WriteFile(e.plant(`audio\1\1.wav`), []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	old()

	// If the old file can't be moved, the upload fails and leaves it alone.
	release := holdFile(t, filepath.Join(e.mediaDir, "audio", "1", "1.wav"), 1)
	wantErr(t, upload(), KindInternal, "")
	release()
	e.wantTree("audio", "audio/1", "audio/1/1.wav")
	e.wantContent("media/audio/1/1.wav", "old")

	if err := upload(); err != nil {
		t.Fatal(err)
	}
	e.wantAgreement()
	e.wantContent("media/audio/1/1.wav", "new")
	e.wantContent("orphans/audio/1/1.wav", "old")
}

// Deleting a project deletes exactly the files that its rows named.
func TestDeleteProjectKeepsOrphans(t *testing.T) {
	e := newEnv(t)
	p := e.project("audio")
	e.draft(e.issue().ID, "a.png")
	e.plant(`1\9.wav`)
	if err := e.DeleteProject(t.Context(), p.ID); err != nil {
		t.Fatal(err)
	}
	e.wantTree("1", "1/9.wav")
	e.reopen()
	e.wantTree()
	e.wantOrphans("1/9.wav")
}

func TestOrphansStayInside(t *testing.T) {
	e := newEnv(t)
	outside := t.TempDir()
	e.plant(`5\5.wav`)
	junction(t, filepath.Join(e.dataDir, "orphans"), outside)
	e.reopen()
	e.wantTree("5", "5/5.wav")
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Error("a file was moved through a link")
	}
}
