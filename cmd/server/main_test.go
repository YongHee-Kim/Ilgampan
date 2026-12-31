package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ilgampan/internal/api"
	"ilgampan/internal/board"
	"ilgampan/internal/db"
	"ilgampan/internal/events"
	"ilgampan/web"
)

func TestDataFolderIgnoresWorkingDirectory(t *testing.T) {
	localAppData := t.TempDir()
	t.Setenv("LOCALAPPDATA", localAppData)
	want := filepath.Join(localAppData, "Ilgampan")
	for range 2 {
		if got, err := resolveDataDir(""); err != nil || got != want {
			t.Errorf("got %q, %v; want %q", got, err, want)
		}
		t.Chdir(t.TempDir())
	}
}

func TestParseFlags(t *testing.T) {
	full := filepath.Join(t.TempDir(), "board")
	got, err := parseFlags(nil)
	if want := (options{port: 48080, maxUploadMB: 100}); err != nil || got != want {
		t.Errorf("defaults: %+v, %v", got, err)
	}
	got, err = parseFlags([]string{"--port", "9000", "--data", full, "--max-upload-mb", "5", "--no-window"})
	if want := (options{port: 9000, data: full, maxUploadMB: 5, noWindow: true}); err != nil || got != want {
		t.Errorf("all flags: %+v, %v", got, err)
	}
	for _, args := range [][]string{
		{"--port", "0"}, {"--port", "65536"}, {"--port", "x"}, {"--max-upload-mb", "0"}, {"extra"}, {"--host", "0.0.0.0"},
		{"--data", "board"}, {"--data", `.\board`}, {"--data", `\board`}, {"--data", `C:board`},
	} {
		if _, err := parseFlags(args); err == nil {
			t.Errorf("%q was accepted", args)
		}
	}
}

func TestListen(t *testing.T) {
	ln, err := listen(0)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	addr := ln.Addr().(*net.TCPAddr)
	if addr.IP.String() != "127.0.0.1" {
		t.Errorf("listening on %s", addr)
	}
	second, err := listen(addr.Port)
	if err == nil {
		second.Close()
		t.Fatal("the same port was opened twice")
	}
	if !strings.Contains(err.Error(), "already in use") || !strings.Contains(err.Error(), fmt.Sprint(addr.Port)) {
		t.Errorf("unclear message: %v", err)
	}
}

func TestListenNoticesProgramOnAllAddresses(t *testing.T) {
	if os.Getenv("ILGAMPAN_TEST_WILDCARD") != "1" {
		t.Skip("set ILGAMPAN_TEST_WILDCARD=1 to run (binding 0.0.0.0 triggers Windows Firewall prompts for temp test binaries)")
	}
	other, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	ln, err := listen(other.Addr().(*net.TCPAddr).Port)
	if err == nil {
		ln.Close()
		t.Fatal("took over a port that another program is using")
	}
	if !strings.Contains(err.Error(), "already in use") {
		t.Errorf("unclear message: %v", err)
	}
}

