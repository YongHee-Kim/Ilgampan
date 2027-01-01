package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// client makes a connection for each request. Otherwise it may open a spare one
// and send nothing on it, and the program waits up to 5 seconds for that when
// it stops.
var client = &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}

// runAsProgram makes this test binary behave as the real program.
const runAsProgram = "ILGAMPAN_TEST_RUN_MAIN"

func TestMain(m *testing.M) {
	if os.Getenv(runAsProgram) != "" {
		main()
		return
	}
	os.Exit(m.Run())
}

// program is the real program, running in a process of its own.
type program struct {
	*testing.T
	data, url string
	port      int
	cmd       *exec.Cmd
	exited    chan struct{}
	log       *syncBuffer
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func command(port int, data string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], "--no-window", "--port", fmt.Sprint(port), "--data", data)
	cmd.Env = append(os.Environ(), runAsProgram+"=1")
	// A group of its own, so that it can be told to stop without stopping the test.
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
	return cmd
}

func startProgram(t *testing.T) *program {
	t.Helper()
	p := &program{T: t, data: filepath.Join(t.TempDir(), "board data"), port: freePort(t)}
	p.url = fmt.Sprintf("http://127.0.0.1:%d", p.port)
	p.start()
	t.Cleanup(func() {
		p.kill()
		if t.Failed() {
			t.Logf("the program's log:\n%s", p.log)
		}
	})
	return p
}

func (p *program) start() {
	p.Helper()
	p.cmd, p.exited, p.log = command(p.port, p.data), make(chan struct{}), &syncBuffer{}
	p.cmd.Stderr = p.log
	if err := p.cmd.Start(); err != nil {
		p.Fatal(err)
	}
	go func(cmd *exec.Cmd, exited chan struct{}) {
		cmd.Wait()
		close(exited)
	}(p.cmd, p.exited)
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if resp, err := client.Get(p.url + "/api/health"); err == nil {
			resp.Body.Close()
			return
		}
		select {
		case <-p.exited:
			p.Fatal("the program ended at the start")
		default:
		}
		if time.Now().After(deadline) {
			p.Fatal("the program didn't start")
		}
	}
}

// kill ends the program as a crash would, without any clean-up.
func (p *program) kill() {
	p.cmd.Process.Kill()
	<-p.exited
}

// stop ends the program from the console and waits for it. Ctrl+Break reaches a
// program in the same way as Ctrl+C, but unlike Ctrl+C it can be sent to one
// program alone.
func (p *program) stop() {
	p.Helper()
	generate := syscall.NewLazyDLL("kernel32.dll").NewProc("GenerateConsoleCtrlEvent")
	if ok, _, err := generate.Call(syscall.CTRL_BREAK_EVENT, uintptr(p.cmd.Process.Pid)); ok == 0 {
		p.Skipf("this test runs without a console: %v", err)
	}
	select {
	case <-p.exited:
	case <-time.After(shutdownTimeout):
		p.Fatal("the program didn't stop, although only an event stream was open")
	}
}

