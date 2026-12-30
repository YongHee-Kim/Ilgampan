package api

import (
	"log"
	"net/http"
	"net/url"

	"ilgampan/internal/board"
	"ilgampan/internal/db"
)

// BoardRoutes returns the routes function for [New] that serves the board:
// health, projects, issues, comments, verdicts, uploads and media. The handlers only
// translate; every rule is in the board, which records these writes as the
// user's.
func BoardRoutes(b *board.Board) func(*http.ServeMux) {
	s := &service{b}
	return func(mux *http.ServeMux) {
		// The page reads the limit, so that it can refuse a larger file before
		// sending it. The board checks every file itself as well.
		mux.HandleFunc("GET /api/health", answer(http.StatusOK, func(*http.Request) (any, error) {
			return health{"ok", b.MaxFileBytes()}, nil
		}))
		mux.HandleFunc("GET /api/projects", answer(http.StatusOK, s.listProjects))
		mux.HandleFunc("POST /api/projects", answer(http.StatusCreated, s.createProject))
		mux.HandleFunc("DELETE /api/projects/{id}", answer(http.StatusNoContent, s.deleteProject))
		mux.HandleFunc("GET /api/issues", answer(http.StatusOK, s.listIssues))
		mux.HandleFunc("POST /api/issues", answer(http.StatusCreated, s.createIssue))
		mux.HandleFunc("GET /api/issues/{id}", answer(http.StatusOK, s.getIssue))
		mux.HandleFunc("PATCH /api/issues/{id}", answer(http.StatusOK, s.updateIssue))
		mux.HandleFunc("POST /api/issues/{id}/comments", answer(http.StatusCreated, s.addComment))
		mux.HandleFunc("POST /api/issues/{id}/verdict", answer(http.StatusOK, s.postVerdict))
		mux.HandleFunc("POST /api/issues/{id}/attachments", answer(http.StatusCreated, s.upload))
		mux.HandleFunc("GET /api/media/{id}", s.serveMedia)
		// Until web players exist. Remove this when registering the real route.
		mux.HandleFunc("GET /api/players", answer(http.StatusOK, func(*http.Request) (any, error) {
			return []struct{}{}, nil
		}))
	}
}

type service struct{ board *board.Board }

// answer sends what fn returns as JSON with the given status, or its error.
func answer(status int, fn func(*http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, err := fn(r)
		switch {
		case err != nil:
			fail(w, r, err)
		case status == http.StatusNoContent:
			w.WriteHeader(status)
		default:
			writeJSON(w, status, v)
		}
	}
}

func (s *service) listProjects(r *http.Request) (any, error) {
	projects, err := s.board.Projects(r.Context())
	return each(projects, projectJSON), err
}

func (s *service) createProject(r *http.Request) (any, error) {
	var in struct {
		Slug    string `json:"slug"`
		Name    string `json:"name"`
		RepoTag string `json:"repo_tag"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	p, err := s.board.CreateProject(r.Context(), db.NewProject{Slug: in.Slug, Name: in.Name, RepoTag: in.RepoTag})
	return projectJSON(p), err
}

func (s *service) deleteProject(r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	return nil, s.board.DeleteProject(r.Context(), id)
}

func (s *service) listIssues(r *http.Request) (any, error) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, badRequest("The address has a badly encoded search.")
	}
	var f board.IssueFilter
	for name, values := range query {
		if len(values) > 1 {
			return nil, badRequest("Give %q only once.", name)
		}
		switch value := values[0]; name {
		case "project_id":
			if f.ProjectID, err = parseID(name, value); err != nil {
				return nil, err
			}
		case "status":
			f.Status = db.Status(value)
		case "label":
			f.Label = value
		case "q":
			f.Query = value
		default:
			return nil, badRequest("Unknown filter %q. Use project_id, status, label or q.", name)
		}
	}
	issues, err := s.board.Issues(r.Context(), f)
	return each(issues, summaryJSON), err
}

func (s *service) createIssue(r *http.Request) (any, error) {
	var in struct {
		ProjectID int64    `json:"project_id"`
		Title     string   `json:"title"`
		Body      string   `json:"body"`
		Labels    []string `json:"labels"`
		RepoRef   string   `json:"repo_ref"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if err := checkID("project_id", in.ProjectID); err != nil {
		return nil, err
	}
	d, err := s.board.CreateIssue(r.Context(), board.NewIssue{
		ProjectID: in.ProjectID, Title: in.Title, Body: in.Body, Labels: in.Labels, RepoRef: in.RepoRef,
	})
	return detailJSON(d), err
}

func (s *service) getIssue(r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	d, err := s.board.Issue(r.Context(), id, board.CommentRange{})
	return detailJSON(d), err
}

func (s *service) updateIssue(r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	// Pointers tell a missing field from an empty one. decode refuses null,
	// which would otherwise look like a missing field.
	var in struct {
		Title   *string    `json:"title"`
		Status  *db.Status `json:"status"`
		Labels  *[]string  `json:"labels"`
		RepoRef *string    `json:"repo_ref"`
		Body    *string    `json:"body"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	d, err := s.board.UpdateIssue(r.Context(), id, db.IssueUpdate{
		Title: in.Title, Status: in.Status, Labels: in.Labels, RepoRef: in.RepoRef, Body: in.Body,
	})
	return detailJSON(d), err
}

func (s *service) addComment(r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	var in struct {
		Body          string  `json:"body"`
		AttachmentIDs []int64 `json:"attachment_ids"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	c, err := s.board.AddNote(r.Context(), id, board.NewNote{Body: in.Body, AttachmentIDs: in.AttachmentIDs})
	return commentJSON(c), err
}

func (s *service) postVerdict(r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	var in struct {
		ReviewID int64      `json:"review_id"`
		Verdict  db.Verdict `json:"verdict"`
		Body     string     `json:"body"`
		Items    []struct {
			ID   int64   `json:"id"`
			Mark db.Mark `json:"mark"`
			Note string  `json:"note"`
		} `json:"items"`
		AttachmentIDs []int64 `json:"attachment_ids"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if err := checkID("review_id", in.ReviewID); err != nil {
		return nil, err
	}
	v := board.NewVerdict{ReviewID: in.ReviewID, Verdict: in.Verdict, Body: in.Body, AttachmentIDs: in.AttachmentIDs}
	for _, i := range in.Items {
		v.Answers = append(v.Answers, board.Answer{ItemID: i.ID, Mark: i.Mark, Note: i.Note})
	}
	d, err := s.board.PostVerdict(r.Context(), id, v)
	return detailJSON(d), err
}

var statusOf = map[board.Kind]int{
	board.KindInternal: http.StatusInternalServerError,
	board.KindInvalid:  http.StatusBadRequest,
	board.KindNotFound: http.StatusNotFound,
	board.KindConflict: http.StatusConflict,
	board.KindTooLarge: http.StatusRequestEntityTooLarge,
}

// fail answers with err. Faults in the board are logged in full, and the client
// only gets a general message.
func fail(w http.ResponseWriter, r *http.Request, err error) {
	status, message := http.StatusInternalServerError, ""
	if e, ok := asRequestError(err); ok {
		status, message = e.status, e.message
	} else {
		var kind board.Kind
		kind, message = board.Explain(err)
		status = statusOf[kind]
		if kind == board.KindInternal && !clientLeft(r, err) {
			log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
		}
	}
	drain(w, r)
	writeError(w, status, message)
}
