package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ilgampan/internal/board"
	"ilgampan/internal/db"
	"ilgampan/internal/events"
)

const testLimit = 1000 // Bytes per file

// env is a real server with a real board.
type env struct {
	t       *testing.T
	board   *board.Board
	db      *db.DB
	srv     *httptest.Server
	media   string       // The media folder
	players string       // The folder of the web players, which doesn't exist at first
	running atomic.Int32 // Requests being handled
}

func newEnv(t *testing.T, limit int64) *env {
	t.Helper()
	e := &env{t: t}
	dir := t.TempDir()
	e.media = filepath.Join(dir, "media")
	e.players = filepath.Join(dir, "players")
	var err error
	if e.db, err = db.Open(t.Context(), filepath.Join(dir, "board.db"), time.Now); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.db.Close() })
	hub := events.NewHub()
	e.board, err = board.Open(t.Context(), board.Config{DB: e.db, Events: hub, DataDir: dir, MaxFileBytes: limit, Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.board.Close() })

	e.srv = httptest.NewUnstartedServer(nil)
	inner := New(Config{Port: e.srv.Listener.Addr().(*net.TCPAddr).Port, Page: builtPage, Events: hub}, BoardRoutes(e.board), PlayerRoutes(dir))
	e.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.running.Add(1)
		defer e.running.Add(-1)
		inner.ServeHTTP(w, r)
	})
	e.srv.Start()
	t.Cleanup(e.srv.Close)
	return e
}

type reply struct {
	t      *testing.T
	status int
	header http.Header
	body   []byte
}

// send sends one request. The headers are name, value pairs.
func (e *env) send(method, path string, body io.Reader, headers ...string) reply {
	e.t.Helper()
	req, err := http.NewRequestWithContext(e.t.Context(), method, e.srv.URL+path, body)
	if err != nil {
		e.t.Fatal(err)
	}
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	resp, err := e.srv.Client().Do(req)
	if err != nil {
		e.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatalf("%s %s: %v", method, path, err)
	}
	return reply{e.t, resp.StatusCode, resp.Header, data}
}

func (e *env) get(path string, headers ...string) reply {
	e.t.Helper()
	return e.send("GET", path, nil, headers...)
}

func (e *env) json(method, path, body string) reply {
	e.t.Helper()
	return e.send(method, path, strings.NewReader(body), "Content-Type", "application/json")
}

// into checks the status and decodes the body.
func (r reply) into(status int, v any) {
	r.t.Helper()
	if r.status != status {
		r.t.Fatalf("status %d, want %d: %s", r.status, status, r.body)
	}
	if err := json.Unmarshal(r.body, v); err != nil {
		r.t.Fatalf("%v in %s", err, r.body)
	}
}

// refused checks the contract's error shape and part of the message.
func (r reply) refused(status int, text string) {
	r.t.Helper()
	var got map[string]string
	r.into(status, &got)
	if len(got) != 1 || !strings.Contains(got["error"], text) {
		r.t.Errorf("got %s, want an error with %q", r.body, text)
	}
	if ct := r.header.Get("Content-Type"); ct != "application/json" {
		r.t.Errorf("an error has the content type %q", ct)
	}
}

func (e *env) project(slug string) project {
	e.t.Helper()
	var p project
	e.json("POST", "/api/projects", `{"slug":"`+slug+`","name":"오디오 `+slug+`"}`).into(201, &p)
	return p
}

// labels adds labels to a project, besides the default ones.
func (e *env) labels(projectID int64, names ...string) {
	e.t.Helper()
	for _, name := range names {
		var l label
		e.json("POST", fmt.Sprintf("/api/projects/%d/labels", projectID), `{"name":"`+name+`","colour":"#123456"}`).into(201, &l)
	}
}

func labelNames(labels []issueLabel) []string {
	return each(labels, func(l issueLabel) string { return l.Name })
}

// issue creates the project "audio" and an issue. In a new board, both have id 1
// and the issue has number 1.
func (e *env) issue() issueDetail {
	e.t.Helper()
	e.project("audio")
	var d issueDetail
	e.json("POST", "/api/issues", `{"project_id":1,"title":"피아노 울림"}`).into(201, &d)
	return d
}

// review posts a review as an agent, on an issue of the project "audio".
func (e *env) review(number int64, r board.AgentReview) board.Posted {
	e.t.Helper()
	r.Summary = "다시 들어 봐 주세요."
	p, err := e.board.AgentPostReview(e.t.Context(), "audio", number, r)
	if err != nil {
		e.t.Fatal(err)
	}
	return p
}

// part is one field of a form. A nil filename makes it an ordinary field.
type part struct {
	name     string
	filename *string
	value    string
}

func field(name, value string) part { return part{name, nil, value} }
func file(name, value string) part  { return part{"file", &name, value} }

const boundary = "----WebKitFormBoundary7MA4YWxkTrZu0gW"
const formType = "multipart/form-data; boundary=" + boundary

// form writes a form in the way browsers do, with file names as plain UTF-8.
func form(parts ...part) string {
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.header() + p.value + "\r\n")
	}
	return b.String() + "--" + boundary + "--\r\n"
}

func (p part) header() string {
	h := "--" + boundary + "\r\nContent-Disposition: form-data; name=\"" + p.name + "\""
	if p.filename != nil {
		h += "; filename=\"" + strings.NewReplacer(`"`, "%22", "\r", "%0D", "\n", "%0A").Replace(*p.filename) +
			"\"\r\nContent-Type: application/octet-stream"
	}
	return h + "\r\n\r\n"
}

func (e *env) upload(issue string, parts ...part) reply {
	e.t.Helper()
	return e.send("POST", "/api/issues/"+issue+"/attachments", strings.NewReader(form(parts...)), "Content-Type", formType)
}

// newIssueForm creates an issue with a form.
func (e *env) newIssueForm(parts ...part) reply {
	e.t.Helper()
	return e.send("POST", "/api/issues", strings.NewReader(form(parts...)), "Content-Type", formType)
}

func (e *env) uploaded(parts ...part) attachment {
	e.t.Helper()
	var a attachment
	e.upload("1", parts...).into(201, &a)
	return a
}

// files lists every file in the media folder.
func (e *env) files() []string {
	e.t.Helper()
	names := []string{}
	err := filepath.WalkDir(e.media, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			names = append(names, d.Name())
		}
		return nil // A temporary file may go away at any moment.
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return names
}

func (e *env) wantNoFiles() {
	e.t.Helper()
	if got := e.files(); len(got) != 0 {
		e.t.Errorf("the media folder still has %q", got)
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("waited too long for: %s", what)
		}
	}
}

// raw opens a connection and sends the start of an upload that declares size
// bytes of form data.
func (e *env) raw(t *testing.T, path, contentType string, size int) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", e.srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.SetDeadline(time.Now().Add(20 * time.Second))
	write(t, c, []byte("POST "+path+" HTTP/1.1\r\nHost: "+e.srv.Listener.Addr().String()+
		"\r\nContent-Type: "+contentType+"\r\nContent-Length: "+strconv.Itoa(size)+"\r\n\r\n"))
	return c
}

func write(t *testing.T, c net.Conn, b []byte) {
	t.Helper()
	if _, err := c.Write(b); err != nil {
		t.Fatalf("the server stopped reading: %v", err)
	}
}

var zeros = bytes.Repeat([]byte("0"), 1<<20)
