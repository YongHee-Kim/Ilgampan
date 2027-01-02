package board

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// holdFile opens a file so that others may only use it as share allows.
// Opening with write access ensures FILE_FLAG_BACKUP_SEMANTICS (used by os.Open
// on Windows) cannot bypass share=0 when running with SeBackupPrivilege.
func holdFile(t *testing.T, path string, share uint32) (unlock func()) {
	t.Helper()
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ|syscall.GENERIC_WRITE, share, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	unlock = func() {
		if !closed {
			closed = true
			syscall.CloseHandle(h)
		}
	}
	t.Cleanup(unlock)
	return unlock
}

// lockRange makes reading a file fail from the given offset on.
func lockRange(t *testing.T, path string, from uint32) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	const exclusive = 2
	lock := lockFileEx
	ok, _, err := lock.Call(f.Fd(), exclusive, 0, 1, 0, uintptr(unsafe.Pointer(&syscall.Overlapped{Offset: from})))
	if ok == 0 {
		t.Fatal(err)
	}
}

func junction(t *testing.T, link, target string) {
	t.Helper()
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		t.Fatalf("mklink: %v: %s", err, out)
	}
	t.Cleanup(func() { os.Remove(link) }) // Removes only the link.
}

func TestAgentPaths(t *testing.T) {
	e := newEnv(t)
	id := e.issue().ID
	good := e.file("a.wav", 3)
	if err := os.WriteFile(good+":hidden", []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	attach := func(path string) error {
		_, err := e.postReview(t.Context(), id, AgentReview{Attachments: []LocalFile{{Path: path}}})
		return err
	}
	for _, c := range []struct{ path, text string }{
		{"", "must be absolute"},
		{"a.wav", "must be absolute"},
		{`.\a.wav`, "must be absolute"},
		{`\a.wav`, "must be absolute"},
		{good[:2] + "a.wav", "must be absolute"},
		{`\\server.invalid\share\a.wav`, "network and device paths"},
		{`//server.invalid/share/a.wav`, "network and device paths"},
		{`\/server.invalid/share/a.wav`, "network and device paths"},
		{`\\?\UNC\server.invalid\share\a.wav`, "network and device paths"},
		{`\\?\` + good, "network and device paths"},
		{`\??\` + good, "network and device paths"},
		{`\\.\COM1`, "network and device paths"},
		{`\\.\pipe\x`, "network and device paths"},
		{`\\.\PhysicalDrive0`, "network and device paths"},
		{e.work + `\NUL`, "name of a device"},
		{e.work + `\con`, "name of a device"},
		{e.work + `\COM1`, "name of a device"},
		{e.work + `\sub\..\aux`, "name of a device"},
		{e.work + `\NUL\a.wav`, "name of a device"},
		{e.work + `\CONIN$`, "name of a device"},
		{good + ":hidden", "colon"},
		{good + "::$DATA", "colon"},
		{good + "\x00", "isn't valid text"},
		{good + "\xff", "UTF-8"},
		{e.work, "is a folder"},
		{e.work[:3], "is a folder"},
		{good + "x", "File not found"},
		{good + `\a.wav`, "File not found"},
	} {
		start := time.Now()
		err := attach(c.path)
		if err == nil {
			t.Errorf("%q was accepted", c.path)
			continue
		}
		wantErr(t, err, KindInvalid, c.text)
		if d := time.Since(start); d > time.Second {
			t.Errorf("%q took %v", c.path, d)
		}
	}
	e.wantTree()

	for _, path := range []string{good, strings.ReplaceAll(good, `\`, "/"), e.work + `\sub\..\A.WAV`} {
		if err := attach(path); err != nil {
			t.Errorf("%q: %v", path, err)
		}
	}
	e.wantAgreement()
}

// Windows ignores these endings when it opens a file. The name must too, or the
// user gets a download instead of a player.
func TestAgentPathEndings(t *testing.T) {
	e := newEnv(t)
	id := e.issue().ID
	good := e.file("a.wav", 3)
	for _, ending := range []string{`\`, "/", ".", " ", `. .\`} {
		p, err := e.postReview(t.Context(), id, AgentReview{Attachments: []LocalFile{{Path: good + ending}}})
		if err != nil {
			t.Errorf("%q: %v", ending, err)
			continue
		}
		if a := p.Attachments[0]; a.Filename != "a.wav" || a.MediaType != MediaAudio {
			t.Errorf("%q: stored as %q, %s", ending, a.Filename, a.MediaType)
		}
	}
	e.wantAgreement()
}

func TestAgentPathsThroughLinks(t *testing.T) {
	e := newEnv(t)
	id := e.issue().ID
	good := e.file("a.wav", 3)
	attach := func(path string) error {
		_, err := e.postReview(t.Context(), id, AgentReview{Attachments: []LocalFile{{Path: path}}})
		return err
	}
	links := t.TempDir()
	junction(t, filepath.Join(links, "work"), e.work)
	junction(t, filepath.Join(links, "again"), filepath.Join(links, "work"))
	if err := attach(filepath.Join(links, "again", "a.wav")); err != nil {
		t.Errorf("a local junction must work: %v", err)
	}
	if got, err := localPath(filepath.Join(links, "again", "a.wav")); err != nil || !strings.EqualFold(got, good) {
		t.Errorf("resolved to %q, %v", got, err)
	}
	junction(t, filepath.Join(links, "loop"), filepath.Join(links, "loop"))
	wantErr(t, attach(filepath.Join(links, "loop", "a.wav")), KindInvalid, "too many links")
	e.wantAgreement()
}

func TestLinkTargets(t *testing.T) {
	for _, c := range []struct{ target, want string }{
		{`C:\y\a.wav`, `C:\y\a.wav`},
		{`\x\a.wav`, `C:\x\a.wav`},
		{`..\a.wav`, `C:\work\a.wav`},
		{`\\server.invalid\share\a.wav`, ""},
		{`\\.\COM1`, ""},
		{`NUL`, ""},
	} {
		got, reason := checkPath(linkTarget(`C:\work\sub\link`, c.target))
		if got != c.want || (reason == "") != (c.want != "") {
			t.Errorf("%q: got %q, %q", c.target, got, reason)
		}
	}
}

func TestLinkToTheNetwork(t *testing.T) {
	e := newEnv(t)
	id := e.issue().ID
	remote := filepath.Join(e.work, "remote.wav")
	if err := os.Symlink(`\\server.invalid\share\a.wav`, remote); err != nil {
		t.Skipf("symbolic links need a privilege here: %v", err)
	}
	start := time.Now()
	_, err := e.postReview(t.Context(), id, AgentReview{Attachments: []LocalFile{{Path: remote}}})
	wantErr(t, err, KindInvalid, "network and device paths")
	if d := time.Since(start); d > time.Second {
		t.Errorf("took %v, so the network was used", d)
	}
}

// plant writes a file into the media folder behind the board's back.
func (e *env) plant(path string) string {
	e.t.Helper()
	path = filepath.Join(e.mediaDir, path)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		e.t.Fatal(err)
	}
	return path
}

const tempName = "upload-ABCDEFGHIJKLMNOPQRSTUVWXYZ.tmp"

func TestCleanUp(t *testing.T) {
	e := newEnv(t)
	id := e.issue().ID
	old := e.draft(id, "old.png")
	e.advance(draftLifetime - time.Hour)
	recent := e.draft(id, "recent.png")
	posted := must[Attachment](t)(e.Upload(t.Context(), id, Upload{Filename: "body.wav"}, strings.NewReader("x")))
	e.advance(time.Hour)

	// Exactly 24 hours isn't older than 24 hours.
	e.reopen()
	e.wantTree("audio", "audio/1", "audio/1/1.png", "audio/1/2.png", "audio/1/3.wav")
	e.advance(time.Second)

	e.plant(tempName)
	e.plant(`audio\1\3.png`) // The id exists, but not with this extension.
	e.plant(`audio\1\77.wav`)
	e.plant(`audio\1\78`)
	e.plant(`55\5.wav`)
	// Things that the board never makes, so it must leave them alone.
	e.plant("notes.txt")
	e.plant(`audio\1\mine.wav`)
	e.plant(`audio\1\sub\5.wav`)
	e.plant(`66\holiday.jpg`)
	e.plant(`photos\1.jpg`)
	e.reopen()
	e.wantTree("66", "66/holiday.jpg", "audio", "audio/1", "audio/1/2.png", "audio/1/3.wav", "audio/1/mine.wav", "audio/1/sub", "audio/1/sub/5.wav",
		"notes.txt", "photos", "photos/1.jpg")
	e.wantOrphans("55/5.wav", "audio/1/3.png", "audio/1/77.wav", "audio/1/78")
	_, _, err := e.OpenMedia(t.Context(), old.ID)
	wantErr(t, err, KindNotFound, "no attachment")
	for _, a := range []Attachment{recent, posted} {
		_, f, err := e.OpenMedia(t.Context(), a.ID)
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
}

func TestCleanUpStaysInside(t *testing.T) {
	e := newEnv(t)
	p := e.project("audio")
	id := e.issue().ID
	e.draft(id, "a.png")
	outside := t.TempDir()
	for _, name := range []string{"5.wav", tempName} {
		if err := os.WriteFile(filepath.Join(outside, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	untouched := func() {
		t.Helper()
		for _, name := range []string{"5.wav", tempName} {
			if _, err := os.Stat(filepath.Join(outside, name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	junction(t, filepath.Join(e.mediaDir, "88"), outside)                // A folder without an issue
	junction(t, filepath.Join(e.mediaDir, "audio", "1", "9"), outside)   // Inside an issue's folder
	junction(t, filepath.Join(e.mediaDir, "audio", "2"), outside)        // Where the next issue's folder goes
	if err := os.Symlink(filepath.Join(outside, "5.wav"), filepath.Join(e.mediaDir, "audio", "1", "10.wav")); err != nil {
		t.Logf("without a symbolic link: %v", err)
	}
	e.reopen()
	untouched()

	// Nothing is written or served through a link either.
	second := e.issue().ID
	_, err := e.Upload(t.Context(), second, Upload{Filename: "a.wav"}, strings.NewReader("x"))
	wantErr(t, err, KindInternal, "")
	untouched()
	if entries, _ := os.ReadDir(outside); len(entries) != 2 {
		t.Errorf("%d files outside, want 2", len(entries))
	}
	if err := e.DeleteProject(t.Context(), p.ID); err != nil {
		t.Fatal(err)
	}
	untouched()
}

func TestDeleteProject(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	p := e.project("audio")
	first, second := e.issue().ID, e.issue().ID
	e.draft(first, "a.png")
	e.draft(second, "b.png")
	other := e.project("core")
	kept := must[IssueDetail](t)(e.CreateIssue(ctx, NewIssue{ProjectID: other.ID, Title: "x"})).ID
	e.draft(kept, "c.png")
	e.events()

	unlock := holdFile(t, filepath.Join(e.mediaDir, "audio", "1", "1.png"), syscall.FILE_SHARE_READ)
	if err := e.DeleteProject(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	e.wantEvents("project.changed")
	e.wantTree("audio", "audio/1", "audio/1/1.png", "core", "core/1", "core/1/3.png")
	e.wantOrphans()
	_, err := e.Issue(ctx, first, CommentRange{})
	wantErr(t, err, KindNotFound, "no issue")

	e.reopen() // Still locked: skipped again, without failing.
	e.wantTree("audio", "audio/1", "audio/1/1.png", "core", "core/1", "core/1/3.png")
	unlock()
	e.reopen()
	e.wantAgreement()
	e.wantOrphans("audio/1/1.png") // By now, it looks like any other file without a row.
}
