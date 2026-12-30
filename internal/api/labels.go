package api

import (
	"net/http"

	"ilgampan/internal/db"
)

func (s *service) listLabels(r *http.Request) (any, error) {
	projectID, err := pathID(r)
	if err != nil {
		return nil, err
	}
	labels, err := s.board.Labels(r.Context(), projectID)
	return each(labels, labelJSON), err
}

func (s *service) createLabel(r *http.Request) (any, error) {
	projectID, err := pathID(r)
	if err != nil {
		return nil, err
	}
	var in struct {
		Name        string `json:"name"`
		Colour      string `json:"colour"`
		Description string `json:"description"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	l, err := s.board.CreateLabel(r.Context(), projectID, db.IssueLabel{Name: in.Name, Colour: in.Colour, Description: in.Description})
	return labelJSON(l), err
}

func (s *service) updateLabel(r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	var in struct {
		Name        *string `json:"name"`
		Colour      *string `json:"colour"`
		Description *string `json:"description"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	l, err := s.board.UpdateLabel(r.Context(), id, db.LabelUpdate{Name: in.Name, Colour: in.Colour, Description: in.Description})
	return labelJSON(l), err
}

func (s *service) deleteLabel(r *http.Request) (any, error) {
	id, err := pathID(r)
	if err != nil {
		return nil, err
	}
	return nil, s.board.DeleteLabel(r.Context(), id)
}
