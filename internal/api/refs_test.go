package api

import (
	"slices"
	"strings"
	"testing"
)

func TestRefs(t *testing.T) {
	e := newEnv(t, testLimit)
	e.project("audio")
	e.project("core")
	e.json("POST", "/api/issues", `{"project_id":1,"title":"피아노 울림","body":"**여운**이 [짧다](https://example.com)","labels":["bug"]}`)
	e.json("POST", "/api/issues", `{"project_id":2,"title":"피아노 건반","body":"#1과 `+"`#2`"+`"}`)
	e.json("POST", "/api/issues", `{"project_id":2,"title":"Version 1"}`)

	// The ids are 1 for audio #1, 2 for core #1 and 3 for core #2.
	for query, want := range map[string][]int64{
		"project_id=1&numbers=1":                                 {1},
		"project_id=2&numbers=1":                                 {2},
		"project_id=2&numbers=2,1,2":                             {3, 2},
		"project_id=1&numbers=2,1":                               {1}, // Only core has #2.
		"project_id=2&numbers=99,2":                              {3},
		"project_id=2&numbers=3":                                 {}, // An id, not a number
		"project_id=2&numbers=" + strings.Repeat("1,", 99) + "2": {2, 3},
		"q=1":                               {1, 2, 3}, // The numbers, then the title
		"q=1&project_id=1":                  {1},
		"q=1&project_id=2":                  {2, 3},
		"q=99":                              {},
		"q=":                                {3, 2, 1},
		"q=&project_id=2":                   {3, 2},
		"q=%ED%94%BC%EC%95%84":              {2, 1}, // 피아
		"q=%ED%94%BC%EC%95%84&project_id=1": {1},
		"q=%ED%94%BC%EC%95%84&project_id=2": {2},
		"q=1&project_id=99":                 {},
	} {
		var refs []issueRef
		e.get("/api/refs?"+query).into(200, &refs)
		if ids := each(refs, func(r issueRef) int64 { return r.ID }); !slices.Equal(ids, want) {
			t.Errorf("%s: got %v, want %v", query, ids, want)
		}
	}
	var refs []issueRef
	e.get("/api/refs?project_id=1&numbers=1").into(200, &refs)
	if r := refs[0]; r.Number != 1 || r.ProjectID != 1 || r.Title != "피아노 울림" || r.Status != "open" || r.ProjectSlug != "audio" ||
		r.Author != "human" || r.AgentName != "" || r.Excerpt != "여운이 짧다" || !slices.Equal(labelNames(r.Labels), []string{"bug"}) {
		t.Errorf("got %+v", r)
	}
	e.get("/api/refs?project_id=2&numbers=2").into(200, &refs)
	if r := refs[0]; r.ID != 3 || r.Number != 2 || r.ProjectID != 2 || r.ProjectSlug != "core" {
		t.Errorf("got %+v", r)
	}

	for query, text := range map[string]string{
		"": "Give project_id and numbers, or q", "project_id=1": "Give project_id and numbers, or q",
		"numbers=1": "Give project_id with numbers.", "numbers=": "Give project_id with numbers.",
		"numbers=1&q=x": "not both", "project_id=1&numbers=1&q=": "not both",
		"ids=1":                            `Unknown field "ids". Use project_id and numbers, or q and project_id.`,
		"project_id=1&numbers=1&ids=1":     `Unknown field "ids"`,
		"q=a&limit=5":                      `Unknown field "limit"`,
		"project_id=1&numbers=1&numbers=2": "only once", "q=a&q=b": "only once",
		"project_id=&numbers=1": "project_id must be", "project_id=audio&numbers=1": "project_id must be",
		"q=a&project_id=": "project_id must be", "q=a&project_id=0": "project_id must be",
		"q=%zz": "encoded", "q=%FF": "UTF-8",
		"project_id=1&numbers=" + strings.Repeat("1,", 100) + "2": "101 issue numbers. The limit is 100",
	} {
		e.get("/api/refs?"+query).refused(400, text)
	}
	for _, numbers := range []string{"", "1,", "1,,2", "0", "-1", "1.0", "x", "1,%202", "01"} {
		e.get("/api/refs?project_id=1&numbers="+numbers).refused(400, "Each of the numbers must be")
	}
	e.get("/api/refs?project_id=99&numbers=1").refused(404, "no project 99")
}

func TestMentionedIn(t *testing.T) {
	e := newEnv(t, testLimit)
	e.issue()
	e.json("POST", "/api/issues", `{"project_id":1,"title":"code","body":"`+"`#1`"+`"}`)
	e.json("POST", "/api/issues", `{"project_id":1,"title":"mention"}`)
	e.json("POST", "/api/issues/3/comments", `{"body":"See #1."}`)
	e.project("core") // Its #1 is another issue.
	e.json("POST", "/api/issues", `{"project_id":2,"title":"first"}`)
	e.json("POST", "/api/issues", `{"project_id":2,"title":"other mention","body":"#1"}`)
	var d issueDetail
	e.get("/api/issues/1").into(200, &d)
	if len(d.MentionedIn) != 1 || d.MentionedIn[0].ID != 3 || d.MentionedIn[0].Number != 3 {
		t.Errorf("got %+v", d.MentionedIn)
	}
	e.get("/api/issues/core/1").into(200, &d)
	if len(d.MentionedIn) != 1 || d.MentionedIn[0].ID != 5 || d.MentionedIn[0].Number != 2 || d.MentionedIn[0].ProjectID != 2 {
		t.Errorf("got %+v", d.MentionedIn)
	}
}
