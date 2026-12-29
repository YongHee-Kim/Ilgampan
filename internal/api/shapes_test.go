package api

import (
	"encoding/json"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"ilgampan/internal/board"
)

// tsTypes checks JSON against the types that the frontend really uses.
type tsTypes struct {
	unions     map[string][]string          // Type name to the texts it allows
	interfaces map[string]map[string]string // Type name to its fields and their types
}

var (
	tsUnion     = regexp.MustCompile(`(?m)^export type (\w+) = ((?:"\w*"(?: \| )?)+);`)
	tsInterface = regexp.MustCompile(`(?s)export interface (\w+)(?: extends (\w+))? \{\n(.*?)\n\}`)
	tsField     = regexp.MustCompile(`(?m)^  (\w+): (.+);$`)
	tsText      = regexp.MustCompile(`"(\w*)"`)
	utcSeconds  = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ$`)
)

func readTypes(t *testing.T) tsTypes {
	t.Helper()
	source, err := os.ReadFile("../../web/src/lib/types.ts")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(source), "\r\n", "\n")
	ts := tsTypes{map[string][]string{}, map[string]map[string]string{}}
	for _, m := range tsUnion.FindAllStringSubmatch(text, -1) {
		ts.unions[m[1]] = texts(m[2])
	}
	for _, m := range tsInterface.FindAllStringSubmatch(text, -1) {
		fields := maps.Clone(ts.interfaces[m[2]])
		if fields == nil {
			fields = map[string]string{}
		}
		for _, f := range tsField.FindAllStringSubmatch(m[3], -1) {
			fields[f[1]] = f[2]
		}
		ts.interfaces[m[1]] = fields
	}
	return ts
}

func texts(union string) []string {
	var list []string
	for _, m := range tsText.FindAllStringSubmatch(union, -1) {
		list = append(list, m[1])
	}
	return list
}

// check compares a decoded JSON value with a TypeScript type.
func (ts tsTypes) check(t *testing.T, where, tsType string, v any) {
	t.Helper()
	if inner, ok := strings.CutSuffix(tsType, " | null"); ok {
		if v == nil {
			return
		}
		tsType = inner
	}
	ok := false
	if inner, isList := strings.CutSuffix(tsType, "[]"); isList {
		var list []any
		if list, ok = v.([]any); ok {
			for _, item := range list {
				ts.check(t, where+"[]", inner, item)
			}
		}
	} else if fields, isInterface := ts.interfaces[tsType]; isInterface {
		ok = ts.object(t, where, fields, v)
	} else if tsType == "Record<Status, number>" {
		fields := map[string]string{}
		for _, s := range ts.unions["Status"] {
			fields[s] = "number"
		}
		ok = ts.object(t, where, fields, v)
	} else if tsType == "number" {
		n, isNumber := v.(float64)
		ok = isNumber && n == math.Trunc(n)
	} else if tsType == "string" {
		s, isText := v.(string)
		ok = isText && (!strings.HasSuffix(where, "_at") || utcSeconds.MatchString(s))
	} else {
		allowed := ts.unions[tsType]
		if allowed == nil {
			allowed = texts(tsType)
		}
		s, isText := v.(string)
		ok = isText && slices.Contains(allowed, s)
	}
	if !ok {
		t.Errorf("%s is %#v, which isn't a %s", where, v, tsType)
	}
}

func (ts tsTypes) object(t *testing.T, where string, fields map[string]string, v any) bool {
	t.Helper()
	object, ok := v.(map[string]any)
	if !ok {
		return false
	}
	got, want := slices.Sorted(maps.Keys(object)), slices.Sorted(maps.Keys(fields))
	if !slices.Equal(got, want) {
		t.Errorf("%s has the fields %q, want %q", where, got, want)
	}
	for name, value := range object {
		if tsType, ok := fields[name]; ok {
			ts.check(t, where+"."+name, tsType, value)
		}
	}
	return true
}

func TestShapesMatchTheFrontendTypes(t *testing.T) {
	ts := readTypes(t)
	if len(ts.interfaces["IssueDetail"]) != 18 || len(ts.unions["Status"]) != 4 {
		t.Fatalf("types.ts was not understood: %v", ts)
	}
	e := newEnv(t, testLimit)
	check := func(what, tsType string, r reply) {
		t.Helper()
		var v any
		r.into(r.status, &v)
		if r.status >= 300 {
			t.Fatalf("%s: status %d: %s", what, r.status, r.body)
		}
		ts.check(t, what, tsType, v)
	}

	// Nothing exists yet, so these show that empty lists aren't null.
	for path, tsType := range map[string]string{
		"/api/projects": "Project[]", "/api/issues": "IssueSummary[]", "/api/players": "WebPlayer[]",
	} {
		r := e.get(path)
		if strings.TrimSpace(string(r.body)) != "[]" {
			t.Errorf("%s: empty list is %s", path, r.body)
		}
		check(path, tsType, r)
	}

	check("new project", "Project", e.json("POST", "/api/projects", `{"slug":"audio","name":"오디오"}`))
	check("new issue", "IssueDetail", e.json("POST", "/api/issues", `{"project_id":1,"title":"울림"}`))
	check("new comment", "Comment", e.json("POST", "/api/issues/1/comments", `{"body":"확인"}`))
	check("body file", "Attachment", e.upload("1", field("set", "C4"), field("version", "새것"), file("소리.wav", "x")))
	check("draft", "Attachment", e.upload("1", field("draft", "1"), file("그림.png", "x")))
	check("other file", "Attachment", e.upload("1", file("메모", "x")))

	path := filepath.Join(t.TempDir(), "새것.wav")
	if err := os.WriteFile(path, []byte("wav"), 0o644); err != nil {
		t.Fatal(err)
	}
	review := e.review(1, board.AgentReview{
		AgentName:   "claude",
		Attachments: []board.LocalFile{{Path: path, Set: "C4", Version: "새것"}},
		Checklist:   []board.Criterion{{Text: "자연스럽다", Sets: []string{"C4"}}, {Text: "잡음이 없다"}},
	})
	verdict, _ := json.Marshal(map[string]any{
		"review_id": review.Comment.ID, "verdict": "red", "body": "아직 따로 들려요.",
		"items": []map[string]any{{"id": review.Comment.Checklist[0].ID, "mark": "fail", "note": "두 소리"}},
	})
	check("issue in review", "IssueDetail", e.get("/api/issues/1"))
	check("verdict", "IssueDetail", e.json("POST", "/api/issues/1/verdict", string(verdict)))
	check("patch", "IssueDetail", e.json("PATCH", "/api/issues/1", `{"labels":["dsp"]}`))
	check("full issue", "IssueDetail", e.get("/api/issues/1"))
	check("issue list", "IssueSummary[]", e.get("/api/issues"))
	check("project list", "Project[]", e.get("/api/projects"))
}

func TestNilListsAreEmpty(t *testing.T) {
	for _, v := range []any{summaryJSON(board.IssueDetail{}.IssueSummary), detailJSON(board.IssueDetail{}), commentJSON(board.Posted{}.Comment)} {
		b, err := json.Marshal(v)
		if err != nil || regexp.MustCompile(`"(labels|comments|attachments|checklist)":null`).Match(b) {
			t.Errorf("%s, %v", b, err)
		}
	}
}
