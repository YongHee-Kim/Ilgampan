package api

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"ilgampan/internal/board"
)

// serveMedia sends a file, or the part of it that a player asks for. It has no
// time limit, because a paused player may stop reading for as long as it likes.
func (s *service) serveMedia(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	a, f, err := s.board.OpenMedia(r.Context(), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		fail(w, r, fmt.Errorf("attachment %d: %w", id, err))
		return
	}

	h := w.Header()
	h.Set("Content-Type", a.MimeType)
	if isWebPage(a) {
		h.Set("Content-Type", "text/html")
		h.Set("Content-Security-Policy", webPagePolicy)
	}
	h.Set("Content-Disposition", disposition(a))
	// A stored file never changes, but its address can mean another file one
	// day: a new or different data folder counts from 1 again. So the browser
	// may keep the file for good, but must ask each time whether it is still the
	// same one. On this PC that takes no time, and nothing is sent again.
	h.Set("Cache-Control", "private, no-cache")
	h.Set("ETag", fmt.Sprintf(`"%d-%d-%x"`, id, info.Size(), info.ModTime().UnixNano()))
	// Without a modification time, the ETag is the only validator. Whole seconds
	// are too coarse to tell two files apart.
	http.ServeContent(w, r, "", time.Time{}, f)
}

// webPagePolicy is for HTML files on an issue, which may contain any script. The
// sandbox gives each one an origin of its own, so that it can't read the board
// or write to it as the user: the guard refuses its requests, and the browser
// keeps the board's storage from it. Never add allow-same-origin.
//
// Otherwise it may do what a file opened from a folder can. Links and windows
// that it opens are ordinary pages.
const webPagePolicy = "sandbox allow-scripts allow-forms allow-modals allow-downloads " +
	"allow-popups allow-popups-to-escape-sandbox; frame-ancestors 'none'"

// isWebPage reports whether the browser may open the file as a page.
func isWebPage(a board.Attachment) bool { return a.Ext == ".html" || a.Ext == ".htm" }

// disposition shows known media, and HTML in its sandbox. Everything else is a
// download, because a file such as SVG can contain scripts too.
func disposition(a board.Attachment) string {
	kind := "attachment"
	switch a.MediaType {
	case board.MediaImage, board.MediaVideo, board.MediaAudio:
		kind = "inline"
	}
	if isWebPage(a) {
		kind = "inline"
	}
	// This form allows any name. QueryEscape leaves only letters, digits and
	// "-_.~", so nothing in a name can end the value or start a new header.
	return kind + "; filename*=UTF-8''" + strings.ReplaceAll(url.QueryEscape(a.Filename), "+", "%20")
}
