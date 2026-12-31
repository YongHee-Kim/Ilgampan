package api

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"ilgampan/internal/board"
)

func itoa(id int64) string { return strconv.FormatInt(id, 10) }

func TestNewIssueWithFiles(t *testing.T) {
	e := newEnv(t, testLimit)
	e.project("audio")
	var d issueDetail
	e.newIssueForm(
		field("issue", `{"project_id":1,"title":"화면","body":"![b](upload:2) ![a](upload:1) `+"`upload:1`"+`","labels":["bug"],"repo_ref":"r"}`),
		file("가.png", "first"), file("나.png", "second"), file("empty.txt", ""),
	).into(201, &d)
	if d.Body != "![b](/api/media/2) ![a](/api/media/1) `upload:1`" || d.Title != "화면" || d.RepoRef != "r" || len(d.Labels) != 1 ||
		d.AttachmentCount != 3 || len(d.Attachments) != 3 || len(d.Events) != 0 {
		t.Fatalf("got %+v", d)
	}
	for i, want := range []string{"first", "second", ""} {
		a := d.Attachments[i]
		if r := e.get(a.URL); string(r.body) != want || a.CommentID != nil {
			t.Errorf("file %d: %+v has %q", i+1, a, r.body)
		}
	}
	if first := d.Attachments[0]; first.Filename != "가.png" {
		t.Errorf("got %+v", first)
	}

	e.newIssueForm(field("issue", `{"project_id":1,"title":"No files"}`)).into(201, &d)
	if d.ID != 2 || d.Number != 2 || len(d.Attachments) != 0 {
		t.Errorf("got %+v", d)
	}
}

func TestBadIssueFormsLeaveNothing(t *testing.T) {
	e := newEnv(t, testLimit)
	e.project("audio")
	const good = `{"project_id":1,"title":"x"}`
	issue, picture := field("issue", good), file("a.png", "x")
	for name, tc := range map[string]struct {
		body   string
		status int
		text   string
	}{
		"no fields":          {form(), 400, `in the field "issue"`},
		"file first":         {form(picture, issue), 400, `"issue" must come first`},
		"other field first":  {form(field("title", "x"), issue), 400, `"issue" must come first`},
		"issue twice":        {form(issue, issue), 400, `"issue" is there twice`},
		"issue after a file": {form(issue, picture, issue), 400, `"issue" is there twice`},
		"unknown field":      {form(issue, field("draft", "1"), picture), 400, `Unknown field "draft"`},
		"field after a file": {form(issue, picture, field("set", "x")), 400, `Unknown field "set"`},
		"file without name":  {form(issue, picture, file("", "x")), 400, "must be a file with a name"},
		"file as text":       {form(issue, field("file", "x")), 400, "must be a file with a name"},
		"empty JSON":         {form(field("issue", ""), picture), 400, "valid JSON"},
		"bad JSON":           {form(field("issue", "{"), picture), 400, "valid JSON"},
		"bad text":           {form(field("issue", "{\"title\":\"\xff\"}")), 400, "UTF-8"},
		"null":               {form(field("issue", `{"project_id":1,"title":"x","body":null}`)), 400, "null"},
		"not an object":      {form(field("issue", `[]`)), 400, "JSON object"},
		"unknown JSON field": {form(field("issue", `{"project_id":1,"title":"x","status":"open"}`)), 400, `unknown field "status"`},
		"long JSON":          {form(field("issue", `{"title":"`+strings.Repeat("x", maxJSONBytes)+`"}`)), 413, "limit of 8 MB"},
		"no project":         {form(field("issue", `{"title":"x"}`), picture), 400, "project_id must be"},
		"unknown project":    {form(field("issue", `{"project_id":99,"title":"x"}`), picture), 404, "no project 99"},
		"unknown label":      {form(field("issue", `{"project_id":1,"title":"x","labels":["no"]}`), picture), 400, `no label "no"`},
		"upload:2 of 1":      {form(field("issue", `{"project_id":1,"title":"x","body":"![](upload:2)"}`), picture), 400, "upload:2"},
		"upload:0":           {form(field("issue", `{"project_id":1,"title":"x","body":"![](upload:0)"}`), picture), 400, "upload:0"},
		"large second file":  {form(issue, picture, file("b.png", strings.Repeat("x", testLimit+1))), 413, "limit of 1000 bytes"},
		"no end":             {strings.TrimSuffix(form(issue, picture), "--"+boundary+"--\r\n"), 400, "stopped before the whole file"},
		"no end of issue":    {strings.TrimSuffix(form(issue), "--"+boundary+"--\r\n"), 400, "stopped before all of it"},
		"not a form":         {good, 400, "valid form"},
		"empty":              {"", 400, "valid form"},
	} {
		t.Run(name, func(t *testing.T) {
			r := e.send("POST", "/api/issues", strings.NewReader(tc.body), "Content-Type", formType)
			r.t = t
			r.refused(tc.status, tc.text)
			e.wantNoFiles()
		})
	}
	e.send("POST", "/api/issues", strings.NewReader(form(issue)), "Content-Type", "multipart/form-data").refused(400, "boundary")
	for _, contentType := range []string{"", "text/plain", "multipart/mixed; boundary=" + boundary} {
		e.send("POST", "/api/issues", strings.NewReader(good), "Content-Type", contentType).refused(400, "application/json")
	}
	var list []issueSummary
	if e.get("/api/issues").into(200, &list); len(list) != 0 {
		t.Errorf("created %+v", list)
	}
}