func TestShutdownWithOpenEventStream(t *testing.T) {
	ln, err := listen(0)
	if err != nil {
		t.Fatal(err)
	}
	hub := events.NewHub()
	handler := api.New(api.Config{Port: ln.Addr().(*net.TCPAddr).Port, Page: web.Dist(), Events: hub})
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	stopped := make(chan error, 1)
	go func() { stopped <- serve(ctx, ln, handler, hub) }()

	client := &http.Client{Timeout: 10 * time.Second}
	defer client.CloseIdleConnections()
	resp, err := client.Get("http://" + ln.Addr().String() + "/api/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body := bufio.NewReader(resp.Body)
	if line, err := body.ReadString('\n'); err != nil || line != ": connected\n" {
		t.Fatalf("got %q, %v", line, err)
	}

	start := time.Now()
	stop()
	select {
	case err := <-stopped:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(shutdownTimeout + 5*time.Second):
		t.Fatal("the server didn't stop")
	}
	// Reaching the timeout would mean the stream had to be cut off.
	if took := time.Since(start); took >= shutdownTimeout {
		t.Errorf("stopping took %s", took)
	}
	if _, err := io.ReadAll(body); err != nil {
		t.Errorf("the stream didn't end cleanly: %v", err)
	}
}

func TestBoardKeepsItsDataAndItsFolder(t *testing.T) {
	dir := t.TempDir()
	hub := events.NewHub()
	b, closeBoard, err := openBoard(dir, 1000, hub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.CreateProject(t.Context(), db.NewProject{Slug: "audio", Name: "오디오"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := openBoard(dir, 1000, hub); err == nil || !strings.Contains(err.Error(), "already using") {
		t.Errorf("a second board on the same folder: %v", err)
	}
	closeBoard()

	b, closeBoard, err = openBoard(dir, 1000, hub)
	if err != nil {
		t.Fatal(err)
	}
	defer closeBoard()
	if p, err := b.Projects(t.Context()); err != nil || len(p) != 1 || p[0].Name != "오디오" {
		t.Errorf("after a restart: %+v, %v", p, err)
	}
}

func TestDamagedDatabaseStopsWithOneLine(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "board.db")
	if err := os.WriteFile(path, []byte(strings.Repeat("this is not a database ", 100)), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, err := openBoard(dir, 1000, events.NewHub())
	if err == nil || !strings.Contains(err.Error(), path) || strings.Contains(err.Error(), "\n") {
		t.Errorf("got %v", err)
	}
	// Nothing may still hold the file, or the user can't move it away.
	if err := os.Remove(path); err != nil {
		t.Error(err)
	}
}

func TestShutdownWithStalledUpload(t *testing.T) {
	t.Parallel() // It waits for the whole shutdownTimeout.
	dir := t.TempDir()
	hub := events.NewHub()
	b, closeBoard, err := openBoard(dir, 1<<20, hub)
	if err != nil {
		t.Fatal(err)
	}
	p, err := b.CreateProject(t.Context(), db.NewProject{Slug: "audio", Name: "Audio"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.CreateIssue(t.Context(), board.NewIssue{ProjectID: p.ID, Title: "Echo"}); err != nil {
		t.Fatal(err)
	}
	ln, err := listen(0)
	if err != nil {
		t.Fatal(err)
	}
	handler := api.New(api.Config{Port: ln.Addr().(*net.TCPAddr).Port, Page: web.Dist(), Events: hub}, api.BoardRoutes(b))
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	stopped := make(chan error, 1)
	go func() { stopped <- serve(ctx, ln, handler, hub) }()

	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "POST /api/issues/1/attachments HTTP/1.1\r\nHost: %s\r\nContent-Length: 1000\r\n"+
		"Content-Type: multipart/form-data; boundary=x\r\n\r\n"+
		"--x\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a.png\"\r\n\r\nstart", ln.Addr())
	unfinished := func() int {
		names, err := filepath.Glob(filepath.Join(dir, "media", "*.tmp"))
		if err != nil {
			t.Fatal(err)
		}
		return len(names)
	}
	for deadline := time.Now().Add(5 * time.Second); unfinished() == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the upload didn't start")
		}
	}

	stop()
	if err := <-stopped; err != nil {
		t.Error(err)
	}
	closeBoard()
	if n := unfinished(); n != 0 {
		t.Errorf("%d unfinished files are left", n)
	}
}

// A newer version upgrades the database when it opens it. If an older one is
// running, it must stop before that.
func TestSecondCopyDoesNotOpenTheDatabase(t *testing.T) {
	dir := t.TempDir()
	lock, err := board.LockFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if _, _, err := openBoard(dir, 1000, events.NewHub()); err == nil || !strings.Contains(err.Error(), "already using") {
		t.Errorf("got %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "board.lock" {
		t.Errorf("the refused copy changed the folder: %v", entries)
	}
}
