package api

import (
	"net/http"
	"strings"
)

// listRefs answers with the issues of a project that a text refers to, by
// number, or with a few that match what the user is typing.
func (s *service) listRefs(r *http.Request) (any, error) {
	values, err := query(r)
	if err != nil {
		return nil, err
	}
	for name := range values {
		switch name {
		case "project_id", "numbers", "q":
		default:
			return nil, badRequest("Unknown field %q. Use project_id and numbers, or q and project_id.", name)
		}
	}
	project, inProject := values["project_id"]
	list, byNumber := values["numbers"]
	q, byText := values["q"]
	switch {
	case byNumber && byText:
		return nil, badRequest("Give either numbers or q, but not both.")
	case byNumber && !inProject:
		return nil, badRequest("Give project_id with numbers.")
	case !byNumber && !byText:
		return nil, badRequest("Give project_id and numbers, or q.")
	}
	var projectID int64 // 0 means all projects
	if inProject {
		if projectID, err = parseID("project_id", project); err != nil {
			return nil, err
		}
	}
	if byText {
		refs, err := s.board.FindRefs(r.Context(), q, projectID)
		return each(refs, refJSON), err
	}
	var numbers []int64
	for text := range strings.SplitSeq(list, ",") {
		number, err := parseID("Each of the numbers", text)
		if err != nil {
			return nil, err
		}
		numbers = append(numbers, number)
	}
	refs, err := s.board.Refs(r.Context(), projectID, numbers)
	return each(refs, refJSON), err
}
