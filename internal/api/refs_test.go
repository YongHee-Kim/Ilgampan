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
	e.json("POST", "/api/issues", `{"project_id":2,"title":"피아노 건반","body":"#1과 `+"`#3`"+`"}`)
	e.json("POST", "/api/issues", `{"project_id":2,"title":"Version 1"}`)

	for query, want := range map[string][]int64{
		"ids=1":                                 {1},
		"ids=3,1,3":                             {3, 1},
		"ids=99,2":                              {2},
		"ids=99":                                {},
		"q=1":                                   {1, 3}, // The number, then the title
		"q=99":                                  {},
		"q=":                                    {3, 2, 1},
		"q=%ED%94%BC%EC%95%84":                  {2, 1}, // 피아
		"q=%ED%94%BC%EC%95%84&project_id=1":     {1, 2},
		"q=%ED%94%BC%EC%95%84&project_id=2":     {2, 1},
		"ids=" + strings.Repeat("1,", 99) + "2": {1, 2},
	} {
		var refs []issueRef
		e.get("/api/refs?"+query).into(200, &refs)
		if ids := each(refs, func(r issueRef) int64 { return r.ID }); !slices.Equal(ids, want) {
			t.Errorf("%s: got %v, want %v", query, ids, want)
		}
	}
	var refs []issueRef
	e.get("/api/refs?ids=1").into(200, &refs)
	if r := refs[0]; r.Title != "피아노 울림" || r.Status != "open" || r.ProjectSlug != "audio" || r.Author != "human" ||
		r.AgentName != "" || r.Excerpt != "여운이 짧다" || !slices.Equal(labelNames(r.Labels), []string{"bug"}) {
		t.Errorf("got %+v", r)
	}

	for query, text := range map[string]string{
		"": "Give ids or q", "project_id=1": "Give ids or q",
		"ids=": "ids must be", "ids=1,": "ids must be", "ids=1,,2": "ids must be", "ids=0": "ids must be", "ids=-1": "ids must be",
		"ids=1.0": "ids must be", "ids=x": "ids must be", "ids=1,%202": "ids must be", "ids=01": "ids must be",
		"ids=1&q=x": "not both", "ids=1&q=": "not both", "ids=1&project_id=1": "not both",
		"ids=1&ids=2": "only once", "q=a&q=b": "only once", "q=a&limit=5": `Unknown field "limit"`,
		"q=a&project_id=": "project_id must be", "q=a&project_id=0": "project_id must be",
		"q=%zz": "encoded", "q=%FF": "UTF-8", "ids=" + strings.Repeat("1,", 100) + "2": "limit is 100",
	} {
		e.get("/api/refs?"+query).refused(400, text)
	}
}

func TestMentionedIn(t *testing.T) {
	e := newEnv(t, testLimit)
	e.issue()
	e.json("POST", "/api/issues", `{"project_id":1,"title":"code","body":"`+"`#1`"+`"}`)
	e.json("POST", "/api/issues", `{"project_id":1,"title":"mention"}`)
	e.json("POST", "/api/issues/3/comments", `{"body":"See #1."}`)
	var d issueDetail
	e.get("/api/issues/1").into(200, &d)
	if len(d.MentionedIn) != 1 || d.MentionedIn[0].ID != 3 {
		t.Errorf("got %+v", d.MentionedIn)
	}
}
