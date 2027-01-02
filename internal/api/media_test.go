package api

import (
	"mime"
	"net/http"
	"strings"
	"testing"

	"ilgampan/internal/board"
)

func TestRanges(t *testing.T) {
	e := newEnv(t, testLimit)
	e.issue()
	url := e.uploaded(file("소리.wav", "0123456789")).URL

	r := e.get(url)
	etag := r.header.Get("ETag")
	for name, want := range map[string]string{
		"Content-Type": "audio/wav", "Accept-Ranges": "bytes", "Content-Length": "10",
		"Cache-Control": "private, no-cache", "X-Content-Type-Options": "nosniff", "Last-Modified": "",
	} {
		if got := r.header.Get(name); got != want {
			t.Errorf("%s is %q, want %q", name, got, want)
		}
	}
	if r.status != 200 || string(r.body) != "0123456789" || !strings.HasPrefix(etag, `"`) {
		t.Errorf("got %d %q, ETag %s", r.status, r.body, etag)
	}

	for _, tc := range []struct {
		headers      []string
		status       int
		body         string
		contentRange string
	}{
		{[]string{"Range", "bytes=0-0"}, 206, "0", "bytes 0-0/10"},
		{[]string{"Range", "bytes=0-"}, 206, "0123456789", "bytes 0-9/10"},
		{[]string{"Range", "bytes=4-6"}, 206, "456", "bytes 4-6/10"},
		{[]string{"Range", "bytes=8-999"}, 206, "89", "bytes 8-9/10"},
		{[]string{"Range", "bytes=-3"}, 206, "789", "bytes 7-9/10"},
		{[]string{"Range", "bytes=-999"}, 206, "0123456789", "bytes 0-9/10"},
		{[]string{"Range", "bytes=10-"}, 416, "", "bytes */10"},
		{[]string{"Range", "bytes=6-4"}, 416, "", ""},
		{[]string{"Range", "seconds=1-2"}, 416, "", ""},
		{[]string{"Range", "bytes=4-6", "If-Range", etag}, 206, "456", "bytes 4-6/10"},
		{[]string{"Range", "bytes=4-6", "If-Range", `"other"`}, 200, "0123456789", ""},
		{[]string{"Range", "bytes=4-6", "If-Range", "W/" + etag}, 200, "0123456789", ""},
		{[]string{"Range", "bytes=4-6", "If-Range", "Tue, 29 Dec 2026 21:30:00 GMT"}, 200, "0123456789", ""},
		{[]string{"If-None-Match", etag}, 304, "", ""},
		{[]string{"If-None-Match", `"other"`}, 200, "0123456789", ""},
	} {
		r := e.get(url, tc.headers...)
		if r.status != tc.status || tc.status != 416 && string(r.body) != tc.body || r.header.Get("Content-Range") != tc.contentRange {
			t.Errorf("%q: got %d %q, Content-Range %q", tc.headers, r.status, r.body, r.header.Get("Content-Range"))
		}
		h := e.send("HEAD", url, nil, tc.headers...)
		if h.status != tc.status || len(h.body) != 0 || h.header.Get("Content-Range") != tc.contentRange {
			t.Errorf("HEAD %q: got %d %q, Content-Range %q", tc.headers, h.status, h.body, h.header.Get("Content-Range"))
		}
	}
	r = e.get(url, "Range", "bytes=0-1,8-9")
	if ct := r.header.Get("Content-Type"); r.status != 206 || !strings.HasPrefix(ct, "multipart/byteranges") {
		t.Errorf("two ranges: got %d, %q", r.status, ct)
	}
	empty := e.uploaded(file("empty.wav", "")).URL
	if r := e.get(empty); r.status != 200 || len(r.body) != 0 {
		t.Errorf("empty file: got %d %q", r.status, r.body)
	}
}

// Another data folder starts at id 1 again, at the same address in the browser.
func TestValidatorNoticesAnotherFileWithTheSameID(t *testing.T) {
	first, second := newEnv(t, testLimit), newEnv(t, testLimit)
	first.issue()
	second.issue()
	a, b := first.uploaded(file("a.png", "old")), second.uploaded(file("a.png", "new"))
	if a.URL != b.URL {
		t.Fatalf("%s and %s", a.URL, b.URL)
	}
	etag := first.get(a.URL).header.Get("ETag")
	if r := second.get(b.URL, "If-None-Match", etag); r.status != 200 || string(r.body) != "new" {
		t.Errorf("got %d %q", r.status, r.body)
	}
	if r := second.get(b.URL, "If-Range", etag, "Range", "bytes=1-"); r.status != 200 || string(r.body) != "new" {
		t.Errorf("a range of the new file would be joined to the old one: %d %q", r.status, r.body)
	}
}