// send sends a request and decodes the JSON answer into v, unless v is nil.
func (p *program) send(status int, v any, method, path, contentType string, body io.Reader, headers ...string) []byte {
	p.Helper()
	req, err := http.NewRequestWithContext(p.Context(), method, p.url+path, body)
	if err != nil {
		p.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for i := 0; i < len(headers); i += 2 {
		if headers[i] == "Host" {
			req.Host = headers[i+1]
		}
		req.Header.Set(headers[i], headers[i+1])
	}
	resp, err := client.Do(req)
	if err != nil {
		p.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		p.Fatal(err)
	}
	if resp.StatusCode != status {
		p.Fatalf("%s %s: status %d, want %d: %.300s", method, path, resp.StatusCode, status, data)
	}
	if v != nil {
		if err := json.Unmarshal(data, v); err != nil {
			p.Fatalf("%s %s: %v in %.300s", method, path, err, data)
		}
	}
	return data
}

func (p *program) post(status int, v any, path string, body any) {
	p.Helper()
	text, err := json.Marshal(body)
	if err != nil {
		p.Fatal(err)
	}
	p.send(status, v, "POST", path, "application/json", bytes.NewReader(text))
}

type object = map[string]any

type issueJSON struct {
	ID            int64
	Number        int64
	Title         string
	Status        string
	WaitingOn     string `json:"waiting_on"`
	LatestVerdict string `json:"latest_verdict"`
	Comments      []struct {
		ID        int64
		Author    string
		Verdict   string
		Checklist []struct {
			ID         int64
			Mark, Note string
		}
	}
	Attachments []struct {
		ID           int64
		Set, Version string
		URL          string
	}
}

func (p *program) issue() (d issueJSON) {
	p.Helper()
	p.send(200, &d, "GET", "/api/issues/audio/1", "", nil)
	if d.Number != 1 {
		p.Errorf("issue number %d, want 1", d.Number)
	}
	return d
}

func (p *program) wantStatus(status, waitingOn string) {
	p.Helper()
	if d := p.issue(); d.Status != status || d.WaitingOn != waitingOn {
		p.Errorf("status %q, waiting on %q; want %q, %q", d.Status, d.WaitingOn, status, waitingOn)
	}
}

// screenshot uploads a file for a comment that isn't posted yet.
func (p *program) screenshot(name string, content []byte) (id int64) {
	p.Helper()
	var b bytes.Buffer
	form := multipart.NewWriter(&b)
	form.WriteField("draft", "1")
	w, err := form.CreateFormFile("file", name)
	if err != nil {
		p.Fatal(err)
	}
	w.Write(content)
	form.Close()
	var a struct{ ID int64 }
	p.send(201, &a, "POST", "/api/issues/1/attachments", form.FormDataContentType(), &b)
	return a.ID
}

// agent connects in the way that a real agent does, for one conversation.
func (p *program) agent() func(tool string, args object) string {
	p.Helper()
	c := sdk.NewClient(&sdk.Implementation{Name: "e2e", Version: "1"}, nil)
	session, err := c.Connect(p.Context(), &sdk.StreamableClientTransport{Endpoint: p.url + "/mcp", HTTPClient: client}, nil)
	if err != nil {
		p.Fatal(err)
	}
	p.Cleanup(func() { session.Close() })
	return func(tool string, args object) string {
		p.Helper()
		r, err := session.CallTool(p.Context(), &sdk.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			p.Fatalf("%s: %v", tool, err)
		}
		if len(r.Content) != 1 || r.StructuredContent != nil {
			p.Fatalf("%s: want only one text, got %+v", tool, r)
		}
		text := r.Content[0].(*sdk.TextContent).Text
		if r.IsError {
			text = "error: " + text
		}
		return text
	}
}

func want(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// listen returns the lines of the event stream.
func (p *program) listen(ctx context.Context) <-chan string {
	p.Helper()
	req, err := http.NewRequestWithContext(ctx, "GET", p.url+"/api/events", nil)
	if err != nil {
		p.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		p.Fatal(err)
	}
	lines := make(chan string, 100)
	go func() {
		defer close(lines)
		defer resp.Body.Close()
		for s := bufio.NewScanner(resp.Body); s.Scan(); {
			lines <- s.Text()
		}
	}()
	return lines
}

func waitForLine(t *testing.T, lines <-chan string, want string) {
	t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case line, ok := <-lines:
			if !ok {
				t.Fatalf("the event stream ended before %q", want)
			}
			if line == want {
				return
			}
		case <-timeout:
			t.Fatalf("no event %q", want)
		}
	}
}

