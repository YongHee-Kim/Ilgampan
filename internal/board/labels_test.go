package board

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"ilgampan/internal/db"
)

func TestUpdateProject(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	p := must[db.Project](t)(e.CreateProject(ctx, db.NewProject{Slug: "audio", Name: "Audio", RepoTag: "engine"}))
	e.events()

	name := "  The \n sound "
	got := must[db.Project](t)(e.UpdateProject(ctx, p.ID, db.ProjectUpdate{Name: &name}))
	if got.Name != "The sound" || got.RepoTag != "engine" || got.Slug != "audio" || got.ID != p.ID {
		t.Errorf("after a new name: %+v", got)
	}
	if name != "  The \n sound " {
		t.Error("the caller's value was changed")
	}
	e.wantEvents("project.changed")
	got = must[db.Project](t)(e.UpdateProject(ctx, p.ID, db.ProjectUpdate{RepoTag: new(" ")}))
	if got.Name != "The sound" || got.RepoTag != "" {
		t.Errorf("after an empty tag: %+v", got)
	}
	e.wantEvents("project.changed")
	want := must[db.Project](t)(e.UpdateProject(ctx, p.ID, db.ProjectUpdate{Name: new("Sound"), RepoTag: new("core")}))
	if want.Name != "Sound" || want.RepoTag != "core" || want.Slug != "audio" {
		t.Errorf("after both: %+v", want)
	}
	e.wantEvents("project.changed")

	// The same values again change nothing, so nobody needs to hear of it.
	must[db.Project](t)(e.UpdateProject(ctx, p.ID, db.ProjectUpdate{Name: new(" Sound "), RepoTag: new("core")}))
	for _, c := range []struct {
		update db.ProjectUpdate
		text   string
	}{
		{db.ProjectUpdate{}, "nothing to change"},
		{db.ProjectUpdate{Name: new(" \n")}, "project name can't be empty"},
		{db.ProjectUpdate{Name: new(strings.Repeat("é", maxName+1))}, "project name has 101 characters"},
		{db.ProjectUpdate{Name: new("Lost"), RepoTag: new("a\x1b")}, "repo tag contains control characters"},
	} {
		_, err := e.UpdateProject(ctx, p.ID, c.update)
		wantErr(t, err, KindInvalid, c.text)
	}
	_, err := e.UpdateProject(ctx, 99, db.ProjectUpdate{Name: new("x")})
	wantErr(t, err, KindNotFound, "no project 99")
	if got := must[[]db.Project](t)(e.Projects(ctx)); len(got) != 1 || got[0] != want {
		t.Errorf("refused updates changed something: %+v", got)
	}
	e.wantEvents()
}

// label finds a label of a project by its name.
func (e *env) label(projectID int64, name string) db.Label {
	e.t.Helper()
	labels := must[[]db.Label](e.t)(e.Labels(e.t.Context(), projectID))
	i := slices.IndexFunc(labels, func(l db.Label) bool { return l.Name == name })
	if i < 0 {
		e.t.Fatalf("no label %q in %+v", name, labels)
	}
	return labels[i]
}

func TestCreateLabel(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	p, other := e.project("audio"), e.project("core")
	e.events()

	names := []string{}
	for _, l := range must[[]db.Label](t)(e.Labels(ctx, p.ID)) {
		names = append(names, l.Name)
	}
	if want := []string{"accessibility", "bug", "documentation", "duplicate", "enhancement",
		"good first issue", "help wanted", "invalid", "question", "wontfix"}; !slices.Equal(names, want) {
		t.Errorf("a new project has the labels %q", names)
	}

	l := must[db.Label](t)(e.CreateLabel(ctx, p.ID, db.IssueLabel{Name: "  Long \n Echo ", Colour: " #D73A4A ", Description: " Too  long "}))
	if want := (db.IssueLabel{Name: "long echo", Colour: "#d73a4a", Description: "Too long"}); l.IssueLabel != want || l.ProjectID != p.ID || l.IssueCount != 0 {
		t.Errorf("not tidied: %+v", l)
	}
	if got := e.label(p.ID, "long echo"); got != l {
		t.Errorf("listed as %+v", got)
	}
	e.wantEvents("project.changed")

	_, err := e.CreateLabel(ctx, p.ID, db.IssueLabel{Name: "LONG echo", Colour: "#000000"})
	wantErr(t, err, KindConflict, `already has a label "long echo"`)
	for _, c := range []struct {
		label db.IssueLabel
		text  string
	}{
		{db.IssueLabel{Name: " ", Colour: "#000000"}, "label name can't be empty"},
		{db.IssueLabel{Name: strings.Repeat("a", maxLabel+1), Colour: "#000000"}, "label name has 51 characters"},
		{db.IssueLabel{Name: "x", Colour: "#000000", Description: strings.Repeat("a", maxDescription+1)}, "description has 201 characters"},
		{db.IssueLabel{Name: "x"}, "six hexadecimal digits"},
		{db.IssueLabel{Name: "x", Colour: "d73a4a"}, "six hexadecimal digits"},
		{db.IssueLabel{Name: "x", Colour: "#fff"}, "six hexadecimal digits"},
		{db.IssueLabel{Name: "x", Colour: "#d73a4g"}, "six hexadecimal digits"},
		{db.IssueLabel{Name: "x", Colour: "#d73a4a80"}, "six hexadecimal digits"},
		{db.IssueLabel{Name: "x", Colour: "#d73a4a\n#000000"}, "six hexadecimal digits"},
		{db.IssueLabel{Name: "x", Colour: "red"}, "six hexadecimal digits"},
	} {
		_, err := e.CreateLabel(ctx, p.ID, c.label)
		wantErr(t, err, KindInvalid, c.text)
	}
	_, err = e.CreateLabel(ctx, 99, db.IssueLabel{Name: "x", Colour: "#000000"})
	wantErr(t, err, KindNotFound, "no project 99")
	_, err = e.Labels(ctx, 99)
	wantErr(t, err, KindNotFound, "no project 99")
	e.wantEvents()

	// Each project has its own labels.
	must[db.Label](t)(e.CreateLabel(ctx, other.ID, db.IssueLabel{Name: "long echo", Colour: "#000000"}))
}

