package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"ilgampan/internal/events"
)

const testPort = 8080

var builtPage = fstest.MapFS{
	".gitkeep":               {},
	"index.html":             {Data: []byte("<!doctype html><title>Board</title>")},
	"favicon.svg":            {Data: []byte("<svg/>")},
	"assets/index-a1b2c3.js": {Data: []byte("console.log(1)")},
	"assets/index-d4e5f6.css": {
		Data: []byte("body{}"),
	},
}

// newTestHandler adds a few routes in the way later tasks do.
func newTestHandler(page fstest.MapFS) http.Handler {
	return New(Config{Port: testPort, Page: page, Events: events.NewHub()}, func(mux *http.ServeMux) {
		mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		})
		mux.HandleFunc("POST /api/things", func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusCreated, map[string]int{"id": 1})
		})
		mux.HandleFunc("/mcp", func(w http.ResponseWriter, _ *http.Request) {
			w.Write([]byte("mcp"))
		})
	})
}

// request sends one request. The headers are name, value pairs.
func request(h http.Handler, method, target, host string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, nil)
	r.Host = host
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func wantError(t *testing.T, w *httptest.ResponseRecorder, status int) {
	t.Helper()
	var body map[string]string
	d := json.NewDecoder(bytes.NewReader(w.Body.Bytes()))
	if err := d.Decode(&body); err != nil || len(body) != 1 || body["error"] == "" {
		t.Errorf("body %q isn't the contract's error shape", w.Body)
	}
	if w.Code != status {
		t.Errorf("status %d, want %d", w.Code, status)
	}
	if got := w.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type %q", got)
	}
}

func TestHostCheck(t *testing.T) {
	h := newTestHandler(builtPage)
	for _, host := range []string{"localhost:8080", "127.0.0.1:8080"} {
		if w := request(h, "GET", "/api/health", host); w.Code != 200 {
			t.Errorf("Host %q: status %d, want 200", host, w.Code)
		}
	}
	for _, host := range []string{
		"", ":8080", "localhost", "127.0.0.1", "localhost:", "localhost:80", "localhost:8081", "localhost:08080",
		"localhost.:8080", "127.0.0.1.:8080", "LOCALHOST:8080", "LocalHost:8080",
		"[::1]:8080", "::1:8080", "[::ffff:127.0.0.1]:8080", "0.0.0.0:8080", "127.0.0.2:8080", "127.1:8080", "2130706433:8080",
		"evil.example", "evil.example:8080", "localhost.evil.example:8080", "127.0.0.1.evil.example:8080",
		"localhost:8080.evil.example", "localhost:8080@evil.example", "user@localhost:8080", " localhost:8080", "localhost:8080 ",
	} {
		t.Run(host, func(t *testing.T) {
			for _, path := range []string{"/", "/api/health", "/api/events", "/mcp"} {
				wantError(t, request(h, "GET", path, host), http.StatusForbidden)
			}
			wantError(t, request(h, "POST", "/mcp", host), http.StatusForbidden)
		})
	}
}

func TestDefaultHTTPPortMayBeLeftOut(t *testing.T) {
	h := New(Config{Port: 80, Page: builtPage, Events: events.NewHub()})
	for host, want := range map[string]int{"localhost": 200, "127.0.0.1:80": 200, "evil.example": 403} {
		if w := request(h, "GET", "/", host); w.Code != want {
			t.Errorf("Host %q: status %d, want %d", host, w.Code, want)
		}
	}
}