// TestConversation is a whole review between an agent and the user, with a
// crash in the middle.
func TestConversation(t *testing.T) {
	t.Parallel() // Most of the time, it waits for the program.
	p := startProgram(t)
	p.post(201, nil, "/api/projects", object{"slug": "audio", "name": "오디오"})
	events := p.listen(t.Context())
	waitForLine(t, events, ": connected")

	// The agent posts two versions of a sound.
	work := t.TempDir()
	sounds := map[string][]byte{"before": bytes.Repeat([]byte("before "), 50_000), "new": bytes.Repeat([]byte("new "), 80_000)}
	attachments := []object{}
	for _, version := range []string{"before", "new"} {
		path := filepath.Join(work, "타건 "+version+".wav")
		if err := os.WriteFile(path, sounds[version], 0o644); err != nil {
			t.Fatal(err)
		}
		attachments = append(attachments, object{"path": path, "set": "strikes C4", "version": version})
	}
	call := p.agent()
	want(t, call("create_issue", object{"project": "audio", "title": "Give the piano an echo", "body": "C4 dies away too quickly."}),
		"Created #1 [open] [proj:audio]")
	review := object{"project": "audio", "number": 1, "summary": "The strings now swing.", "agent_name": "claude", "attachments": attachments,
		"checklist": []object{{"text": "C4 lives on", "sets": []string{"strikes C4"}}, {"text": "One sound"}}}
	want(t, call("post_review", review), "Posted review c1 on #1 [proj:audio] [review] (2 attachments)")
	waitForLine(t, events, `data: {"project_id":1,"project_slug":"audio","issue_id":1,"issue_number":1,"kind":"review_request"}`)
	p.wantStatus("review", "human")
	want(t, call("list_issues", object{"inbox": true}), "No issues.")

	// The user hears exactly what the agent posted, from any position.
	d := p.issue()
	for _, a := range d.Attachments {
		if got := p.send(200, nil, "GET", a.URL, "", nil); !bytes.Equal(got, sounds[a.Version]) {
			t.Errorf("version %q isn't the file that was posted", a.Version)
		}
		if got := p.send(206, nil, "GET", a.URL, "", nil, "Range", "bytes=1000-1999"); !bytes.Equal(got, sounds[a.Version][1000:2000]) {
			t.Errorf("version %q: wrong range", a.Version)
		}
	}

	// The user asks for changes, with a screenshot.
	picture := []byte("\x89PNG a screenshot")
	shot := p.screenshot("marked up.png", picture)
	if text := call("get_issue", object{"project": "audio", "number": 1}); strings.Contains(text, "marked up") {
		t.Errorf("the agent sees a file that isn't posted yet:\n%s", text)
	}
	checks := d.Comments[0].Checklist
	verdict := object{"review_id": 1, "verdict": "red", "body": "[2@0:12.4] Still two sounds.", "attachment_ids": []int64{shot},
		"items": []object{{"id": checks[0].ID, "mark": "pass", "note": ""}, {"id": checks[1].ID, "mark": "fail", "note": "Better, but no"}}}
	p.post(200, nil, "/api/issues/1/verdict", verdict)
	p.post(409, nil, "/api/issues/1/verdict", verdict) // The same answer twice
	p.wantStatus("in_progress", "agent")

	// A new session of the agent finds the answer and opens the screenshot.
	call = p.agent()
	want(t, call("list_issues", object{"inbox": true}), "#1 [in_progress] [proj:audio] Give the piano an echo")
	folder := filepath.Join(p.data, "media", "audio", "1") + `\`
	want(t, call("get_issue", object{"project": "audio", "number": 1, "since_comment": 1}), `#1 [in_progress] [proj:audio]
Title: Give the piano an echo
Media: `+folder+`
c2 @human (feedback, red, on c1): [2@0:12.4] Still two sounds.
  3.png "marked up.png"
  check 1 pass
  check 2 fail: Better, but no`)
	if got, err := os.ReadFile(folder + "3.png"); err != nil || !bytes.Equal(got, picture) {
		t.Errorf("the screenshot: %q, %v", got, err)
	}
	want(t, call("reply_issue", object{"project": "audio", "number": 1, "body": "On it."}), "Replied c3 to #1 [proj:audio] [in_progress]")
	want(t, call("list_issues", object{"inbox": true}), "No issues.")

	// The second review waits while the program crashes and starts again.
	want(t, call("post_review", object{"project": "audio", "number": 1, "summary": "One sound now.", "attachments": attachments[1:]}),
		"Posted review c4 on #1 [proj:audio] [review] (1 attachment)")
	p.kill()
	p.start()
	p.wantStatus("review", "human")
	if got := p.send(200, nil, "GET", "/api/media/4", "", nil); !bytes.Equal(got, sounds["new"]) {
		t.Error("a sound changed in the crash")
	}
	p.post(409, nil, "/api/issues/1/verdict", object{"review_id": 1, "verdict": "green", "body": ""}) // Not the latest
	p.post(200, nil, "/api/issues/1/verdict", object{"review_id": 4, "verdict": "green", "body": ""})
	p.wantStatus("closed", "agent")

	// The agent learns that the work was approved.
	call = p.agent()
	want(t, call("list_issues", object{"inbox": true}), "#1 [closed] [proj:audio] Give the piano an echo")
	if text := call("get_issue", object{"project": "audio", "number": 1, "since_comment": 4}); !strings.HasSuffix(text, "\nc5 @human (feedback, green, on c4)") {
		t.Errorf("got:\n%s", text)
	}
	want(t, call("reply_issue", object{"project": "audio", "number": 1, "body": "Thanks."}), "Replied c6 to #1 [proj:audio] [closed]")
	want(t, call("list_issues", object{"inbox": true}), "No issues.")
	if d := p.issue(); d.Status != "closed" || d.LatestVerdict != "green" || len(d.Comments) != 6 {
		t.Errorf("at the end: %+v", d)
	}
}

func TestPerProjectNumbers(t *testing.T) {
	t.Parallel()
	p := startProgram(t)
	p.post(201, nil, "/api/projects", object{"slug": "audio", "name": "Audio"})
	p.post(201, nil, "/api/projects", object{"slug": "video", "name": "Video"})
	call := p.agent()

	want(t, call("create_issue", object{"project": "audio", "title": "Audio issue", "body": "First in audio."}),
		"Created #1 [open] [proj:audio]")
	want(t, call("create_issue", object{"project": "video", "title": "Video issue", "body": "First in video."}),
		"Created #1 [open] [proj:video]")

	var audio, video issueJSON
	p.send(200, &audio, "GET", "/api/issues/audio/1", "", nil)
	p.send(200, &video, "GET", "/api/issues/video/1", "", nil)
	if audio.Number != 1 || audio.Title != "Audio issue" {
		t.Errorf("audio #1: got %+v", audio)
	}
	if video.Number != 1 || video.Title != "Video issue" || video.ID == audio.ID {
		t.Errorf("video #1: got %+v (audio id %d)", video, audio.ID)
	}
	if text := call("get_issue", object{"project": "audio", "number": 1}); !strings.Contains(text, "Title: Audio issue") {
		t.Errorf("audio get_issue:\n%s", text)
	}
	if text := call("get_issue", object{"project": "video", "number": 1}); !strings.Contains(text, "Title: Video issue") {
		t.Errorf("video get_issue:\n%s", text)
	}
}

func TestProgramRefusesOtherWebsitesAndCopies(t *testing.T) {
	t.Parallel()
	p := startProgram(t)
	p.post(201, nil, "/api/projects", object{"slug": "audio", "name": "Audio"})
	list := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	accept := []string{"Accept", "application/json, text/event-stream"}
	p.send(200, nil, "POST", "/mcp", "application/json", strings.NewReader(list), accept...)
	for _, header := range [][]string{{"Host", "evil.example"}, {"Origin", "https://evil.example"}, {"Sec-Fetch-Site", "cross-site"}} {
		headers := append(header, accept...)
		p.send(403, nil, "POST", "/mcp", "application/json", strings.NewReader(list), headers...)
		p.send(403, nil, "DELETE", "/api/projects/1", "", nil, headers...)
		if header[0] != "Origin" { // Without Sec-Fetch-Site, reading is left to the browser's own rules.
			for _, path := range []string{"/", "/api/issues", "/api/events", "/api/media/1"} {
				p.send(403, nil, "GET", path, "", nil, headers...)
			}
		}
	}

	for name, tc := range map[string]struct {
		port       int
		data, text string
	}{
		"same port":   {p.port, filepath.Join(t.TempDir(), "other"), "already in use"},
		"same folder": {freePort(t), p.data, "already using the data folder"},
	} {
		t.Run(name, func(t *testing.T) {
			out, err := command(tc.port, tc.data).CombinedOutput()
			if e, ok := errors.AsType[*exec.ExitError](err); !ok || e.ExitCode() != 1 || !strings.Contains(string(out), tc.text) {
				t.Errorf("a second copy: %v, %s", err, out)
			}
		})
	}
	p.send(200, nil, "GET", "/api/issues", "", nil) // The first copy goes on.
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestProgramStopsFromTheConsole(t *testing.T) {
	t.Parallel()
	p := startProgram(t)
	events := p.listen(t.Context())
	waitForLine(t, events, ": connected")

	p.stop()
	if code := p.cmd.ProcessState.ExitCode(); code != 0 || !strings.Contains(p.log.String(), "Stopped.") {
		t.Errorf("exit code %d", code)
	}
}

// An open page keeps its connections when the board stops, and Windows then
// remembers them for a while. The board must start again at once all the same.
func TestProgramRestartsWithAPageOpen(t *testing.T) {
	t.Parallel()
	p := startProgram(t)
	for _, how := range []string{"stopped", "killed"} {
		for _, path := range []string{"/api/health", "/api/events"} {
			conn, err := net.Dial("tcp4", fmt.Sprintf("127.0.0.1:%d", p.port))
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close() // Only at the end, whatever the board does.
			fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: 127.0.0.1:%d\r\n\r\n", path, p.port)
			if line, err := bufio.NewReader(conn).ReadString('\n'); err != nil || !strings.Contains(line, "200") {
				t.Fatalf("%s: %q, %v", path, line, err)
			}
		}
		if how == "killed" {
			p.kill()
		} else {
			p.stop()
		}
		p.start() // Fails if the program ends, for example because of the port.
	}
}
