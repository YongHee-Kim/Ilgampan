package api

import (
	"slices"
	"testing"
)

func TestUpdateProject(t *testing.T) {
	e := newEnv(t, testLimit)
	e.json("POST", "/api/projects", `{"slug":"audio","name":"오디오","repo_tag":"engine"}`)
	e.json("POST", "/api/issues", `{"project_id":1,"title":"x"}`)
	var p project
	e.json("PATCH", "/api/projects/1", `{"name":" 새 이름 "}`).into(200, &p)
	if p.ID != 1 || p.Slug != "audio" || p.Name != "새 이름" || p.RepoTag != "engine" || p.Counts != (counts{Open: 1}) {
		t.Errorf("got %+v", p)
	}
	e.json("PATCH", "/api/projects/1", `{"repo_tag":""}`).into(200, &p)
	if p.Name != "새 이름" || p.RepoTag != "" {
		t.Errorf("got %+v", p)
	}
	for body, text := range map[string]string{
		`{}`: "nothing to change", `{"name":" "}`: "project name", `{"name":null}`: "null", `{"slug":"other"}`: `unknown field "slug"`,
	} {
		e.json("PATCH", "/api/projects/1", body).refused(400, text)
	}
	e.json("PATCH", "/api/projects/99", `{"name":"x"}`).refused(404, "no project 99")
}

func TestLabels(t *testing.T) {
	e := newEnv(t, testLimit)
	e.project("audio")
	e.project("core")
	var list []label
	e.get("/api/projects/1/labels").into(200, &list)
	if len(list) != 10 || list[1] != (label{list[1].ID, 1, "bug", "#d73a4a", "Something isn't working", 0}) {
		t.Errorf("the default labels are %+v", list)
	}

	var l label
	e.json("POST", "/api/projects/1/labels", `{"name":" DSP ","colour":"#ABCDEF","description":"신호 처리"}`).into(201, &l)
	if l != (label{l.ID, 1, "dsp", "#abcdef", "신호 처리", 0}) {
		t.Errorf("got %+v", l)
	}
	id := l.ID
	e.json("POST", "/api/projects/1/labels", `{"name":"Dsp","colour":"#000000"}`).refused(409, `already has a label "dsp"`)
	e.json("POST", "/api/projects/2/labels", `{"name":"dsp","colour":"#000000"}`).into(201, &l) // Another project may have it.
	for body, text := range map[string]string{
		`{"colour":"#000000"}`: "label name", `{"name":"x"}`: "colour", `{"name":"x","colour":"red"}`: "colour",
		`{"name":"x","colour":"#000000","color":"#000000"}`: `unknown field "color"`, `{"name":"x","colour":null}`: "null",
	} {
		e.json("POST", "/api/projects/1/labels", body).refused(400, text)
	}
	e.json("POST", "/api/projects/99/labels", `{"name":"x","colour":"#000000"}`).refused(404, "no project 99")
	e.get("/api/projects/99/labels").refused(404, "no project 99")

	// A change shows on every issue, and fields that are left out stay.
	var d issueDetail
	e.json("POST", "/api/issues", `{"project_id":1,"title":"x","labels":["dsp","bug"]}`).into(201, &d)
	path := "/api/labels/" + itoa(id)
	e.json("PATCH", path, `{"name":"음향"}`).into(200, &l)
	if l != (label{id, 1, "음향", "#abcdef", "신호 처리", 1}) {
		t.Errorf("got %+v", l)
	}
	e.json("PATCH", path, `{"colour":"#111111","description":""}`).into(200, &l)
	if l != (label{id, 1, "음향", "#111111", "", 1}) {
		t.Errorf("got %+v", l)
	}
	e.get("/api/issues/1").into(200, &d)
	if !slices.Equal(d.Labels, []issueLabel{{"bug", "#d73a4a", "Something isn't working"}, {"음향", "#111111", ""}}) {
		t.Errorf("the issue has %+v", d.Labels)
	}
	e.json("PATCH", path, `{"name":"bug"}`).refused(409, `already has a label "bug"`)
	e.json("PATCH", path, `{}`).refused(400, "nothing to change")
	e.json("PATCH", path, `{"colour":""}`).refused(400, "colour")
	e.json("PATCH", path, `{"project_id":2}`).refused(400, "unknown field")
	e.json("PATCH", "/api/labels/999", `{"name":"x"}`).refused(404, "no label 999")

	if r := e.send("DELETE", path, nil); r.status != 204 || len(r.body) != 0 {
		t.Errorf("got %d %q", r.status, r.body)
	}
	e.send("DELETE", path, nil).refused(404, "no label")
	e.get("/api/issues/1").into(200, &d)
	last := d.Events[len(d.Events)-1]
	if !slices.Equal(labelNames(d.Labels), []string{"bug"}) || last.Kind != "label_removed" || last.Old != "음향" || last.New != "" || last.Author != "human" {
		t.Errorf("got %+v", d)
	}
}