func TestBrowserWrites(t *testing.T) {
	h := newTestHandler(builtPage)
	for _, tc := range []struct {
		name    string
		allowed bool
		headers []string
	}{
		{"no browser headers", true, nil},
		{"same origin", true, []string{"Origin", "http://localhost:8080", "Sec-Fetch-Site", "same-origin"}},
		{"same origin, old browser", true, []string{"Origin", "http://localhost:8080"}},
		{"Node client", true, []string{"Sec-Fetch-Mode", "cors"}},
		{"other website", false, []string{"Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site"}},
		{"other website, form", false, []string{"Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "navigate"}},
		{"other website, old browser", false, []string{"Origin", "https://evil.example"}},
		{"other localhost port", false, []string{"Origin", "http://localhost:3000", "Sec-Fetch-Site", "same-site"}},
		{"other localhost port, form", false, []string{"Origin", "http://localhost:3000", "Sec-Fetch-Site", "same-site", "Sec-Fetch-Mode", "navigate"}},
		{"other localhost port, old browser", false, []string{"Origin", "http://localhost:3000"}},
		{"the board's other name", false, []string{"Origin", "http://127.0.0.1:8080", "Sec-Fetch-Site", "cross-site"}},
		{"sandboxed page", false, []string{"Origin", "null"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for path, okStatus := range map[string]int{"/api/things": 201, "/mcp": 200} {
				w := request(h, "POST", path, "localhost:8080", tc.headers...)
				if !tc.allowed {
					wantError(t, w, http.StatusForbidden)
				} else if w.Code != okStatus {
					t.Errorf("%s: status %d, want %d", path, w.Code, okStatus)
				}
			}
		})
	}
	for _, method := range []string{"PUT", "PATCH", "DELETE", "OPTIONS"} {
		w := request(h, method, "/mcp", "localhost:8080", "Origin", "http://localhost:3000", "Sec-Fetch-Site", "same-site", "Sec-Fetch-Mode", "cors")
		wantError(t, w, http.StatusForbidden)
	}
}

func TestBrowserReads(t *testing.T) {
	h := newTestHandler(builtPage)
	for _, tc := range []struct {
		site, mode string
		want       int
	}{
		{"", "", 200},
		{"none", "navigate", 200},
		{"same-origin", "cors", 200},
		{"cross-site", "navigate", 200}, // Following a link to the board.
		{"same-site", "navigate", 200},
		{"cross-site", "no-cors", 403}, // Embedding an image or script.
		{"same-site", "no-cors", 403},
		{"same-site", "cors", 403},
	} {
		w := request(h, "GET", "/api/health", "localhost:8080", "Sec-Fetch-Site", tc.site, "Sec-Fetch-Mode", tc.mode)
		if w.Code != tc.want {
			t.Errorf("%s %s: status %d, want %d", tc.site, tc.mode, w.Code, tc.want)
		}
		if w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Error("another origin was allowed to read the answer")
		}
	}
}

func TestSecurityHeadersOnEveryResponse(t *testing.T) {
	built, empty := newTestHandler(builtPage), newTestHandler(fstest.MapFS{})
	for name, w := range map[string]*httptest.ResponseRecorder{
		"page":          request(built, "GET", "/", "localhost:8080"),
		"asset":         request(built, "GET", "/assets/index-a1b2c3.js", "localhost:8080"),
		"missing asset": request(built, "GET", "/assets/gone.js", "localhost:8080"),
		"not built":     request(empty, "GET", "/", "localhost:8080"),
		"json":          request(built, "GET", "/api/health", "localhost:8080"),
		"unknown api":   request(built, "GET", "/api/nope", "localhost:8080"),
		"wrong method":  request(built, "POST", "/", "localhost:8080"),
		"redirect":      request(built, "GET", "/api/../x", "localhost:8080"),
		"registered":    request(built, "POST", "/mcp", "localhost:8080"),
		"events":        request(built, "HEAD", "/api/events", "localhost:8080"),
		"bad host":      request(built, "GET", "/", "evil.example"),
		"cross-origin":  request(built, "POST", "/mcp", "localhost:8080", "Origin", "https://evil.example"),
	} {
		if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s (%d): X-Content-Type-Options %q", name, w.Code, got)
		}
		if got := w.Header().Get("Content-Security-Policy"); got != contentSecurityPolicy {
			t.Errorf("%s (%d): Content-Security-Policy %q", name, w.Code, got)
		}
	}
}

func TestContentSecurityPolicy(t *testing.T) {
	directives := map[string]string{}
	for d := range strings.SplitSeq(contentSecurityPolicy, "; ") {
		name, value, _ := strings.Cut(d, " ")
		directives[name] = value
	}
	for name, want := range map[string]string{
		"default-src":     "'none'",
		"script-src":      "'self' 'wasm-unsafe-eval'",
		"style-src":       "'self'",
		"style-src-attr":  "'unsafe-inline'",
		"img-src":         "'self' blob: data:",
		"media-src":       "'self' blob:",
		"worker-src":      "'self'",
		"connect-src":     "'self'",
		"frame-ancestors": "'none'",
	} {
		if directives[name] != want {
			t.Errorf("%s is %q, want %q", name, directives[name], want)
		}
	}
}