func TestLabelLimit(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	p, other := e.project("audio"), e.project("core")
	e.events()
	for i := len(must[[]db.Label](t)(e.Labels(ctx, p.ID))); i < maxProjectLabels; i++ {
		must[db.Label](t)(e.CreateLabel(ctx, p.ID, db.IssueLabel{Name: fmt.Sprintf("label %d", i), Colour: "#ededed"}))
		e.wantEvents("project.changed")
	}
	extra := db.IssueLabel{Name: "extra", Colour: "#ededed"}
	_, err := e.CreateLabel(ctx, p.ID, extra)
	wantErr(t, err, KindInvalid, "100 labels already. The limit is 100")
	if n := len(must[[]db.Label](t)(e.Labels(ctx, p.ID))); n != maxProjectLabels {
		t.Errorf("%d labels", n)
	}
	e.wantEvents()

	// Deleting one makes room, and other projects have their own limit.
	if err := e.DeleteLabel(ctx, e.label(p.ID, "bug").ID); err != nil {
		t.Fatal(err)
	}
	must[db.Label](t)(e.CreateLabel(ctx, p.ID, extra))
	must[db.Label](t)(e.CreateLabel(ctx, other.ID, extra))
}

func TestUpdateLabel(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	p := e.project("audio")
	add := func(labels ...string) int64 {
		return must[IssueDetail](t)(e.CreateIssue(ctx, NewIssue{ProjectID: p.ID, Title: "x", Labels: labels})).ID
	}
	one, two, three := add("bug", "question"), add("bug"), add("question")
	bug := e.label(p.ID, "bug")
	e.events()

	name := " Defect "
	l := must[db.Label](t)(e.UpdateLabel(ctx, bug.ID, db.LabelUpdate{Name: &name}))
	if l.ID != bug.ID || l.Name != "defect" || l.Colour != bug.Colour || l.Description != bug.Description || l.IssueCount != 2 {
		t.Errorf("renamed: %+v", l)
	}
	if name != " Defect " {
		t.Error("the caller's value was changed")
	}
	e.wantEvents("project.changed")
	for id, want := range map[int64][]string{one: {"defect", "question"}, two: {"defect"}, three: {"question"}} {
		if d := e.get(id); !slices.Equal(d.LabelNames(), want) || len(d.Events) != 0 {
			t.Errorf("issue %d has %q and the history %+v, want %q and none", id, d.LabelNames(), d.Events, want)
		}
	}
	l = must[db.Label](t)(e.UpdateLabel(ctx, bug.ID, db.LabelUpdate{Colour: new("#ABCDEF"), Description: new("")}))
	if want := (db.IssueLabel{Name: "defect", Colour: "#abcdef"}); l.IssueLabel != want || e.get(two).Labels[0] != want {
		t.Errorf("recoloured: %+v", l)
	}
	e.wantEvents("project.changed")

	must[db.Label](t)(e.UpdateLabel(ctx, bug.ID, db.LabelUpdate{Name: new("DEFECT"), Colour: new("#ABCDEF")}))
	_, err := e.UpdateLabel(ctx, bug.ID, db.LabelUpdate{Name: new("Question"), Colour: new("#000000")})
	wantErr(t, err, KindConflict, `already has a label "question"`)
	for _, c := range []struct {
		update db.LabelUpdate
		text   string
	}{
		{db.LabelUpdate{}, "nothing to change"},
		{db.LabelUpdate{Name: new("")}, "label name can't be empty"},
		{db.LabelUpdate{Colour: new("")}, "six hexadecimal digits"},
		{db.LabelUpdate{Description: new(strings.Repeat("a", maxDescription+1))}, "description has"},
	} {
		_, err := e.UpdateLabel(ctx, bug.ID, c.update)
		wantErr(t, err, KindInvalid, c.text)
	}
	_, err = e.UpdateLabel(ctx, 999, db.LabelUpdate{Name: new("x")})
	wantErr(t, err, KindNotFound, "no label 999")
	if got := e.label(p.ID, "defect"); got != l {
		t.Errorf("refused updates changed something: %+v", got)
	}
	e.wantEvents()
}