func TestOnlyKnownMediaIsInline(t *testing.T) {
	e := newEnv(t, testLimit)
	e.issue()
	const script = `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`
	for name, want := range map[string]string{
		"a.png": "image/png", "a.JPG": "image/jpeg", "a.mp4": "video/mp4", "a.mov": "video/quicktime", "a.ogg": "audio/ogg",
		"a.html.png": "image/png",
		"a.svg":      "", "A.SVG": "", "a.png.svg": "", "a.xhtml": "", "a.xml": "", "a.js": "", "a.pdf": "",
		"a.svg.": "", "svg": "", ".svg": "", "a.mid": "", "a.한글": "",
	} {
		a := e.uploaded(file(name, script))
		r := e.get(a.URL)
		kind, _, err := mime.ParseMediaType(r.header.Get("Content-Disposition"))
		wantKind := "inline"
		if want == "" {
			wantKind, want = "attachment", "application/octet-stream"
		}
		if err != nil || kind != wantKind || r.header.Get("Content-Type") != want || a.MimeType != want {
			t.Errorf("%s: %q, %q, %v", name, kind, r.header.Get("Content-Type"), err)
		}
		if r.header.Get("X-Content-Type-Options") != "nosniff" || string(r.body) != script {
			t.Errorf("%s: %v %q", name, r.header, r.body)
		}
	}
}

// TestHTMLOpensInASandbox checks that an HTML file opens as a page, but can't
// use the board as the user.
func TestHTMLOpensInASandbox(t *testing.T) {
	e := newEnv(t, testLimit)
	e.issue()
	for _, name := range []string{"a.html", "A.HTML", "report.htm"} {
		r := e.get(e.uploaded(file(name, "<script>alert(1)</script>")).URL)
		kind, _, err := mime.ParseMediaType(r.header.Get("Content-Disposition"))
		if err != nil || kind != "inline" || r.header.Get("Content-Type") != "text/html" {
			t.Errorf("%s: %q, %q, %v", name, kind, r.header.Get("Content-Type"), err)
		}
		policies := r.header.Values("Content-Security-Policy")
		if len(policies) != 1 || !strings.HasPrefix(policies[0], "sandbox ") || strings.Contains(policies[0], "allow-same-origin") || strings.Contains(policies[0], "allow-top-navigation") {
			t.Errorf("%s: policy %q", name, policies)
		}
	}
	// This is what the browser sends for a page in such a sandbox.
	for _, mode := range []string{"cors", "no-cors"} {
		if r := e.get("/api/issues", "Origin", "null", "Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", mode); r.status != 403 {
			t.Errorf("reading with %s: %d", mode, r.status)
		}
	}
}

func TestHostileFilenames(t *testing.T) {
	e := newEnv(t, testLimit)
	e.issue()
	for name, want := range map[string]string{
		"한글 이름 (최종).png":                  "",
		`a"; filename="evil.html`:         "",
		`a\"b.png`:                        `"b.png`,
		"a\r\nSet-Cookie: x=1\r\n.png":    "aSet-Cookie: x=1.png",
		"a\r\n\r\n<script>.html":          "a<script>.html",
		"a;b=c,d'e%22%0d%0a*100%+.png":    "",
		"UTF-8''evil.html":                "",
		"😀\u2028\u202egnp.exe":            "",
		"../../../windows/system32/a.dll": "a.dll",
		"\x00\x7f":                        "file",
		"..":                              "",
		strings.Repeat("긴", 251) + ".png": "",
	} {
		if want == "" {
			want = name
		}
		// Straight to the board, because a form can't carry all of these.
		a, err := e.board.Upload(t.Context(), 1, board.Upload{Filename: name}, strings.NewReader("x"))
		if err != nil {
			t.Fatal(err)
		}
		r := e.get(attachmentJSON(a).URL)
		value := r.header.Get("Content-Disposition")
		_, params, err := mime.ParseMediaType(value)
		if r.status != 200 || err != nil || len(params) != 1 || params["filename"] != want {
			t.Errorf("%q: got %d %q, %v, %v", name, r.status, value, params, err)
		}
		if strings.ContainsFunc(value, func(c rune) bool { return c < ' ' || c > '~' || c == '"' }) || r.header.Get("Set-Cookie") != "" {
			t.Errorf("%q: unsafe header %q", name, value)
		}
	}
}

func TestAbortedDownloadReleasesTheFile(t *testing.T) {
	const size = 64 << 20 // Far more than the connection can buffer.
	e := newEnv(t, size)
	e.issue()
	url := e.uploaded(file("긴 영상.mp4", strings.Repeat("x", size))).URL
	resp, err := http.Get(e.srv.URL + url)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := resp.Body.Read(make([]byte, 10)); err != nil {
		t.Fatal(err)
	}
	if e.running.Load() != 1 {
		t.Error("the download finished too early to test anything")
	}
	resp.Body.Close() // Closes the connection, because there is much more to read.
	eventually(t, "the end of the download", func() bool { return e.running.Load() == 0 })
	if r := e.send("DELETE", "/api/projects/1", nil); r.status != 204 {
		t.Errorf("got %d %s", r.status, r.body)
	}
	e.wantNoFiles()
}
