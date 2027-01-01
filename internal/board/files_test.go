package board

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"ilgampan/internal/db"
)

func TestUpload(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	id := e.issue().ID
	e.events()
	a := must[Attachment](t)(e.Upload(ctx, id, Upload{Filename: `C:\fakepath\Strike.WAV`, Set: " C4 ", Version: " new "}, strings.NewReader("sound")))
	if a.Filename != "Strike.WAV" || a.Ext != ".wav" || a.MimeType != "audio/wav" || a.MediaType != MediaAudio ||
		a.SizeBytes != 5 || a.Set != "C4" || a.Version != "new" || a.CommentID != nil || a.Draft {
		t.Errorf("unexpected attachment: %+v", a)
	}
	e.wantEvents("attachment.created")
	e.wantTree("audio", "audio/1", "audio/1/1.wav")

	got, f, err := e.OpenMedia(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if content, _ := io.ReadAll(f); string(content) != "sound" || got != a {
		t.Errorf("read %q, %+v", content, got)
	}
	onDisk := filepath.Join(e.get(id).MediaDir, a.StoredName())
	if content, err := os.ReadFile(onDisk); !filepath.IsAbs(onDisk) || string(content) != "sound" {
		t.Errorf("%s: %q, %v", onDisk, content, err)
	}

	upload := func(u Upload) error {
		_, err := e.Upload(ctx, id, u, strings.NewReader("x"))
		return err
	}
	wantErr(t, upload(Upload{Filename: "a.wav", Set: "C4", Version: "new"}), KindInvalid, "already has version")
	wantErr(t, upload(Upload{Filename: "a.wav", Set: "C4"}), KindInvalid, "both a set and a version")
	wantErr(t, upload(Upload{Filename: "a\xff.wav"}), KindInvalid, "UTF-8")
	wantErr(t, upload(Upload{Filename: strings.Repeat("a", 256)}), KindInvalid, "file name has 256")
	_, err = e.Upload(ctx, 99, Upload{Filename: "a"}, iotest.ErrReader(errors.New("must not be read")))
	wantErr(t, err, KindNotFound, "no issue #99")
	_, _, err = e.OpenMedia(ctx, 99)
	wantErr(t, err, KindNotFound, "no attachment 99")
	e.wantEvents()
	e.wantAgreement()

	// Drafts can be shown in the composer.
	if _, f, err := e.OpenMedia(ctx, e.draft(id, "a.png").ID); err != nil {
		t.Error(err)
	} else {
		f.Close()
	}
	if err := os.Remove(onDisk); err != nil {
		t.Fatal(err)
	}
	_, _, err = e.OpenMedia(ctx, a.ID)
	wantErr(t, err, KindNotFound, "missing from the media folder")
}

func TestFilenames(t *testing.T) {
	for _, c := range []struct{ in, display, ext string }{
		{"a.PNG", "a.PNG", ".png"},
		{"../../etc/a.tar.gz", "a.tar.gz", ".gz"},
		{`..\..\a.wav`, "a.wav", ".wav"},
		{"", "file", ""},
		{"..", "..", ""},
		{"folder/", "file", ""},
		{"no extension", "no extension", ""},
		{"a.w v", "a.w v", ""},
		{"a.wav:stream", "a.wav:stream", ""},
		{"a.é", "a.é", ""},
		{"a." + strings.Repeat("x", 17), "a." + strings.Repeat("x", 17), ""},
		{"a\r\nb.txt", "ab.txt", ".txt"},
		{"악보.mid", "악보.mid", ".mid"},
	} {
		check := checker{}
		if display, ext := check.filename(c.in); display != c.display || ext != c.ext || check.err != nil {
			t.Errorf("%q: got %q, %q, %v", c.in, display, ext, check.err)
		}
	}
}

func TestMediaTypes(t *testing.T) {
	for ext, want := range map[string]string{
		".png": "image image/png", ".jpg": "image image/jpeg", ".jpeg": "image image/jpeg", ".gif": "image image/gif",
		".webp": "image image/webp", ".avif": "image image/avif",
		".mp4": "video video/mp4", ".webm": "video video/webm", ".mov": "video video/quicktime",
		".wav": "audio audio/wav", ".mp3": "audio audio/mpeg", ".ogg": "audio audio/ogg", ".flac": "audio audio/flac", ".m4a": "audio audio/mp4",
		".svg": "other application/octet-stream", ".html": "other application/octet-stream", "": "other application/octet-stream",
	} {
		if media, mime := mediaTypeOf(ext); string(media)+" "+mime != want {
			t.Errorf("%q: got %s %s, want %s", ext, media, mime, want)
		}
	}
}

func TestSizeLimit(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	id := e.issue().ID
	send := func(size int) error {
		_, err := e.Upload(ctx, id, Upload{Filename: "a.bin"}, strings.NewReader(strings.Repeat("x", size)))
		return err
	}
	attach := func(size int) error {
		_, err := e.postReview(ctx, id, AgentReview{Attachments: []LocalFile{{Path: e.file("a.bin", size)}}})
		return err
	}
	for _, size := range []int{0, testLimit} {
		if err := errors.Join(send(size), attach(size)); err != nil {
			t.Fatalf("%d bytes: %v", size, err)
		}
	}
	wantErr(t, send(testLimit+1), KindTooLarge, "The file is larger than the limit of 1000 bytes")
	wantErr(t, attach(testLimit+1), KindTooLarge, "larger than the limit")
	e.wantAgreement()

	// An endless upload stops at the limit.
	_, err := e.Upload(ctx, id, Upload{Filename: "a.bin"}, endless{})
	wantErr(t, err, KindTooLarge, "limit")
	e.wantAgreement()

	e.maxBytes = 100 << 20
	if got := e.tooLarge("It").Error(); got != "It is larger than the limit of 100 MB." {
		t.Error(got)
	}
}

type endless struct{}

func (endless) Read(p []byte) (int, error) { return len(p), nil }

// failCommit makes the commit itself fail for a file with the name bad.wav.
const failCommit = `
	CREATE TABLE trap (id INTEGER REFERENCES projects(id) DEFERRABLE INITIALLY DEFERRED);
	CREATE TRIGGER fail_commit AFTER INSERT ON attachments WHEN NEW.filename = 'bad.wav'
	BEGIN INSERT INTO trap VALUES (-1); END;`

// Each case breaks one step of posting a review with three files, for real
// where possible. Whatever fails, nothing may be left behind.
func TestReviewFailures(t *testing.T) {
	type state struct {
		*env
		ctx    context.Context
		cancel func()
		paths  []string // good.wav, bad.wav, last.wav
	}
	rewrite := func(change func(path string) error) func(*testing.T, *state) {
		return func(t *testing.T, s *state) {
			s.afterCheck = func() {
				if err := change(s.paths[1]); err != nil {
					t.Error(err)
				}
			}
		}
	}
	block := func(t *testing.T, s *state, path string) {
		path = filepath.Join(s.mediaDir, path)
		if err := os.MkdirAll(filepath.Join(path, "in the way"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.RemoveAll(path) })
	}
	cases := []struct {
		name  string
		plant func(*testing.T, *state)
		kind  Kind
		text  string
		left  []string // Only what the test itself planted
	}{
		{"missing file", func(t *testing.T, s *state) { s.paths[2] += "x" }, KindInvalid, "File not found", nil},
		{"file too large", func(t *testing.T, s *state) { s.file("bad.wav", testLimit+1) }, KindTooLarge, "bad.wav", nil},
		{"file in use", func(t *testing.T, s *state) { holdFile(t, s.paths[1], 0) }, KindInvalid, "Another program may be using", nil},
		{"read fails half-way", func(t *testing.T, s *state) { lockRange(t, s.paths[1], 50) }, KindInvalid, "Can't read all of", nil},
		{"file grows", rewrite(func(p string) error { return os.WriteFile(p, make([]byte, 101), 0o644) }), KindInvalid, "changed while", nil},
		{"file grows past the limit", rewrite(func(p string) error { return os.WriteFile(p, make([]byte, testLimit+1), 0o644) }), KindTooLarge, "limit", nil},
		{"file shrinks", rewrite(func(p string) error { return os.Truncate(p, 10) }), KindInvalid, "changed while", nil},
		{"file is rewritten", rewrite(func(p string) error { return os.Chtimes(p, time.Now(), time.Now().Add(time.Hour)) }), KindInvalid, "changed while", nil},
		{"caller gives up", func(t *testing.T, s *state) { s.afterCheck = s.cancel }, KindInternal, "", nil},
		{"issue is deleted meanwhile", func(t *testing.T, s *state) {
			s.afterCheck = func() { s.exec(`PRAGMA foreign_keys(1); DELETE FROM projects`) }
		}, KindNotFound, "no issue", nil},
		{"media folder unusable", func(t *testing.T, s *state) { s.media.Close() }, KindInternal, "", nil},
		{"comment fails", func(t *testing.T, s *state) {
			s.exec(`CREATE TRIGGER f BEFORE INSERT ON comments BEGIN SELECT RAISE(ABORT, 'x'); END`)
		}, KindInternal, "", nil},
		{"row fails", func(t *testing.T, s *state) {
			s.exec(`CREATE TRIGGER f BEFORE INSERT ON attachments WHEN NEW.filename = 'bad.wav' BEGIN SELECT RAISE(ABORT, 'x'); END`)
		}, KindInternal, "", nil},
		{"rename fails", func(t *testing.T, s *state) { block(t, s, "audio/1/2.wav") }, KindInternal, "", []string{"audio", "audio/1", "audio/1/2.wav", "audio/1/2.wav/in the way"}},
		{"status fails", func(t *testing.T, s *state) {
			s.exec(`CREATE TRIGGER f BEFORE UPDATE OF status ON issues WHEN NEW.status = 'review' BEGIN SELECT RAISE(ABORT, 'x'); END`)
		}, KindInternal, "", nil},
		{"commit fails", func(t *testing.T, s *state) { s.exec(failCommit) }, KindInternal, "", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := &state{env: newEnv(t)}
			s.ctx, s.cancel = context.WithCancel(t.Context())
			defer s.cancel()
			id := s.issue().ID
			s.paths = []string{s.file("good.wav", 100), s.file("bad.wav", 100), s.file("last.wav", 100)}
			s.events()
			c.plant(t, s)
			_, err := s.postReview(s.ctx, id, AgentReview{Summary: "x", Attachments: []LocalFile{
				{Path: s.paths[0]}, {Path: s.paths[1]}, {Path: s.paths[2]},
			}})
			wantErr(t, err, c.kind, c.text)
			s.wantEvents()
			s.wantTree(append([]string{}, c.left...)...)
			if n := len(must[map[int64][]int64](t)(s.d.AttachmentIDs(t.Context()))); n != 0 {
				t.Errorf("%d issues still have attachments", n)
			}
			if d, err := s.Issue(t.Context(), id, CommentRange{}); err == nil && (d.CommentCount != 0 || d.Status != db.StatusOpen) {
				t.Errorf("the issue changed: %+v", d)
			}
		})
	}
}

