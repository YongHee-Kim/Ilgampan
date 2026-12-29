package api

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestUpload(t *testing.T) {
	e := newEnv(t, testLimit)
	e.issue()
	a := e.uploaded(field("version", "새것"), field("set", "타건 C4"), file(`C:\작업\소리.WAV`, "RIFF"))
	if a.ID != 1 || a.CommentID != nil || a.Set != "타건 C4" || a.Version != "새것" || a.Filename != "소리.WAV" ||
		a.Ext != ".wav" || a.MimeType != "audio/wav" || a.MediaType != "audio" || a.SizeBytes != 4 || a.URL != "/api/media/1" {
		t.Errorf("got %+v", a)
	}
	if r := e.get(a.URL); r.status != 200 || string(r.body) != "RIFF" {
		t.Errorf("got %d %q", r.status, r.body)
	}
	var d issueDetail
	e.get("/api/issues/1").into(200, &d)
	if len(d.Attachments) != 1 || d.Attachments[0] != a {
		t.Errorf("got %+v", d.Attachments)
	}
	if a := e.uploaded(file("empty.png", "")); a.SizeBytes != 0 {
		t.Errorf("got %+v", a)
	}
}

func TestUploadLimit(t *testing.T) {
	e := newEnv(t, testLimit)
	e.issue()
	if a := e.uploaded(file("just.bin", strings.Repeat("x", testLimit))); a.SizeBytes != testLimit {
		t.Errorf("got %+v", a)
	}
	e.upload("1", file("over.bin", strings.Repeat("x", testLimit+1))).refused(413, "limit of 1000 bytes")
	if got := e.files(); len(got) != 1 {
		t.Errorf("the media folder has %q", got)
	}
}

func TestBadUploadsLeaveNothing(t *testing.T) {
	e := newEnv(t, testLimit)
	e.issue()
	good := file("a.png", "x")
	for name, tc := range map[string]struct {
		body string
		text string
	}{
		"no fields":         {form(), "Attach a file"},
		"no file":           {form(field("draft", "1")), "Attach a file"},
		"file without name": {form(field("file", "text")), "must be a file"},
		"field after file":  {form(good, field("draft", "1")), `"draft" must come before the file`},
		"two files":         {form(good, good), "one file at a time"},
		"repeated field":    {form(field("set", "a"), field("set", "b"), good), `"set" is there twice`},
		"unknown field":     {form(field("name", "a"), good), `Unknown field "name"`},
		"draft not 1":       {form(field("draft", "true"), good), `"draft" must be 1`},
		"set only":          {form(field("set", "a"), good), "both a set and a version"},
		"long field":        {form(field("set", strings.Repeat("a", maxFieldBytes+1)), good), "too long"},
		"bad text":          {form(field("set", "\xff"), field("version", "a"), good), "UTF-8"},
		"no end":            {strings.TrimSuffix(form(good), "--"+boundary+"--\r\n"), "stopped before the whole file"},
		"not a form":        {"hello", "valid form"},
		"empty":             {"", "valid form"},
	} {
		t.Run(name, func(t *testing.T) {
			r := e.send("POST", "/api/issues/1/attachments", strings.NewReader(tc.body), "Content-Type", formType)
			r.t = t
			r.refused(400, tc.text)
			e.wantNoFiles()
		})
	}
	e.upload("99", good).refused(404, "no issue #99")
	for _, contentType := range []string{"application/json", "multipart/form-data", ""} {
		e.send("POST", "/api/issues/1/attachments", strings.NewReader(form(good)), "Content-Type", contentType).refused(400, "multipart/form-data")
	}
	var d issueDetail
	e.get("/api/issues/1").into(200, &d)
	if len(d.Attachments) != 0 {
		t.Errorf("stored %+v", d.Attachments)
	}
	e.wantNoFiles()
}

// A browser sends the whole request before it reads the answer. If the server
// closed the connection earlier, the write or the read here would fail.
func TestRefusalReachesAClientThatIsStillSending(t *testing.T) {
	e := newEnv(t, testLimit)
	e.issue()
	const megabytes = 64
	head, tail := file("큰 영상.mp4", "").header(), "\r\n--"+boundary+"--\r\n"
	for name, tc := range map[string]struct {
		path, contentType, head string
		status                  int
	}{
		"file too large":  {"/api/issues/1/attachments", formType, head, 413},
		"no such issue":   {"/api/issues/99/attachments", formType, head, 404},
		"wrong field":     {"/api/issues/1/attachments", formType, field("x", "").header() + "\r\n" + head, 400},
		"JSON too large":  {"/api/projects", "application/json", "", 413},
		"not JSON at all": {"/api/projects", "text/plain", "", 400},
	} {
		t.Run(name, func(t *testing.T) {
			c := e.raw(t, tc.path, tc.contentType, len(tc.head)+megabytes*len(zeros)+len(tail))
			write(t, c, []byte(tc.head))
			for range megabytes {
				write(t, c, zeros)
			}
			write(t, c, []byte(tail))
			resp, err := http.ReadResponse(bufio.NewReader(c), nil)
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			reply{t, resp.StatusCode, resp.Header, body}.refused(tc.status, "")
		})
	}
	e.wantNoFiles()
}

// A video of several gigabytes takes longer to refuse than a client may be
// silent. The user must still learn that it is too large.
func TestRefusalWaitsWhileDataArrives(t *testing.T) {
	old := drainTimeout
	drainTimeout = 300 * time.Millisecond
	t.Cleanup(func() { drainTimeout = old }) // Before the server closes, no request runs any more.
	e := newEnv(t, testLimit)
	e.issue()
	const parts = 15
	head, tail := file("큰 영상.mp4", "").header(), "\r\n--"+boundary+"--\r\n"
	c := e.raw(t, "/api/issues/1/attachments", formType, len(head)+parts*len(zeros)+len(tail))
	write(t, c, []byte(head))
	for range parts {
		write(t, c, zeros)
		time.Sleep(drainTimeout / 5)
	}
	write(t, c, []byte(tail))
	answer := func(c net.Conn) {
		t.Helper()
		resp, err := http.ReadResponse(bufio.NewReader(c), nil)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		reply{t, resp.StatusCode, resp.Header, body}.refused(413, "limit of 1000 bytes")
	}
	answer(c)

	// A client that stops sending is answered too, and doesn't hold the request open.
	silent := e.raw(t, "/api/issues/1/attachments", formType, 1<<40)
	write(t, silent, []byte(head+strings.Repeat("0", testLimit+1)))
	answer(silent)
}

func TestAbortedUploadLeavesNothing(t *testing.T) {
	e := newEnv(t, 1<<30)
	e.issue()
	c := e.raw(t, "/api/issues/1/attachments", formType, 100<<20)
	write(t, c, []byte(file("끊김.mp4", "").header()))
	for range 3 {
		write(t, c, zeros)
	}
	eventually(t, "the temporary file", func() bool { return len(e.files()) == 1 })
	c.Close()
	eventually(t, "the end of the request", func() bool { return e.running.Load() == 0 })
	e.wantNoFiles()
	var d issueDetail
	e.get("/api/issues/1").into(200, &d)
	if len(d.Attachments) != 0 {
		t.Errorf("stored %+v", d.Attachments)
	}
	// Nothing was recorded either, not even as a draft.
	if ids, err := e.db.AttachmentIDs(t.Context()); err != nil || len(ids) != 0 {
		t.Errorf("records %v, %v", ids, err)
	}
}
