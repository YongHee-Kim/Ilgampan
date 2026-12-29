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

// disposition shows only known media in the page. Everything else is a
// download, because a file such as HTML or SVG can contain scripts.
func disposition(a board.Attachment) string {
	kind := "attachment"
	switch a.MediaType {
	case board.MediaImage, board.MediaVideo, board.MediaAudio:
		kind = "inline"
	}
	// This form allows any name. QueryEscape leaves only letters, digits and
	// "-_.~", so nothing in a name can end the value or start a new header.
	return kind + "; filename*=UTF-8''" + strings.ReplaceAll(url.QueryEscape(a.Filename), "+", "%20")
}