func TestUploadFailures(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	id := e.issue().ID
	first := e.draft(id, "keep.wav")
	e.events()
	send := func(name string, r io.Reader) error {
		_, err := e.Upload(ctx, id, Upload{Filename: name}, r)
		e.wantEvents()
		e.wantAgreement()
		return err
	}

	lost := errors.New("connection lost")
	err := send("a.wav", io.MultiReader(strings.NewReader("half"), iotest.ErrReader(lost)))
	wantErr(t, err, KindInvalid, "upload stopped")
	if !errors.Is(err, lost) {
		t.Error("the cause isn't available")
	}

	e.exec(failCommit)
	wantErr(t, send("bad.wav", strings.NewReader("x")), KindInternal, "")

	// The rolled back id is used again, for a different file.
	next := must[Attachment](t)(e.Upload(ctx, id, Upload{Filename: "next.png"}, strings.NewReader("next")))
	if next.ID != first.ID+1 {
		t.Errorf("id %d", next.ID)
	}
	e.wantAgreement()

	if err := os.WriteFile(filepath.Join(e.mediaDir, "audio", "2"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	second := e.issue().ID
	_, err = e.Upload(ctx, second, Upload{Filename: "a.wav"}, strings.NewReader("x"))
	wantErr(t, err, KindInternal, "")
	if e.get(second).AttachmentCount != 0 {
		t.Error("a row was left behind")
	}
	// Undoing must not delete what was in the way.
	e.wantTree("audio", "audio/1", "audio/1/1.wav", "audio/1/2.png", "audio/2")
}

func TestMigrateLegacyMediaFolders(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	// Create a second project so issue ID != issue number.
	e.issue() // audio #1 (id 1)
	core := e.project("core")
	issue := must[IssueDetail](t)(e.CreateIssue(ctx, NewIssue{ProjectID: core.ID, Title: "Core task"})) // core #1 (id 2)
	a := must[Attachment](t)(e.Upload(ctx, issue.ID, Upload{Filename: "clip.wav"}, strings.NewReader("sound")))

	// Simulate an older board where the file still lives at media/<issue_id>/<file>.
	newPath := filepath.Join(e.mediaDir, "core", "1", a.StoredName())
	legacyDir := filepath.Join(e.mediaDir, strconv.FormatInt(issue.ID, 10))
	legacyPath := filepath.Join(legacyDir, a.StoredName())
	if err := os.MkdirAll(legacyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(newPath, legacyPath); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(filepath.Join(e.mediaDir, "core", "1"))
	_ = os.Remove(filepath.Join(e.mediaDir, "core"))

	// Reopening migrates the file to media/core/1/<file> and removes the empty legacy folder.
	e.reopen()
	e.wantTree("core", "core/1", "core/1/"+a.StoredName())
	e.wantOrphans()
	_, f, err := e.OpenMedia(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	content, _ := io.ReadAll(f)
	f.Close()
	if string(content) != "sound" {
		t.Errorf("migrated content = %q, want sound", content)
	}
}

// A slow upload must not stop anyone from writing.
func TestCopyingDoesNotLockTheDatabase(t *testing.T) {
	e := newEnv(t)
	id := e.issue().ID
	r, w := io.Pipe()
	done := make(chan error)
	go func() {
		_, err := e.Upload(context.Background(), id, Upload{Filename: "slow.wav"}, r)
		done <- err
	}()
	if _, err := w.Write([]byte("first half")); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if _, err := e.AddNote(ctx, id, NewNote{Body: "x"}); err != nil {
		t.Errorf("blocked by the upload: %v", err)
	}
	if _, err := e.Upload(ctx, id, Upload{Filename: "quick.wav"}, strings.NewReader("x")); err != nil {
		t.Errorf("blocked by the upload: %v", err)
	}
	w.Close()
	if err := <-done; err != nil {
		t.Error(err)
	}
	e.wantAgreement()
}
