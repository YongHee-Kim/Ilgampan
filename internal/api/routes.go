package api

import (
	"iter"
	"log"
	"net/http"

	"ilgampan/internal/board"
	"ilgampan/internal/db"
)

// BoardRoutes returns the routes function for [New] that serves the board:
// health, projects, labels, issues, comments, verdicts, references, uploads and
// media. The handlers only translate; every rule is in the board, which records
// these writes as the user's.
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
		mux.HandleFunc("PATCH /api/projects/{id}", answer(http.StatusOK, s.updateProject))
		mux.HandleFunc("DELETE /api/projects/{id}", answer(http.StatusNoContent, s.deleteProject))
		mux.HandleFunc("GET /api/projects/{id}/labels", answer(http.StatusOK, s.listLabels))
		mux.HandleFunc("POST /api/projects/{id}/labels", answer(http.StatusCreated, s.createLabel))
		mux.HandleFunc("PATCH /api/labels/{id}", answer(http.StatusOK, s.updateLabel))
		mux.HandleFunc("DELETE /api/labels/{id}", answer(http.StatusNoContent, s.deleteLabel))
		mux.HandleFunc("GET /api/issues", answer(http.StatusOK, s.listIssues))
		mux.HandleFunc("POST /api/issues", answer(http.StatusCreated, s.createIssue))
		mux.HandleFunc("GET /api/issues/{id}", answer(http.StatusOK, s.getIssue))
		mux.HandleFunc("GET /api/issues/{project}/{number}", answer(http.StatusOK, s.getIssueByNumber))
		mux.HandleFunc("PATCH /api/issues/{id}", answer(http.StatusOK, s.updateIssue))
		mux.HandleFunc("DELETE /api/issues/{id}", answer(http.StatusNoContent, s.deleteIssue))
		mux.HandleFunc("POST /api/issues/{id}/comments", answer(http.StatusCreated, s.addComment))
		mux.HandleFunc("PATCH /api/comments/{id}", answer(http.StatusOK, s.editComment))
		mux.HandleFunc("POST /api/issues/{id}/verdict", answer(http.StatusOK, s.postVerdict))
		mux.HandleFunc("POST /api/issues/{id}/attachments", answer(http.StatusCreated, s.upload))
		mux.HandleFunc("GET /api/refs", answer(http.StatusOK, s.listRefs))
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

func (s *service) updateProject(r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	var in struct {
		Name    *string `json:"name"`
		RepoTag *string `json:"repo_tag"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	p, err := s.board.UpdateProject(r.Context(), id, db.ProjectUpdate{Name: in.Name, RepoTag: in.RepoTag})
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
	values, err := query(r)
	if err != nil {
		return nil, err
	}
	var f board.IssueFilter
	for name, value := range values {
		switch name {
		case "project_id":
			if f.ProjectID, err = parseID(name, value); err != nil {
				return nil, err
			}
		case "status":
			f.Status = db.Status(value)
		case "label":
			f.Label = value
		case "assignee":
			f.Assignee = db.Assignee(value)
		case "q":
			f.Query = value
		default:
			return nil, badRequest("Unknown filter %q. Use project_id, status, label, assignee or q.", name)
		}
	}
	issues, err := s.board.Issues(r.Context(), f)
	return each(issues, summaryJSON), err
}

type newIssue struct {
	ProjectID int64        `json:"project_id"`
	Title     string       `json:"title"`
	Body      string       `json:"body"`
	Labels    []string     `json:"labels"`
	Assignee  *db.Assignee `json:"assignee"` // Nil means an agent
	RepoRef   string       `json:"repo_ref"`
}

// createIssue takes the issue as JSON, or as a form if it has files.
func (s *service) createIssue(r *http.Request) (any, error) {
	var in newIssue
	var files iter.Seq2[board.NewFile, error]
	var err error
	if isForm(r) {
		files, err = issueForm(r, &in)
	} else {
		err = decode(r, &in)
	}
	if err != nil {
		return nil, err
	}
	if err := checkID("project_id", in.ProjectID); err != nil {
		return nil, err
	}
	assignee := db.AssigneeAgent
	if in.Assignee != nil {
		assignee = *in.Assignee
	}
	d, err := s.board.CreateIssue(r.Context(), board.NewIssue{
		ProjectID: in.ProjectID, Title: in.Title, Body: in.Body, Labels: in.Labels, Assignee: assignee,
		RepoRef: in.RepoRef, Files: files,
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

// getIssueByNumber finds the issue by the project's slug and the number that
// people see. All other addresses of an issue have its id.
func (s *service) getIssueByNumber(r *http.Request) (any, error) {
	number, err := parseID("The issue number", r.PathValue("number"))
	if err != nil {
		return nil, err
	}
	d, err := s.board.IssueByNumber(r.Context(), r.PathValue("project"), number, board.CommentRange{})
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
		Title         *string      `json:"title"`
		Status        *db.Status   `json:"status"`
		Labels        *[]string    `json:"labels"`
		Assignee      *db.Assignee `json:"assignee"`
		RepoRef       *string      `json:"repo_ref"`
		Body          *string      `json:"body"`
		ExpectedBody  *string      `json:"expected_body"`
		AttachmentIDs []int64      `json:"attachment_ids"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	d, err := s.board.UpdateIssue(r.Context(), id, board.IssueEdit{
		IssueUpdate: db.IssueUpdate{
			Title: in.Title, Status: in.Status, Labels: in.Labels, Assignee: in.Assignee, RepoRef: in.RepoRef, Body: in.Body,
		},
		ExpectedBody: in.ExpectedBody, AttachmentIDs: in.AttachmentIDs,
	})
	return detailJSON(d), err
}

func (s *service) deleteIssue(r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	return nil, s.board.DeleteIssue(r.Context(), id)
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

func (s *service) editComment(r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	var in struct {
		Body          *string `json:"body"`
		AttachmentIDs []int64 `json:"attachment_ids"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if in.Body == nil { // Otherwise, adding a file without it would erase the text.
		return nil, badRequest(`The field "body" is missing. Send the whole text of the comment.`)
	}
	c, err := s.board.EditNote(r.Context(), id, board.NewNote{Body: *in.Body, AttachmentIDs: in.AttachmentIDs})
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