func TestAbortedIssueFormLeavesNothing(t *testing.T) {
	e := newEnv(t, 1<<30)
	e.project("audio")
	c := e.raw(t, "/api/issues", formType, 100<<20)
	write(t, c, []byte(field("issue", "").header()+`{"project_id":1,"title":"x"}`+"\r\n"+file("끊김.mp4", "").header()))
	write(t, c, zeros)
	eventually(t, "the temporary file", func() bool { return len(e.files()) == 1 })
	c.Close()
	eventually(t, "the end of the request", func() bool { return e.running.Load() == 0 })
	e.wantNoFiles()
	e.get("/api/issues/1").refused(404, "no issue #1")
}

func TestEditIssue(t *testing.T) {
	e := newEnv(t, testLimit)
	e.project("audio")
	e.json("POST", "/api/issues", `{"project_id":1,"title":"x","body":"- [ ] a","assignee":""}`)
	var d issueDetail
	e.json("PATCH", "/api/issues/1", `{"body":"- [x] a","expected_body":"- [ ] a"}`).into(200, &d)
	if d.Body != "- [x] a" {
		t.Errorf("got %+v", d)
	}
	e.json("PATCH", "/api/issues/1", `{"body":"- [ ] b","expected_body":"- [ ] a"}`).refused(409, "has changed")
	e.json("PATCH", "/api/issues/1", `{"body":"- [ ] b","expected_body":""}`).refused(409, "has changed") // Empty isn't missing.

	e.json("PATCH", "/api/issues/1", `{"assignee":"human","title":"y","status":"in_progress","labels":["bug"]}`).into(200, &d)
	got := map[string]string{}
	for _, v := range d.Events {
		got[string(v.Kind)] = v.Old + ">" + v.New
		if v.Author != "human" || v.AgentName != "" {
			t.Errorf("got %+v", v)
		}
	}
	want := map[string]string{"assignee": ">human", "body": "- [ ] a>", "title": "x>y", "status": "open>in_progress", "label_added": ">bug"}
	if d.Assignee != "human" || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("assigned to %q, events %v, want %v", d.Assignee, got, want)
	}

	draft := e.uploaded(field("draft", "1"), file("a.png", "x"))
	claim := fmt.Sprintf(`{"attachment_ids":[%d]}`, draft.ID)
	e.json("PATCH", "/api/issues/1", `{"body":"z","expected_body":"old","attachment_ids":[1]}`).refused(409, "has changed")
	e.json("PATCH", "/api/issues/1", claim).into(200, &d)
	if len(d.Attachments) != 1 || d.Attachments[0].ID != draft.ID || d.Attachments[0].CommentID != nil || d.Body != "- [x] a" {
		t.Errorf("got %+v", d)
	}
	e.json("PATCH", "/api/issues/1", claim).refused(400, "isn't a draft")
}

