package board

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"ilgampan/internal/db"
)

// user is who writes through every method that doesn't start with Agent.
var user = db.Actor{Author: db.AuthorHuman}

// Labels returns the labels of a project by name.
func (b *Board) Labels(ctx context.Context, projectID int64) ([]db.Label, error) {
	var labels []db.Label
	err := b.db.View(ctx, func(r *db.Reader) (err error) {
		if _, err := getProject(ctx, r, projectID); err != nil {
			return err
		}
		labels, err = r.ListLabels(ctx, projectID)
		return err
	})
	return labels, err
}

// CreateLabel adds a label to a project. A name that is in use is a conflict.
func (b *Board) CreateLabel(ctx context.Context, projectID int64, n db.IssueLabel) (db.Label, error) {
	c := checker{}
	c.labelName(&n.Name)
	c.colour(&n.Colour)
	c.line(&n.Description, "description", maxDescription)
	if c.err != nil {
		return db.Label{}, c.err
	}
	var l db.Label
	err := b.update(ctx, func(w *db.Writer) error {
		if _, err := getProject(ctx, w.Reader, projectID); err != nil {
			return err
		}
		labels, err := w.ListLabels(ctx, projectID)
		if err != nil {
			return err
		}
		if len(labels) >= maxProjectLabels {
			return invalid("The project has %d labels already. The limit is %d.", len(labels), maxProjectLabels)
		}
		l, err = w.CreateLabel(ctx, projectID, n)
		return labelTaken(err, n.Name)
	})
	if err != nil {
		return db.Label{}, err
	}
	b.projectChanged(projectID)
	return l, nil
}

// UpdateLabel changes the fields that are set in u, on every issue with the
// label.
func (b *Board) UpdateLabel(ctx context.Context, id int64, u db.LabelUpdate) (db.Label, error) {
	if u == (db.LabelUpdate{}) {
		return db.Label{}, invalid("There is nothing to change.")
	}
	c := checker{}
	if u.Name != nil {
		u.Name = new(*u.Name)
		c.labelName(u.Name)
	}
	if u.Colour != nil {
		u.Colour = new(*u.Colour)
		c.colour(u.Colour)
	}
	if u.Description != nil {
		u.Description = new(*u.Description)
		c.line(u.Description, "description", maxDescription)
	}
	if c.err != nil {
		return db.Label{}, c.err
	}
	var before, after db.Label
	err := b.update(ctx, func(w *db.Writer) (err error) {
		if before, err = getLabel(ctx, w.Reader, id); err != nil {
			return err
		}
		after, err = w.UpdateLabel(ctx, id, u)
		if u.Name != nil {
			err = labelTaken(err, *u.Name)
		}
		return err
	})
	if err != nil {
		return db.Label{}, err
	}
	if after != before {
		b.projectChanged(after.ProjectID)
	}
	return after, nil
}

// DeleteLabel deletes a label and removes it from its issues.
func (b *Board) DeleteLabel(ctx context.Context, id int64) error {
	return b.deleteLabel(ctx, user, id)
}

// AgentDeleteLabel deletes a label that no issue has. Only the user can delete
// one that is in use, because that changes every issue and can't be undone.
func (b *Board) AgentDeleteLabel(ctx context.Context, agentName string, id int64) error {
	c := checker{}
	c.line(&agentName, "agent name", maxAgentName)
	if c.err != nil {
		return c.err
	}
	return b.deleteLabel(ctx, db.Actor{Author: db.AuthorAgent, AgentName: agentName}, id)
}

func (b *Board) deleteLabel(ctx context.Context, by db.Actor, id int64) error {
	var l db.Label
	err := b.update(ctx, func(w *db.Writer) (err error) {
		if l, err = getLabel(ctx, w.Reader, id); err != nil {
			return err
		}
		if by.Author == db.AuthorAgent && l.IssueCount > 0 {
			issues := "1 issue has"
			if l.IssueCount > 1 {
				issues = fmt.Sprintf("%d issues have", l.IssueCount)
			}
			return problem(KindConflict, nil, `%s the label "%s", so an agent can't delete it. The user can, in the project settings.`, issues, l.Name)
		}
		return w.DeleteLabel(ctx, by, id)
	})
	if err != nil {
		return err
	}
	b.projectChanged(l.ProjectID)
	return nil
}

func getLabel(ctx context.Context, r *db.Reader, id int64) (db.Label, error) {
	l, err := r.GetLabel(ctx, id)
	return l, orNotFound(err, "There is no label %d.", id)
}

func labelTaken(err error, name string) error {
	if errors.Is(err, db.ErrConflict) {
		return problem(KindConflict, err, `The project already has a label "%s".`, name)
	}
	return err
}

// knowsLabels refuses names that the project doesn't have. The error lists those
// that it has, so that an agent can correct itself without another call.
func knowsLabels(ctx context.Context, r *db.Reader, projectID int64, names []string) error {
	if len(names) == 0 {
		return nil
	}
	labels, err := r.ListLabels(ctx, projectID)
	if err != nil {
		return err
	}
	known := make([]string, len(labels))
	for i, l := range labels {
		known[i] = l.Name
	}
	for _, name := range names {
		if slices.Contains(known, name) {
			continue
		}
		if len(known) == 0 {
			return invalid(`There is no label "%s", as this project has no labels.`, name)
		}
		for i, k := range known {
			if strings.Contains(k, ",") {
				known[i] = `"` + k + `"`
			}
		}
		return invalid(`This project has no label "%s". Use: %s.`, name, strings.Join(known, ", "))
	}
	return nil
}

func (c *checker) labelName(name *string) {
	c.required(name, "label name", maxLabel)
	*name = strings.ToLower(*name)
}

var colourPattern = regexp.MustCompile(`^#[0-9a-f]{6}$`)

func (c *checker) colour(colour *string) {
	*colour = strings.ToLower(strings.TrimSpace(*colour))
	if !colourPattern.MatchString(*colour) {
		c.fail("A colour is # and six hexadecimal digits, such as #d73a4a.")
	}
}

func (c *checker) assignee(a db.Assignee) {
	switch a {
	case db.AssigneeNobody, db.AssigneeHuman, db.AssigneeAgent:
	default:
		c.fail("The assignee must be human, agent or empty.")
	}
}
