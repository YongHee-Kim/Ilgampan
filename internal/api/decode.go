package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// maxJSONBytes is above the largest request that the board's own limits allow:
// a verdict with a full comment and 100 full checklist notes, all in Korean.
const maxJSONBytes = 8 << 20

// drainTimeout is how long a refused request may take to send its next part.
// Only tests change it.
var drainTimeout = 30 * time.Second

// requestError is a request that can't be passed on to the board.
type requestError struct {
	status  int
	message string
}

func (e *requestError) Error() string { return e.message }

func badRequest(format string, args ...any) error {
	return &requestError{http.StatusBadRequest, fmt.Sprintf(format, args...)}
}

// asRequestError also finds one that passed through the board as the cause of
// another error, which happens when an upload turns out to be wrong at its end.
func asRequestError(err error) (*requestError, bool) {
	return errors.AsType[*requestError](err)
}

// clientLeft reports whether err only means that the client has gone.
func clientLeft(r *http.Request, err error) bool {
	return r.Context().Err() != nil && errors.Is(err, context.Canceled)
}

// decode reads the request's JSON object into the struct that into points to.
func decode(r *http.Request, into any) error {
	if t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || t != "application/json" {
		return badRequest("Send the request as JSON, with the content type application/json.")
	}
	return decodeJSON(r.Body, into)
}

// decodeJSON reads a JSON object into the struct that into points to. It is
// strict, so that a mistake is reported rather than ignored.
func decodeJSON(from io.Reader, into any) error {
	body, err := io.ReadAll(io.LimitReader(from, maxJSONBytes+1))
	switch {
	case err != nil:
		return badRequest("The request stopped before all of it arrived. Try again.")
	case len(body) > maxJSONBytes:
		return &requestError{http.StatusRequestEntityTooLarge, fmt.Sprintf("The request is larger than the limit of %d MB.", maxJSONBytes>>20)}
	case !utf8.Valid(body): // Go would silently replace the bad characters.
		return badRequest("The request isn't valid UTF-8 text.")
	case !json.Valid(body): // Also finds anything after the first value.
		return badRequest("The request isn't valid JSON.")
	case hasNull(body): // Go would treat null like a missing field.
		return badRequest("The request contains null. Leave a field out instead.")
	}

	d := json.NewDecoder(bytes.NewReader(body))
	d.DisallowUnknownFields()
	err = d.Decode(into)
	if wrong, ok := errors.AsType[*json.UnmarshalTypeError](err); ok {
		if wrong.Field == "" {
			return badRequest("The request must be a JSON object.")
		}
		return badRequest("The field %q has the wrong type.", wrong.Field)
	}
	if err != nil { // Only an unknown field is left, and it has no type of its own.
		return badRequest("The request isn't right: %s.", strings.TrimPrefix(err.Error(), "json: "))
	}
	return nil
}

// hasNull reports whether valid JSON contains null anywhere.
func hasNull(body []byte) bool {
	d := json.NewDecoder(bytes.NewReader(body))
	for {
		token, err := d.Token()
		if err != nil {
			return false // The end.
		}
		if token == nil {
			return true
		}
	}
}

// query returns the values after the ? in the address. Each name may be there
// only once, and the caller refuses names that it doesn't know.
func query(r *http.Request) (map[string]string, error) {
	all, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, badRequest("The address has a badly encoded search.")
	}
	one := map[string]string{}
	for name, values := range all {
		if len(values) > 1 {
			return nil, badRequest("Give %q only once.", name)
		}
		one[name] = values[0]
	}
	return one, nil
}

func pathID(r *http.Request) (int64, error) {
	return parseID("The id in the address", r.PathValue("id"))
}

func parseID(name, text string) (int64, error) {
	id, err := strconv.ParseInt(text, 10, 64)
	if err != nil || strconv.FormatInt(id, 10) != text {
		id = 0 // Not in the usual form, such as "+5" or "007".
	}
	return id, checkID(name, id)
}

func checkID(name string, id int64) error {
	if id < 1 {
		return badRequest("%s must be a positive whole number.", name)
	}
	return nil
}

// drain reads what is left of a refused request. Browsers send a whole file
// before they read the reply, and closing the connection earlier makes them
// report a network failure instead. So it reads for as long as data arrives.
func drain(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	defer rc.SetReadDeadline(time.Time{})
	buf := make([]byte, 64<<10)
	for {
		// Not every ResponseWriter has deadlines. Draining works without.
		_ = rc.SetReadDeadline(time.Now().Add(drainTimeout))
		if _, err := r.Body.Read(buf); err != nil {
			return
		}
	}
}