func TestDeleteIssue(t *testing.T) {
	e := newEnv(t, testLimit)
	e.issue()
	e.uploaded(file("a.png", "x"))
	e.uploaded(field("draft", "1"), file("b.png", "x"))
	e.json("POST", "/api/issues/1/comments", `{"body":"x"}`)
	if r := e.send("DELETE", "/api/issues/1", nil); r.status != 204 || len(r.body) != 0 {
		t.Errorf("got %d %q", r.status, r.body)
	}
	e.wantNoFiles()
	e.get("/api/issues/1").refused(404, "no issue #1")
	e.get("/api/media/1").refused(404, "no attachment 1")
	e.send("DELETE", "/api/issues/1", nil).refused(404, "no issue #1")
	e.get("/api/issues/audio/1").refused(404, `no issue #1 in project "audio"`)

	var d issueDetail
	e.json("POST", "/api/issues", `{"project_id":1,"title":"next"}`).into(201, &d)
	if d.Number != 2 {
		t.Errorf("the number of a deleted issue was used again: got #%d", d.Number)
	}
}

func TestEditComment(t *testing.T) {
	e := newEnv(t, testLimit)
	e.issue()
	var c comment
	e.json("POST", "/api/issues/1/comments", `{"body":"첫 글"}`).into(201, &c)
	if c.EditedAt != "" {
		t.Errorf("a new comment is edited: %+v", c)
	}
	e.json("PATCH", "/api/comments/1", `{"body":"첫 글"}`).into(200, &c)
	if c.EditedAt != "" {
		t.Errorf("the same text counts as an edit: %+v", c)
	}
	draft := e.uploaded(field("draft", "1"), file("a.png", "x"))
	e.json("PATCH", "/api/comments/1", fmt.Sprintf(`{"body":"고친 글","attachment_ids":[%d]}`, draft.ID)).into(200, &c)
	if c.ID != 1 || c.Body != "고친 글" || !utcSeconds.MatchString(c.EditedAt) {
		t.Errorf("got %+v", c)
	}
	var d issueDetail
	e.get("/api/issues/1").into(200, &d)
	if len(d.Attachments) != 1 || *d.Attachments[0].CommentID != 1 || d.Comments[0].Body != "고친 글" || d.Comments[0].EditedAt != c.EditedAt {
		t.Errorf("got %+v", d)
	}

	e.json("POST", "/api/issues/1/comments", `{"body":"x"}`)
	for body, text := range map[string]string{
		`{}`: `"body" is missing`, `{"attachment_ids":[1]}`: `"body" is missing`, `{"body":null}`: "null", `{"body":" "}`: "Write something",
		`{"body":"x","attachment_ids":[1]}`: "isn't a draft", `{"body":"x","verdict":"red"}`: `unknown field "verdict"`,
	} {
		e.json("PATCH", "/api/comments/2", body).refused(400, text)
	}
	review := e.review(1, board.AgentReview{}).Comment.ID
	e.json("PATCH", "/api/comments/"+itoa(review), `{"body":"x"}`).refused(400, "not an agent's")
	e.json("POST", "/api/issues/1/verdict", fmt.Sprintf(`{"review_id":%d,"verdict":"green","body":"좋아요"}`, review)).into(200, &d)
	e.json("PATCH", "/api/comments/"+itoa(d.Comments[len(d.Comments)-1].ID), `{"body":"x"}`).refused(400, "verdict can't be edited")
	e.json("PATCH", "/api/comments/99", `{"body":"x"}`).refused(404, "no comment 99")
}
