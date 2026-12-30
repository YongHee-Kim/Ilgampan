package api

import (
	"io"
	"iter"
	"mime"
	"mime/multipart"
	"net/http"

	"ilgampan/internal/board"
)

// maxFieldBytes is far above the board's own limit for a set or version.
const maxFieldBytes = 4 << 10

// upload passes a file straight from the connection to the board. The other
// fields must come first, because the board needs them before the file.
func (s *service) upload(r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	form, err := r.MultipartReader()
	if err != nil {
		return nil, badRequest("Send the file as a form, with the content type multipart/form-data.")
	}
	var u board.Upload
	seen := map[string]bool{}
	for {
		part, err := form.NextPart()
		if err == io.EOF {
			return nil, badRequest(`Attach a file, in the field "file".`)
		}
		if err != nil {
			return nil, brokenForm()
		}
		name := part.FormName()
		if name == "file" {
			if u.Filename = part.FileName(); u.Filename == "" {
				return nil, namelessFile()
			}
			a, err := s.board.Upload(r.Context(), id, u, lastPart{part, form})
			return attachmentJSON(a), err
		}
		if seen[name] {
			return nil, badRequest("The field %q is there twice.", name)
		}
		seen[name] = true

		value, err := io.ReadAll(io.LimitReader(part, maxFieldBytes+1))
		if err != nil {
			return nil, badRequest("The upload stopped early. Try again.")
		}
		if len(value) > maxFieldBytes {
			return nil, badRequest("The field %q is too long.", name)
		}
		switch name {
		case "draft":
			// Anything else could show a file to agents too early.
			if u.Draft = string(value) == "1"; !u.Draft {
				return nil, badRequest(`The field "draft" must be 1. Leave it out if the file isn't a draft.`)
			}
		case "set":
			u.Set = string(value)
		case "version":
			u.Version = string(value)
		default:
			return nil, badRequest("Unknown field %q. Use draft, set, version and file.", name)
		}
	}
}

func isForm(r *http.Request) bool {
	t, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return t == "multipart/form-data"
}

// issueForm reads the first field of a new issue's form, which is the issue as
// JSON. The files after it are read only when the board asks for them.
func issueForm(r *http.Request, in *newIssue) (iter.Seq2[board.NewFile, error], error) {
	form, err := r.MultipartReader()
	if err != nil {
		return nil, badRequest("The form can't be read, because its content type has no boundary.")
	}
	part, err := form.NextPart()
	switch {
	case err == io.EOF:
		return nil, badRequest(`Send the issue as JSON, in the field "issue".`)
	case err != nil:
		return nil, brokenForm()
	case part.FormName() != "issue":
		return nil, badRequest(`The field "issue" must come first, not %q.`, part.FormName())
	}
	if err := decodeJSON(part, in); err != nil {
		return nil, err
	}
	return formFiles(form), nil
}

// formFiles returns the rest of a form, where every field must be a file. A
// problem ends the list with an error, so the board creates nothing.
func formFiles(form *multipart.Reader) iter.Seq2[board.NewFile, error] {
	return func(yield func(board.NewFile, error) bool) {
		for {
			part, err := form.NextPart()
			switch {
			case err == io.EOF:
				return
			case err != nil:
				err = brokenForm()
			case part.FormName() == "issue":
				err = badRequest(`The field "issue" is there twice.`)
			case part.FormName() != "file":
				err = badRequest("Unknown field %q. Use issue, then file.", part.FormName())
			case part.FileName() == "":
				err = namelessFile()
			}
			if err != nil {
				yield(board.NewFile{}, err)
				return
			}
			if !yield(board.NewFile{Filename: part.FileName(), Content: part}, nil) {
				return
			}
		}
	}
}

func brokenForm() error {
	return badRequest("The upload isn't a valid form, or it stopped early. Try again.")
}

func namelessFile() error {
	return badRequest(`The field "file" must be a file with a name.`)
}

// lastPart reads the file and then checks that the form ends there. A problem
// comes out as a read error, so the board drops the file instead of storing it.
type lastPart struct {
	file *multipart.Part
	form *multipart.Reader
}

func (p lastPart) Read(b []byte) (int, error) {
	n, err := p.file.Read(b)
	if err != io.EOF {
		return n, err
	}
	next, err := p.form.NextPart()
	switch {
	case err != nil:
		return n, err // io.EOF if the form is complete.
	case next.FormName() == "file":
		return n, badRequest("Upload one file at a time.")
	}
	return n, badRequest("The field %q must come before the file.", next.FormName())
}
