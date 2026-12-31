package api

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ilgampan/internal/events"
)

type stream struct {
	*http.Response
	lines *bufio.Scanner
	leave context.CancelFunc
}

// next returns the next block of lines, up to a blank line. It returns "" at
// the end of the stream. The request's own timeout stops it waiting forever.
func (s *stream) next() string {
	var block []string
	for s.lines.Scan() {
		if s.lines.Text() == "" {
			return strings.Join(block, "\n")
		}
		block = append(block, s.lines.Text())
	}
	return ""
}

// openStream starts a real server and connects to it. The returned channel is
// closed when the server has finished with the stream.
func openStream(t *testing.T, hub *events.Hub, heartbeat time.Duration) (*stream, <-chan struct{}) {
	t.Helper()
	srv := httptest.NewUnstartedServer(nil)
	inner := New(Config{Port: srv.Listener.Addr().(*net.TCPAddr).Port, Page: builtPage, Events: hub, Heartbeat: heartbeat})
	finished := make(chan struct{})
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(finished)
		inner.ServeHTTP(w, r)
	})
	srv.Start()
	t.Cleanup(srv.Close)

	return connect(t, srv), finished
}

// connect opens the event stream of a server.
func connect(t *testing.T, srv *httptest.Server) *stream {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/events", nil)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	s := &stream{resp, bufio.NewScanner(resp.Body), cancel}
	if got := s.next(); got != ": connected" {
		t.Fatalf("first block %q", got)
	}
	return s
}

func waitFor(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream didn't end")
	}
}

func TestEventsAreDelivered(t *testing.T) {
	hub := events.NewHub()
	s, _ := openStream(t, hub, time.Hour)
	if s.StatusCode != 200 || s.Header.Get("Content-Type") != "text/event-stream" || s.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("status %d, headers %v", s.StatusCode, s.Header)
	}
	hub.Publish(events.Event{Name: events.ProjectChanged, ProjectID: 1})
	hub.Publish(events.Event{Name: events.IssueDeleted, ProjectID: 1, ProjectSlug: "audio", IssueID: 42, IssueNumber: 7})
	hub.Publish(events.Event{Name: events.CommentCreated, ProjectID: 1, ProjectSlug: "audio", IssueID: 42, IssueNumber: 7, Kind: "review_request"})
	for _, want := range []string{
		"event: project.changed\ndata: {\"project_id\":1}",
		"event: issue.deleted\ndata: {\"project_id\":1,\"project_slug\":\"audio\",\"issue_id\":42,\"issue_number\":7}",
		"event: comment.created\ndata: {\"project_id\":1,\"project_slug\":\"audio\",\"issue_id\":42,\"issue_number\":7,\"kind\":\"review_request\"}",
	} {
		if got := s.next(); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestChangesSendTheirEvents(t *testing.T) {
	e := newEnv(t, testLimit)
	e.project("core")
	e.json("POST", "/api/issues", `{"project_id":1,"title":"x"}`)
	e.project("audio")
	e.json("POST", "/api/issues", `{"project_id":2,"title":"x"}`) // Its id is 2 and its number 1.
	e.json("POST", "/api/issues/2/comments", `{"body":"x"}`)
	s := connect(t, e.srv)
	const project = "project.changed\ndata: {\"project_id\":2}"
	const issue = "data: {\"project_id\":2,\"project_slug\":\"audio\",\"issue_id\":2,\"issue_number\":1}"
	for _, tc := range []struct{ method, path, body, want string }{
		{"PATCH", "/api/projects/2", `{"name":"새 이름"}`, project},
		{"POST", "/api/projects/2/labels", `{"name":"dsp","colour":"#123456"}`, project},
		{"PATCH", "/api/labels/15", `{"colour":"#654321"}`, project},
		{"DELETE", "/api/labels/15", "", project},
		{"PATCH", "/api/comments/1", `{"body":"y"}`, "issue.changed\n" + issue},
		{"PATCH", "/api/issues/2", `{"assignee":"human"}`, "issue.changed\n" + issue},
		{"DELETE", "/api/issues/2", "", "issue.deleted\n" + issue},
	} {
		if r := e.json(tc.method, tc.path, tc.body); r.status >= 300 {
			t.Fatalf("%s %s: %d %s", tc.method, tc.path, r.status, r.body)
		}
		if got := s.next(); got != "event: "+tc.want {
			t.Errorf("%s %s: got %q, want %q", tc.method, tc.path, got, tc.want)
		}
	}
}

func TestHeartbeat(t *testing.T) {
	s, _ := openStream(t, events.NewHub(), 10*time.Millisecond)
	for range 3 {
		if got := s.next(); got != ": heartbeat" {
			t.Errorf("got %q", got)
		}
	}
}

func TestStreamEndsWhenClientLeaves(t *testing.T) {
	s, finished := openStream(t, events.NewHub(), time.Hour)
	s.leave()
	waitFor(t, finished)
}

func TestStreamEndsWhenHubCloses(t *testing.T) {
	hub := events.NewHub()
	s, finished := openStream(t, hub, time.Hour)
	hub.Close()
	waitFor(t, finished)
	if rest, err := io.ReadAll(s.Body); err != nil || len(rest) != 0 {
		t.Errorf("the stream didn't end cleanly: %q, %v", rest, err)
	}
}

// blockedWriter is a browser that stopped reading: writes wait until released.
type blockedWriter struct {
	*httptest.ResponseRecorder
	writing chan struct{}
	release chan struct{}
}

func (w *blockedWriter) Write(p []byte) (int, error) {
	select {
	case w.writing <- struct{}{}:
	default:
	}
	<-w.release
	return w.ResponseRecorder.Write(p)
}

func TestStalledBrowserIsDisconnected(t *testing.T) {
	hub := events.NewHub()
	w := &blockedWriter{httptest.NewRecorder(), make(chan struct{}, 1), make(chan struct{})}
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		streamEvents(hub, time.Hour)(w, httptest.NewRequest("GET", "/api/events", nil))
	}()
	<-w.writing // The stream is subscribed and stuck in its first write.

	published := make(chan struct{})
	go func() {
		defer close(published)
		for range 1000 {
			hub.Publish(events.Event{Name: events.IssueChanged, ProjectID: 1, IssueID: 1})
		}
	}()
	waitFor(t, published) // Publishing isn't held up by the stuck stream.
	close(w.release)
	waitFor(t, finished) // The stream then ends by itself, so the browser reconnects.
}
