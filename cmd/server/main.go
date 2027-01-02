// Command server runs the review board on this PC.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"ilgampan/internal/api"
	"ilgampan/internal/board"
	"ilgampan/internal/db"
	"ilgampan/internal/events"
	"ilgampan/internal/mcp"
	"ilgampan/web"
)

// shutdownTimeout is how long running requests may take to finish after Ctrl+C.
const shutdownTimeout = 5 * time.Second

func main() {
	log.SetFlags(log.LstdFlags)
	opts, err := parseFlags(os.Args[1:])
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		os.Exit(2) // Already printed, with the usage.
	}
	if opts.version {
		fmt.Println(version)
		return
	}
	err = run(opts)
	if next := pending.Load(); next != nil {
		if err != nil {
			log.Printf("Stopping for the update: %v", err)
		}
		err = startNewVersion(*next, opts.port)
	}
	if err != nil {
		log.Fatalf("Error: %v", err)
	}
}

type options struct {
	port        int
	data        string // Empty means the folder beside the executable.
	maxUploadMB int64
	noWindow    bool
	version     bool
	open        string // Optional ilgampan:// URI to open in the window.
}

func parseFlags(args []string) (options, error) {
	// Windows COM toast activation may launch the executable with -Embedding.
	filtered := make([]string, 0, len(args))
	for _, a := range args {
		if strings.EqualFold(a, "-Embedding") || strings.EqualFold(a, "/Embedding") {
			continue
		}
		filtered = append(filtered, a)
	}
	var o options
	flags := flag.NewFlagSet("server", flag.ContinueOnError)
	flags.IntVar(&o.port, "port", 48080, "port on 127.0.0.1")
	flags.StringVar(&o.data, "data", "", `full path of the data folder (default: %LOCALAPPDATA%\Ilgampan)`)
	flags.Int64Var(&o.maxUploadMB, "max-upload-mb", 100, "maximum size of one file, in MB")
	flags.BoolVar(&o.noWindow, "no-window", false, "run without opening a window")
	flags.BoolVar(&o.version, "version", false, "print the version and stop")
	flags.StringVar(&o.open, "open", "", "open a board link (e.g. ilgampan://issues/slug/1)")
	if err := flags.Parse(filtered); err != nil {
		return o, err
	}

	var problem string
	switch {
	case flags.NArg() > 0:
		problem = fmt.Sprintf("unexpected argument %q", flags.Arg(0))
	case o.port < 1 || o.port > 65535:
		problem = "--port must be from 1 to 65535"
	case o.maxUploadMB < 1 || o.maxUploadMB > 1<<20:
		problem = "--max-upload-mb must be from 1 to 1048576"
	case o.data != "" && !filepath.IsAbs(o.data):
		// A relative path would mean a different database for each folder the
		// program is started from.
		problem = "--data must be a full path, such as D:\\board-data"
	}
	if problem != "" {
		fmt.Fprintln(flags.Output(), problem)
		flags.Usage()
		return o, errors.New(problem)
	}
	return o, nil
}

func run(opts options) error {
	dataDir, err := resolveDataDir(opts.data)
	if err != nil {
		return err
	}
	if !opts.noWindow {
		return runDesktop(opts, dataDir)
	}
	// Listen before touching the data, so that a second copy started by mistake
	// stops here. On another port, the folder's lock stops it.
	ln, err := listen(opts.port)
	if err != nil {
		return err
	}
	defer ln.Close()

	hub := events.NewHub()
	b, closeBoard, err := openBoard(dataDir, opts.maxUploadMB<<20, hub)
	if err != nil {
		return err
	}
	defer closeBoard()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	handler := newHandler(ln, b, hub, dataDir, opts.data != "", nil, stop)

	log.Printf("Version:      %s", version)
	log.Printf("Board:        http://%s", ln.Addr())
	log.Printf("Data folder:  %s", dataDir)
	log.Printf("Upload limit: %d MB per file", opts.maxUploadMB)
	log.Printf("Press Ctrl+C to stop.")

	context.AfterFunc(ctx, stop) // A second Ctrl+C then ends the program at once.
	return serve(ctx, ln, handler, hub)
}

