package api

import (
	"net/http"
	"strings"
)

// listRefs answers with the issues that a text refers to, by number, or with a
// few that match what the user is typing.
func (s *service) listRefs(r *http.Request) (any, error) {
	values, err := query(r)
	if err != nil {
		return nil, err
	}
	for name := range values {
		switch name {
		case "ids", "q", "project_id":
		default:
			return nil, badRequest("Unknown field %q. Use ids, or q and project_id.", name)
		}
	}
	list, byID := values["ids"]
	q, byText := values["q"]
	project, inProject := values["project_id"]
	switch {
	case byID && (byText || inProject):
		return nil, badRequest("Give either ids, or q and project_id, but not both.")
	case byID:
		var ids []int64
		for text := range strings.SplitSeq(list, ",") {
			id, err := parseID("Each of the ids", text)
			if err != nil {
				return nil, err
			}
			ids = append(ids, id)
		}
		refs, err := s.board.Refs(r.Context(), ids)
		return each(refs, refJSON), err
	case !byText:
		return nil, badRequest("Give ids or q.")
	}
	var projectID int64
	if inProject {
		if projectID, err = parseID("project_id", project); err != nil {
			return nil, err
		}
	}
	refs, err := s.board.FindRefs(r.Context(), q, projectID)
	return each(refs, refJSON), err
}
