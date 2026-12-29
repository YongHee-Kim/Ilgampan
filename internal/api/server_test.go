package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestHealth(t *testing.T) {
	w := request(newTestHandler(builtPage), "GET", "/api/health", "localhost:8080")
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"status":"ok"}` {
		t.Errorf("got %d %q", w.Code, w.Body)
	}
}

func TestUnknownServerPathsNeverShowThePage(t *testing.T) {
	h := newTestHandler(builtPage)
	for _, path := range []string{
		"/api", "/api/", "/api/nope", "/api/nope/deeper", "/api/index.html", "/%61pi/nope", "/api%2Fnope",
		"/mcp/", "/mcp/nope", "/players", "/players/", "/players/akbo/player.js",
	} {
		t.Run(path, func(t *testing.T) {
			wantError(t, request(h, "GET", path, "localhost:8080"), http.StatusNotFound)
		})
	}
	// A path that exists, with a method that doesn't.
	wantError(t, request(h, "DELETE", "/api/things", "localhost:8080"), http.StatusNotFound)
}

func TestPage(t *testing.T) {
	h := newTestHandler(builtPage)
	const html, forever = "text/html; charset=utf-8", "public, max-age=31536000, immutable"
	for _, tc := range []struct{ path, contentType, cache, body string }{
		{"/", html, "no-cache", "<title>Board"},
		{"/index.html", html, "no-cache", "<title>Board"},
		{"/issues/42", html, "no-cache", "<title>Board"}, // An address inside the app.
		{"/apis", html, "no-cache", "<title>Board"},
		{"/favicon.svg", "image/svg+xml", "no-cache", "<svg/>"},
		{"/assets/index-a1b2c3.js", "text/javascript; charset=utf-8", forever, "console.log(1)"},
		{"/assets/index-d4e5f6.css", "text/css; charset=utf-8", forever, "body{}"},
	} {
		w := request(h, "GET", tc.path, "localhost:8080")
		if w.Code != 200 || !strings.Contains(w.Body.String(), tc.body) {
			t.Errorf("%s: got %d %q", tc.path, w.Code, w.Body)
		}
		if got := w.Header().Get("Content-Type"); got != tc.contentType {
			t.Errorf("%s: Content-Type %q, want %q", tc.path, got, tc.contentType)
		}
		if got := w.Header().Get("Cache-Control"); got != tc.cache {
			t.Errorf("%s: Cache-Control %q, want %q", tc.path, got, tc.cache)
		}
	}
	for _, path := range []string{"/assets/gone.js", "/assets/gone", "/assets/", "/gone.png"} {
		w := request(h, "GET", path, "localhost:8080")
		wantError(t, w, http.StatusNotFound)
		if got := w.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s: a 404 has Cache-Control %q", path, got)
		}
	}
	wantError(t, request(h, "POST", "/", "localhost:8080"), http.StatusMethodNotAllowed)
}

func TestPageNotBuilt(t *testing.T) {
	h := newTestHandler(fstest.MapFS{".gitkeep": {}})
	for _, path := range []string{"/", "/issues/42"} {
		w := request(h, "GET", path, "localhost:8080")
		if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "npm run build") {
			t.Errorf("%s: got %d %q", path, w.Code, w.Body)
		}
		if got := w.Header().Get("Content-Type"); got != "text/plain; charset=utf-8" {
			t.Errorf("%s: Content-Type %q", path, got)
		}
	}
}

func TestPathTraversal(t *testing.T) {
	// The page is a subfolder here, so there is something to escape to.
	whole := fstest.MapFS{"secret.txt": {Data: []byte("TOP SECRET")}, "dist/index.html": {Data: []byte("page")}}
	page, err := whole.Sub("dist")
	if err != nil {
		t.Fatal(err)
	}
	handler := fallback(page)
	for _, path := range []string{
		"/../secret.txt", "/%2e%2e/secret.txt", "/..%2fsecret.txt", "/..%5csecret.txt", "/assets/../../secret.txt",
		"/assets/..%2f..%2fsecret.txt", "//secret.txt", "/./../secret.txt", "/C:/Windows/win.ini", "/%00secret.txt",
		"/index.html%00.js",
	} {
		// Without the mux, which would otherwise clean most of these paths first.
		r := httptest.NewRequest("GET", path, nil)
		w := httptest.NewRecorder()
		handler(w, r)
		if strings.Contains(w.Body.String(), "TOP SECRET") || w.Code == 200 && w.Body.String() != "page" {
			t.Errorf("%s: got %d %q", path, w.Code, w.Body)
		}
	}
}

func TestUnencodableValueIsAnError(t *testing.T) {
	w := httptest.NewRecorder()
	writeJSON(w, http.StatusOK, make(chan int))
	wantError(t, w, http.StatusInternalServerError)
}

func TestWebContentType(t *testing.T) {
	for name, want := range map[string]string{
		"a.js": "text/javascript; charset=utf-8", "A.JS": "text/javascript; charset=utf-8",
		"a.wasm": "application/wasm", "a.unknown": "application/octet-stream", "none": "application/octet-stream",
	} {
		if got := webContentType(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}