func TestDeleteLabel(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	p := e.project("audio")
	id := must[IssueDetail](t)(e.CreateIssue(ctx, NewIssue{ProjectID: p.ID, Title: "x", Labels: []string{"bug", "question"}})).ID
	bug := e.label(p.ID, "bug")
	e.events()
	if err := e.DeleteLabel(ctx, bug.ID); err != nil {
		t.Fatal(err)
	}
	e.wantEvents("project.changed")
	d := e.get(id)
	if !slices.Equal(d.LabelNames(), []string{"question"}) {
		t.Errorf("labels %q", d.LabelNames())
	}
	if len(d.Events) != 1 || d.Events[0].Kind != db.EventLabelRemoved || d.Events[0].Old != "bug" || d.Events[0].New != "" ||
		d.Events[0].By != (db.Actor{Author: db.AuthorHuman}) {
		t.Errorf("history: %+v", d.Events)
	}
	wantErr(t, e.DeleteLabel(ctx, bug.ID), KindNotFound, fmt.Sprintf("no label %d", bug.ID))
	_, err := e.UpdateIssue(ctx, id, edit(db.IssueUpdate{Labels: &[]string{"bug"}}))
	wantErr(t, err, KindInvalid, `no label "bug"`)
	e.wantEvents()
}

// An agent has to be able to correct itself from the error alone.
func TestUnknownLabels(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	p, other := e.project("audio"), e.project("core")
	must[db.Label](t)(e.CreateLabel(ctx, other.ID, db.IssueLabel{Name: "elsewhere", Colour: "#ededed"}))
	id := e.issue().ID
	const all = "Use: accessibility, bug, documentation, duplicate, enhancement, good first issue, help wanted, invalid, question, wontfix."
	refused := func(text string) {
		t.Helper()
		e.events()
		for _, name := range []string{"Nope", "elsewhere"} {
			names, want := []string{"bug", name}, fmt.Sprintf(`no label "%s"`, strings.ToLower(name))
			_, createErr := e.CreateIssue(ctx, NewIssue{ProjectID: p.ID, Title: "x", Labels: names[1:]})
			_, agentErr := e.AgentCreateIssue(ctx, AgentIssue{Project: "audio", Title: "x", Labels: names[1:]})
			_, updateErr := e.UpdateIssue(ctx, id, edit(db.IssueUpdate{Title: new("Lost"), Labels: new(names[1:])}))
			_, replyErr := e.AgentReply(ctx, id, AgentReply{Body: "x", Labels: new(names[1:])})
			for _, err := range []error{createErr, agentErr, updateErr, replyErr} {
				wantErr(t, err, KindInvalid, want)
				wantErr(t, err, KindInvalid, text)
			}
		}
		if d := e.get(id); d.Title != "Echo" || d.CommentCount != 0 || len(d.Labels) != 0 {
			t.Errorf("a refused label changed the issue: %+v", d)
		}
		if n := len(must[[]db.IssueSummary](t)(e.Issues(ctx, IssueFilter{}))); n != 1 {
			t.Errorf("%d issues", n)
		}
		e.wantEvents()
	}
	refused(all)

	// A comma in a name must not look like the end of it.
	must[db.Label](t)(e.UpdateLabel(ctx, e.label(p.ID, "bug").ID, db.LabelUpdate{Name: new("bug, big")}))
	refused(`Use: accessibility, "bug, big", documentation,`)
	for _, l := range must[[]db.Label](t)(e.Labels(ctx, p.ID)) {
		if err := e.DeleteLabel(ctx, l.ID); err != nil {
			t.Fatal(err)
		}
	}
	refused("this project has no labels")
}
