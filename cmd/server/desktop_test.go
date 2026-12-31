package main

import (
	"bytes"
	"context"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ilgampan/internal/board"
	"ilgampan/internal/db"
	"ilgampan/internal/events"
)

func TestAppIconPNG(t *testing.T) {
	raw := appIconPNG()
	if len(raw) == 0 {
		t.Fatal("empty icon")
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("decode icon PNG: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 64 || b.Dy() != 64 {
		t.Errorf("icon size = %dx%d, want 64x64", b.Dx(), b.Dy())
	}
}

func TestSingleInstanceID(t *testing.T) {
	a := singleInstanceID(`E:\Depot\Ilgampan\data`)
	b := singleInstanceID(`e:\depot\ilgampan\data\`)
	c := singleInstanceID(`E:\Other\data`)
	if a != b {
		t.Errorf("expected same id for equivalent paths: %q vs %q", a, b)
	}
	if a == c {
		t.Errorf("expected distinct ids for different folders: %q", a)
	}
	if !strings.HasPrefix(a, "ilgampan-") {
		t.Errorf("unexpected id format: %q", a)
	}
}

func TestIsExternalWebURL(t *testing.T) {
	for _, valid := range []string{"https://github.com/YongHee-Kim/Ilgampan", "http://example.com/a?b=1"} {
		if !isExternalWebURL(valid) {
			t.Errorf("expected %q to be valid", valid)
		}
	}
	for _, invalid := range []string{"", "file:///C:/Windows/win.ini", "javascript:alert(1)", "https://", "mailto:a@b.com"} {
		if isExternalWebURL(invalid) {
			t.Errorf("expected %q to be rejected", invalid)
		}
	}
}

func TestMigrationManagerCopiesWithoutDeletingSource(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	src := t.TempDir()
	dst := filepath.Join(t.TempDir(), "migrated")

	if err := os.WriteFile(filepath.Join(src, "board.db"), []byte("db-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	mediaDir := filepath.Join(src, "media", "1")
	if err := os.MkdirAll(mediaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mediaDir, "1.png"), []byte("png-data"), 0o644); err != nil {
		t.Fatal(err)
	}

	var m migrationManager
	// Reject destination inside source.
	if _, err := m.start(src, filepath.Join(src, "sub"), false); err == nil {
		t.Fatal("expected subpath destination to be rejected")
	}
	// Reject identical source and destination.
	if _, err := m.start(src, src, false); err == nil {
		t.Fatal("expected identical destination to be rejected")
	}

	if _, err := m.start(src, dst, true); err != nil {
		t.Fatalf("start migration: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		st := m.snapshot()
		if st.State == "done" {
			if st.CopiedFiles != 2 || st.TotalFiles != 2 {
				t.Errorf("copied %d/%d files, want 2/2", st.CopiedFiles, st.TotalFiles)
			}
			break
		}
		if st.State == "error" {
			t.Fatalf("migration failed: %s", st.Error)
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for migration: %+v", st)
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Verify destination has copied files and source was NOT deleted.
	if got, err := os.ReadFile(filepath.Join(dst, "media", "1", "1.png")); err != nil || string(got) != "png-data" {
		t.Errorf("destination media file = %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(src, "board.db")); err != nil {
		t.Errorf("original board.db should not be deleted: %v", err)
	}
}

func TestWatchReviewsNotifiesOnlyOnReviewRequest(t *testing.T) {
	dir := t.TempDir()
	hub := events.NewHub()
	b, closeBoard, err := openBoard(dir, 1<<20, hub)
	if err != nil {
		t.Fatal(err)
	}
	defer closeBoard()

	p, err := b.CreateProject(t.Context(), db.NewProject{Slug: "akbo", Name: "Akbo"})
	if err != nil {
		t.Fatal(err)
	}
	issue, err := b.CreateIssue(t.Context(), board.NewIssue{ProjectID: p.ID, Title: "Piano attack brightness"})
	if err != nil {
		t.Fatal(err)
	}

	got := make(chan reviewNotice, 4)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		watchReviews(ctx, hub, b, func(n reviewNotice) error {
			got <- n
			return nil
		})
	}()

	// Wait until watchReviews has subscribed by posting a normal note first,
	// followed by a real review request.
	time.Sleep(20 * time.Millisecond)

	if _, err := b.AgentReply(t.Context(), "akbo", issue.Number, board.AgentReply{
		AgentName: "claude",
		Body:      "Starting work.",
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := b.AgentPostReview(t.Context(), "akbo", issue.Number, board.AgentReview{
		AgentName: "claude",
		Summary:   "Please listen to the updated attack.",
	}); err != nil {
		t.Fatal(err)
	}

	select {
	case n := <-got:
		if !strings.Contains(n.Title, "akbo #1") {
			t.Errorf("title = %q, want project and issue number", n.Title)
		}
		if n.Body != "Piano attack brightness" {
			t.Errorf("body = %q, want issue title", n.Body)
		}
		if n.LaunchURI != "ilgampan://issues/akbo/1" {
			t.Errorf("launch = %q, want ilgampan://issues/akbo/1", n.LaunchURI)
		}
		if gotHash := parseOpenHash(n.LaunchURI); gotHash != "#/issues/akbo/1" {
			t.Errorf("parseOpenHash = %q, want #/issues/akbo/1", gotHash)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for review notification")
	}

	cancel()
	<-done

	if len(got) != 0 {
		t.Errorf("got %d unexpected extra notifications", len(got))
	}
}

func TestBackupManagerCopiesAndPrunes(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	dataDir := t.TempDir()
	backupRoot := filepath.Join(t.TempDir(), "backups")

	hub := events.NewHub()
	b, closeBoard, err := openBoard(dataDir, 1<<20, hub)
	if err != nil {
		t.Fatal(err)
	}
	defer closeBoard()

	if _, err := b.CreateProject(t.Context(), db.NewProject{Slug: "demo", Name: "Demo"}); err != nil {
		t.Fatal(err)
	}
	mediaDir := filepath.Join(dataDir, "media", "1")
	if err := os.MkdirAll(mediaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mediaDir, "1.png"), []byte("png-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Pre-populate two older backup folders so retention=2 prunes the oldest.
	old1 := filepath.Join(backupRoot, backupPrefix+"2025-01-01-000001")
	old2 := filepath.Join(backupRoot, backupPrefix+"2025-01-02-000001")
	for _, d := range []string{old1, old2} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	var m backupManager
	// Reject backup root inside data folder.
	if _, err := m.start(b, dataDir, filepath.Join(dataDir, "sub"), 2); err == nil {
		t.Fatal("expected subpath backup root to be rejected")
	}

	st, err := m.start(b, dataDir, backupRoot, 2)
	if err != nil {
		t.Fatalf("start backup: %v", err)
	}
	snapDir := st.DestDir

	deadline := time.Now().Add(5 * time.Second)
	for {
		cur := m.snapshot()
		if cur.State == "done" {
			if cur.CopiedFiles != 2 || cur.TotalFiles != 2 {
				t.Errorf("copied %d/%d files, want 2/2", cur.CopiedFiles, cur.TotalFiles)
			}
			break
		}
		if cur.State == "error" {
			t.Fatalf("backup failed: %s", cur.Error)
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for backup: %+v", cur)
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Verify snapshot contains valid SQLite DB and copied media file.
	snapDB, err := db.Open(t.Context(), filepath.Join(snapDir, "board.db"), time.Now)
	if err != nil {
		t.Fatalf("open backup db: %v", err)
	}
	projects, err := snapDB.ListProjects(t.Context())
	snapDB.Close()
	if err != nil || len(projects) != 1 || projects[0].Slug != "demo" {
		t.Errorf("backup projects = %+v, err = %v", projects, err)
	}
	if got, err := os.ReadFile(filepath.Join(snapDir, "media", "1", "1.png")); err != nil || string(got) != "png-bytes" {
		t.Errorf("backup media file = %q, %v", got, err)
	}
	// Verify oldest backup was pruned (retention=2 keeps old2 and snapDir).
	if _, err := os.Stat(old1); !os.IsNotExist(err) {
		t.Errorf("expected oldest backup %s to be pruned, stat err = %v", old1, err)
	}
	if _, err := os.Stat(old2); err != nil {
		t.Errorf("expected second-newest backup %s to remain: %v", old2, err)
	}
}
