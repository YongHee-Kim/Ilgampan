// Package api is the board's HTTP side: the REST API, media, live events and
// the web page, all behind the same request guard.
package api

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"path"
	"strings"
	"time"

	"ilgampan/internal/events"
)

// Config is what the HTTP frame itself needs. Handlers added through New bring
// their own dependencies.
type Config struct {
	Port      int           // The port really listened on. Used to check the Host header.
	Page      fs.FS         // The built frontend, with index.html at its root.
	Events    *events.Hub   // Source of GET /api/events. Close it to end open streams.
	Heartbeat time.Duration // Time between SSE heartbeats. Zero means 25 seconds.
}

// New builds the complete handler. Each routes function registers more routes
// with ordinary ServeMux patterns, such as "GET /api/issues/{id}". The guard
// covers them all, and the most specific pattern wins, so order doesn't matter.
// Registering the same pattern twice panics at startup.
func New(cfg Config, routes ...func(*http.ServeMux)) http.Handler {
	if cfg.Heartbeat == 0 {
		cfg.Heartbeat = defaultHeartbeat
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /api/events", streamEvents(cfg.Events, cfg.Heartbeat))
	mux.Handle("/", fallback(cfg.Page))
	for _, register := range routes {
		register(mux)
	}
	return guard(cfg.Port, mux)
}

// writeJSON sends v as JSON. Lists must be empty rather than nil, because the
// contract doesn't allow null for them.
func writeJSON(w http.ResponseWriter, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		log.Printf("encoding a response: %v", err)
		status, body = http.StatusInternalServerError, []byte(`{"error":"Internal error"}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	w.Write(append(body, '\n'))
}

// writeError sends the contract's error shape. The user sees the message.
func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

// fallback handles every path that has no route of its own: a clear 404 for
// unknown server paths, and the web page for everything else.
func fallback(page fs.FS) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		first, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
		switch first {
		case "api", "mcp", "players":
			writeError(w, http.StatusNotFound, "Nothing here: "+r.Method+" "+r.URL.Path)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeError(w, http.StatusMethodNotAllowed, "This address only supports GET.")
			return
		}
		servePage(w, r, page)
	}
}

const notBuiltMessage = `The server is running, but its web page hasn't been built yet.

In the web folder, run:
    npm ci
    npm run build

Then build and start the server again.
`

func servePage(w http.ResponseWriter, r *http.Request, page fs.FS) {
	name := strings.TrimPrefix(r.URL.Path, "/")
	if name == "" {
		name = "index.html"
	}
	err := serveFile(w, r, page, name)
	// A path without an extension is an address inside the app, so the page
	// handles it. A missing file must be a 404, not HTML pretending to be a script.
	if errors.Is(err, fs.ErrNotExist) && path.Ext(name) == "" && !strings.HasPrefix(name, "assets/") {
		name = "index.html"
		err = serveFile(w, r, page, name)
	}
	switch {
	case err == nil:
	case errors.Is(err, fs.ErrNotExist) && name == "index.html":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusServiceUnavailable)
		io.WriteString(w, notBuiltMessage)
	case errors.Is(err, fs.ErrNotExist):
		writeError(w, http.StatusNotFound, "File not found: "+r.URL.Path)
	default:
		log.Printf("serving %s: %v", name, err)
		writeError(w, http.StatusInternalServerError, "Internal error")
	}
}

// serveFile sends one file from the built page. Nothing has been written if it
// returns an error. Paths that try to leave the folder count as not existing.
func serveFile(w http.ResponseWriter, r *http.Request, page fs.FS, name string) error {
	if !fs.ValidPath(name) {
		return fs.ErrNotExist
	}
	f, err := page.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fs.ErrNotExist
	}
	content, ok := f.(io.ReadSeeker)
	if !ok {
		return errors.New("the page's file system can't seek")
	}

	w.Header().Set("Content-Type", webContentType(name))
	if strings.HasPrefix(name, "assets/") {
		// Vite puts a hash of the content in these names.
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeContent(w, r, name, info.ModTime(), content)
	return nil
}

// webTypes covers the files of a built web app. Go's mime package isn't used
// because it reads the Windows registry, which can call .js "text/plain".
// It isn't for user media: it contains types that must never be shown inline there.
var webTypes = map[string]string{
	".html":        "text/html; charset=utf-8",
	".js":          "text/javascript; charset=utf-8",
	".mjs":         "text/javascript; charset=utf-8",
	".css":         "text/css; charset=utf-8",
	".json":        "application/json",
	".map":         "application/json",
	".webmanifest": "application/manifest+json",
	".wasm":        "application/wasm",
	".txt":         "text/plain; charset=utf-8",
	".svg":         "image/svg+xml",
	".png":         "image/png",
	".jpg":         "image/jpeg",
	".jpeg":        "image/jpeg",
	".gif":         "image/gif",
	".webp":        "image/webp",
	".avif":        "image/avif",
	".ico":         "image/x-icon",
	".woff":        "font/woff",
	".woff2":       "font/woff2",
}

func webContentType(name string) string {
	if t, ok := webTypes[strings.ToLower(path.Ext(name))]; ok {
		return t
	}
	return "application/octet-stream"
}