// newHandler combines all routes. An update calls restart to end the program.
func newHandler(ln net.Listener, b *board.Board, hub *events.Hub, dataDir string, overriddenByFlag bool, pickFolder folderPickerFunc, restart func()) http.Handler {
	go removeOldVersion()
	return api.New(
		api.Config{
			Port:   ln.Addr().(*net.TCPAddr).Port,
			Page:   web.Dist(),
			Events: hub,
		},
		api.BoardRoutes(b),
		api.PlayerRoutes(dataDir),
		mcp.Routes(b),
		settingsRoutes(b, dataDir, overriddenByFlag, pickFolder),
		newUpdater(restart).routes,
	)
}

// openBoard locks dataDir and opens the database and the board in it. Call the
// returned function when no request is using them any more.
func openBoard(dataDir string, maxFileBytes int64, hub *events.Hub) (*board.Board, func(), error) {
	ctx := context.Background()
	// First, because opening the database may upgrade it, and an older copy of
	// the program may be using it.
	lock, err := board.LockFolder(dataDir)
	if err != nil {
		return nil, nil, err
	}
	d, err := db.Open(ctx, filepath.Join(dataDir, "board.db"), time.Now)
	if err != nil {
		lock.Close()
		return nil, nil, err
	}
	b, err := board.Open(ctx, board.Config{
		DB: d, Events: hub, DataDir: dataDir, MaxFileBytes: maxFileBytes, Now: time.Now, Lock: lock,
		Answered: func(a board.Answered) { go wakeAgent(a, sendToOrca, wakeFailed) },
	})
	if err != nil {
		d.Close()
		lock.Close()
		return nil, nil, err
	}
	return b, func() {
		// The board uses the database, so it closes first. The lock is last, when
		// nothing in the folder is in use any more.
		if err := errors.Join(b.Close(), d.Close(), lock.Close()); err != nil {
			log.Printf("Closing the board: %v", err)
		}
	}, nil
}

// resolveDataDir returns the folder for the database, media and web players.
func resolveDataDir(data string) (string, error) {
	if data != "" {
		return filepath.Clean(data), nil
	}
	if cfg, err := loadConfig(); err == nil && cfg.DataDir != "" && filepath.IsAbs(cfg.DataDir) {
		return filepath.Clean(cfg.DataDir), nil
	}
	return defaultDataDir()
}

// Windows error codes that the syscall package doesn't name.
const (
	wsaAccessDenied = syscall.Errno(10013) // Reserved by Windows, or held exclusively.
	wsaAddrInUse    = syscall.Errno(10048)
)

// listen opens the port on 127.0.0.1. The address is deliberately not an option:
// the board has no login, so it must never be reachable from other devices.
func listen(port int) (net.Listener, error) {
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	inUse := fmt.Errorf("port %d is already in use or reserved. The board may already be running; otherwise choose another port with --port", port)

	// Windows lets this address be opened even when another program listens on
	// the same port for all addresses. The board would then silently take over
	// that program's local traffic, so check whether anything answers first.
	if conn, err := net.DialTimeout("tcp4", addr, 200*time.Millisecond); err == nil {
		conn.Close()
		return nil, inUse
	}
	ln, err := net.Listen("tcp4", addr)
	if errors.Is(err, wsaAddrInUse) || errors.Is(err, wsaAccessDenied) {
		return nil, inUse
	}
	if err != nil {
		return nil, fmt.Errorf("listening on port %d: %w", port, err)
	}
	return ln, nil
}

// serve runs until ctx ends, then lets running requests finish, so that the
// board can be closed afterwards.
func serve(ctx context.Context, ln net.Listener, handler http.Handler, hub *events.Hub) error {
	var running sync.WaitGroup
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			running.Add(1)
			defer running.Done()
			handler.ServeHTTP(w, r)
		}),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		// No WriteTimeout: it would cut off event streams and long media.

		// Send "OPTIONS *" through the guard like everything else.
		DisableGeneralOptionsHandler: true,
	}
	// Shutdown waits for running requests, and event streams never end by themselves.
	srv.RegisterOnShutdown(hub.Close)

	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(ln) }()
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}

	log.Printf("Stopping...")
	timeout, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(timeout); err != nil {
		// This makes the remaining requests fail, but doesn't wait for them. An
		// unfinished upload still has to remove its temporary file.
		srv.Close()
		waitFor(&running, time.Second)
		log.Printf("Stopped before every request had finished.")
		return nil
	}
	log.Printf("Stopped.")
	return nil
}

// waitFor waits for the group, but no longer than limit.
func waitFor(group *sync.WaitGroup, limit time.Duration) {
	done := make(chan struct{})
	go func() {
		group.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(limit):
	}
}
