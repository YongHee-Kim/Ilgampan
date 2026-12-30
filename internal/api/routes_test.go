package api

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"testing"

	"ilgampan/internal/board"
	"ilgampan/internal/db"
)

func TestHealthGivesTheFileLimit(t *testing.T) {
	for _, limit := range []int64{testLimit, 100 << 20} {
		r := newEnv(t, limit).get("/api/health")
		want := fmt.Sprintf(`{"status":"ok","max_file_bytes":%d}`, limit)
		if r.status != 200 || strings.TrimSpace(string(r.body)) != want {
			t.Errorf("got %d %s, want %s", r.status, r.body, want)
		}
	}
}

func TestProjects(t *testing.T) {
	e := newEnv(t, testLimit)
	var p project
	e.json("POST", "/api/projects", `{"slug":"audio","name":"  오디오 엔진 ","repo_tag":"engine"}`).into(201, &p)
	if p.ID != 1 || p.Slug != "audio" || p.Name != "오디오 엔진" || p.RepoTag != "engine" || p.Counts != (counts{}) {
		t.Errorf("got %+v", p)
	}
	e.json("POST", "/api/projects", `{"slug":"audio","name":"Again"}`).refused(409, "already in use")
	e.json("POST", "/api/projects", `{"slug":"Audio!","name":"x"}`).refused(400, "slug")
	e.json("POST", "/api/projects", `{"slug":"x"}`).refused(400, "project name")
	e.json("POST", "/api/projects", `{"slug":"alpha","name":"Alpha"}`).into(201, &p)

	e.json("POST", "/api/issues", `{"project_id":1,"title":"a"}`)
	e.json("POST", "/api/issues", `{"project_id":1,"title":"b"}`)
	e.json("PATCH", "/api/issues/2", `{"status":"in_progress"}`)
	var list []project
	e.get("/api/projects").into(200, &list)
	if len(list) != 2 || list[0].Slug != "alpha" || list[1].Counts != (counts{Open: 1, InProgress: 1}) {
		t.Errorf("got %+v", list)
	}

	e.uploaded(file("a.png", "x"))
	if r := e.send("DELETE", "/api/projects/1", nil); r.status != 204 || len(r.body) != 0 {
		t.Errorf("got %d %q", r.status, r.body)
	}
	e.wantNoFiles()
	e.send("DELETE", "/api/projects/1", nil).refused(404, "no project 1")
	e.get("/api/issues/1").refused(404, "no issue #1")
	e.get("/api/media/1").refused(404, "no attachment 1")
}

func TestIssues(t *testing.T) {
	e := newEnv(t, testLimit)
	e.project("audio")
	e.project("core")
	e.labels(1, "dsp", "음향")
	var d issueDetail
	e.json("POST", "/api/issues", `{"project_id":1,"title":"피아노 울림","body":"**여운**이 짧다","labels":[" DSP ","dsp","음향"],"repo_ref":"engine@main"}`).into(201, &d)
	if d.ProjectSlug != "audio" || d.Author != "human" || d.AgentName != "" || d.Status != "open" || d.Title != "피아노 울림" ||
		d.Body != "**여운**이 짧다" || !slices.Equal(d.Labels, []issueLabel{{"dsp", "#123456", ""}, {"음향", "#123456", ""}}) || d.RepoRef != "engine@main" || d.WaitingOn != "agent" {
		t.Errorf("got %+v", d)
	}
	e.json("POST", "/api/issues", `{"project_id":2,"title":"Alpha 100% done"}`).into(201, &d)
	e.json("PATCH", "/api/issues/2", `{"status":"closed"}`).into(200, &d)

	e.json("PATCH", "/api/issues/2", `{"assignee":"human"}`).into(200, &d)

	for query, want := range map[string][]int64{
		"":                                 {2, 1},
		"?project_id=1":                    {1},
		"?project_id=99":                   {},
		"?status=closed":                   {2},
		"?status=":                         {2, 1},
		"?label=DSP":                       {1},
		"?label=%EC%9D%8C%ED%96%A5":        {1}, // 음향
		"?q=%EC%97%AC%EC%9A%B4":            {1}, // 여운, in the body
		"?q=100%25":                        {2},
		"?q=nothing":                       {},
		"?assignee=agent":                  {1},
		"?assignee=human":                  {2},
		"?assignee=":                       {2, 1},
		"?assignee=human&project_id=1":     {},
		"?project_id=1&status=open&q=":     {1},
		"?project_id=2&status=open&label=": {},
	} {
		var list []issueSummary
		e.get("/api/issues"+query).into(200, &list)
		ids := []int64{}
		for _, i := range list {
			ids = append(ids, i.ID)
		}
		slices.Sort(ids) // Both may be from the same second. The board's tests check the order.
		slices.Sort(want)
		if !slices.Equal(ids, want) {
			t.Errorf("%q: got %v, want %v", query, ids, want)
		}
	}
	for query, text := range map[string]string{
		"?project_id=0": "project_id", "?project_id=": "project_id", "?project_id=-1": "project_id", "?project_id=1.0": "project_id",
		"?project_id=x": "project_id", "?project_id=%2B1": "project_id", "?project_id=99999999999999999999": "project_id",
		"?status=done": "status", "?assignee=gpt": "assignee", "?assignee=human&assignee=agent": "only once",
		"?state=open": "label, assignee or q", "?status=open&status=closed": "only once",
		"?q=%zz": "encoded", "?q=%FF": "UTF-8",
	} {
		e.get("/api/issues"+query).refused(400, text)
	}

	e.json("POST", "/api/issues", `{"title":"x"}`).refused(400, "project_id must be")
	e.json("POST", "/api/issues", `{"project_id":0,"title":"x"}`).refused(400, "project_id must be")
	e.json("POST", "/api/issues", `{"project_id":99,"title":"x"}`).refused(404, "no project 99")
	e.json("POST", "/api/issues", `{"project_id":1,"title":"  "}`).refused(400, "title")
	e.json("POST", "/api/issues", `{"project_id":2,"title":"x","labels":["dsp"]}`).refused(400, "Use: accessibility, bug,")
	e.json("POST", "/api/issues", `{"project_id":1,"title":"x","assignee":"gpt"}`).refused(400, "assignee")
	e.json("POST", "/api/issues", `{"project_id":1,"title":"x","assignee":null}`).refused(400, "null")
}

func TestIssuesByNumber(t *testing.T) {
	e := newEnv(t, testLimit)
	e.project("audio")
	e.project("core")
	e.json("POST", "/api/issues", `{"project_id":1,"title":"audio 1"}`)
	e.json("POST", "/api/issues", `{"project_id":2,"title":"core 1","body":"b"}`)
	e.json("POST", "/api/issues", `{"project_id":2,"title":"core 2"}`)
	e.json("POST", "/api/issues/2/comments", `{"body":"x"}`)
	for path, want := range map[string]struct {
		id, number int64
		title      string
	}{
		"audio/1": {1, 1, "audio 1"}, "core/1": {2, 1, "core 1"}, "core/2": {3, 2, "core 2"},
	} {
		var d, byID issueDetail
		r := e.get("/api/issues/" + path)
		r.into(200, &d)
		slug, _, _ := strings.Cut(path, "/")
		if d.ID != want.id || d.Number != want.number || d.Title != want.title || d.ProjectSlug != slug {
			t.Errorf("%s: got %+v", path, d)
		}
		same := e.get("/api/issues/" + itoa(want.id))
		if same.into(200, &byID); !bytes.Equal(r.body, same.body) {
			t.Errorf("%s: got %s, but by id %s", path, r.body, same.body)
		}
	}
	var list []issueSummary
	e.get("/api/issues?project_id=2").into(200, &list)
	numbers := each(list, func(i issueSummary) int64 { return i.Number })
	if slices.Sort(numbers); !slices.Equal(numbers, []int64{1, 2}) {
		t.Errorf("the list has the numbers %v", numbers)
	}

	for _, number := range []string{"0", "-1", "abc", "1.0", "+1", "01", "99999999999999999999", "%20"} {
		e.get("/api/issues/audio/"+number).refused(400, "The issue number must be a positive whole number")
	}
	e.get("/api/issues/nope/1").refused(404, "Use one of: audio, core")
	e.get("/api/issues/1/1").refused(404, "Use one of: audio, core") // A slug, not an id
	e.get("/api/issues/audio/2").refused(404, `no issue #2 in project "audio"`)
}

func TestNewIssuesAreAssignedToAnAgentByDefault(t *testing.T) {
	e := newEnv(t, testLimit)
	e.project("audio")
	for rest, want := range map[string]db.Assignee{
		``: "agent", `,"assignee":""`: "", `,"assignee":"human"`: "human", `,"assignee":"agent"`: "agent",
	} {
		issue := `{"project_id":1,"title":"x"` + rest + `}`
		for how, r := range map[string]reply{
			"JSON": e.json("POST", "/api/issues", issue), "form": e.newIssueForm(field("issue", issue)),
		} {
			var d issueDetail
			if r.into(201, &d); d.Assignee != want {
				t.Errorf("%s %s: assigned to %q, want %q", how, issue, d.Assignee, want)
			}
		}
	}
}

func TestPatchTellsMissingFromEmpty(t *testing.T) {
	e := newEnv(t, testLimit)
	e.project("audio")
	e.labels(1, "a", "b")
	e.json("POST", "/api/issues", `{"project_id":1,"title":"제목","body":"내용","labels":["a","b"],"repo_ref":"r"}`)
	var d issueDetail
	e.json("PATCH", "/api/issues/1", `{"title":"새 제목"}`).into(200, &d)
	if d.Title != "새 제목" || d.Body != "내용" || len(d.Labels) != 2 || d.RepoRef != "r" || d.Status != "open" || d.Assignee != "agent" {
		t.Errorf("missing fields changed: %+v", d)
	}
	e.json("PATCH", "/api/issues/1", `{"body":"","labels":[],"repo_ref":"","assignee":""}`).into(200, &d)
	if d.Title != "새 제목" || d.Body != "" || len(d.Labels) != 0 || d.RepoRef != "" || d.Assignee != "" {
		t.Errorf("empty fields were ignored: %+v", d)
	}
	for body, text := range map[string]string{
		`{}`: "nothing to change", `{"title":""}`: "title", `{"status":""}`: "status", `{"status":"done"}`: "status",
		`{"status":"review"}`: "Only an agent", `{"title":null}`: "null", `{"labels":null}`: "null", `{"labels":[null]}`: "null",
		`{"author":"agent"}`: `unknown field "author"`, `{"assignee":"gpt"}`: "assignee", `{"assignee":null}`: "null",
		`{"labels":["c"]}`: `no label "c"`, `{"attachment_ids":[]}`: "nothing to change", `{"expected_body":""}`: "nothing to change",
	} {
		e.json("PATCH", "/api/issues/1", body).refused(400, text)
	}
	e.json("PATCH", "/api/issues/99", `{"title":"x"}`).refused(404, "no issue #99")
}

func TestDraftsAreClaimedByAComment(t *testing.T) {
	e := newEnv(t, testLimit)
	e.issue()
	draft := e.uploaded(field("draft", "1"), field("set", "표시"), field("version", "나중"), file("화면 캡처.png", "png"))
	if draft.CommentID != nil || draft.Filename != "화면 캡처.png" || draft.Set != "표시" || draft.Version != "나중" {
		t.Errorf("got %+v", draft)
	}
	var d issueDetail
	e.get("/api/issues/1").into(200, &d)
	if len(d.Attachments) != 0 || d.AttachmentCount != 0 {
		t.Errorf("a draft is visible: %+v", d)
	}
	if r := e.get(draft.URL); r.status != 200 || string(r.body) != "png" {
		t.Errorf("the draft's preview: %d %q", r.status, r.body)
	}

	body := fmt.Sprintf(`{"body":"","attachment_ids":[%d]}`, draft.ID)
	var c comment
	e.json("POST", "/api/issues/1/comments", body).into(201, &c)
	if c.Kind != "note" || c.Author != "human" || c.Body != "" {
		t.Errorf("got %+v", c)
	}
	e.get("/api/issues/1").into(200, &d)
	if len(d.Attachments) != 1 || *d.Attachments[0].CommentID != c.ID || d.CommentCount != 1 {
		t.Errorf("got %+v", d)
	}

	e.json("POST", "/api/issues/1/comments", body).refused(400, "isn't a draft")
	e.json("POST", "/api/issues/1/comments", `{"body":" "}`).refused(400, "Write something")
	e.json("POST", "/api/issues/1/comments", `{"body":"x","attachment_ids":[0]}`).refused(400, "isn't a draft")
	e.json("POST", "/api/issues/99/comments", `{"body":"x"}`).refused(404, "no issue #99")
	one := e.uploaded(field("draft", "1"), field("set", "s"), field("version", "v"), file("1.png", "1"))
	two := e.uploaded(field("draft", "1"), field("set", "s"), field("version", "v"), file("2.png", "2"))
	e.json("POST", "/api/issues/1/comments", fmt.Sprintf(`{"body":"x","attachment_ids":[%d,%d]}`, one.ID, two.ID)).refused(400, "same set and version")
}

func TestVerdict(t *testing.T) {
	e := newEnv(t, testLimit)
	e.issue()
	const path = "/api/issues/1/verdict"
	old := e.review(1, board.AgentReview{}).Comment.ID
	latest := e.review(1, board.AgentReview{Checklist: []board.Criterion{{Text: "하나"}, {Text: "둘"}}}).Comment

	send := func(review int64, rest string) reply {
		t.Helper()
		return e.json("POST", path, fmt.Sprintf(`{"review_id":%d,%s}`, review, rest))
	}
	send(old, `"verdict":"green","body":""`).refused(409, "latest review")
	send(latest.ID, `"verdict":"red","body":" "`).refused(400, "what needs to change")
	send(latest.ID, `"verdict":"amber","body":"","items":[{"id":1,"mark":"fail","note":""}]`).refused(400, "what needs to change")
	send(latest.ID, `"verdict":"","body":"x"`).refused(400, "green, amber or red")
	send(latest.ID, `"verdict":"red","body":"x","items":[{"id":99,"mark":"pass","note":""}]`).refused(400, "item 99")
	send(latest.ID, `"verdict":"red","body":"x","items":[{"id":1,"mark":"maybe","note":""}]`).refused(400, "mark")
	send(latest.ID, `"verdict":"red","body":"x","attachment_ids":[99]`).refused(400, "draft")
	send(0, `"verdict":"green","body":""`).refused(400, "review_id")
	e.json("POST", path, `{"verdict":"green","body":""}`).refused(400, "review_id")
	e.json("POST", "/api/issues/99/verdict", `{"review_id":1,"verdict":"green","body":""}`).refused(404, "no issue #99")

	draft := e.uploaded(field("draft", "1"), file("표시.png", "x"))
	var d issueDetail
	send(latest.ID, fmt.Sprintf(`"verdict":"red","body":"","items":[{"id":%d,"mark":"fail","note":"[109@0:12.4] 두 소리"}],"attachment_ids":[%d]`,
		latest.Checklist[1].ID, draft.ID)).into(200, &d)
	last := d.Comments[len(d.Comments)-1]
	items := d.Comments[1].Checklist
	if d.Status != "in_progress" || d.LatestVerdict != "red" || d.WaitingOn != "agent" || last.Kind != "feedback" ||
		last.Verdict != "red" || *last.ReviewID != latest.ID || *d.Attachments[0].CommentID != last.ID ||
		items[0].Mark != "" || items[1].Mark != "fail" || items[1].Note != "[109@0:12.4] 두 소리" {
		t.Errorf("got %+v", d)
	}
	send(latest.ID, `"verdict":"green","body":""`).refused(409, "no longer in review")

	for verdict, want := range map[string]db.Status{"amber": "in_progress", "green": "closed"} {
		id := e.review(1, board.AgentReview{}).Comment.ID
		send(id, `"verdict":"`+verdict+`","body":"좋아요"`).into(200, &d)
		if d.Status != want {
			t.Errorf("%s: status %s", verdict, d.Status)
		}
	}
}

func TestStrictJSON(t *testing.T) {
	e := newEnv(t, testLimit)
	e.issue()
	const path = "/api/projects"
	for body, text := range map[string]string{
		``: "valid JSON", `{`: "valid JSON", `{"slug":"a","name":"a"} x`: "valid JSON", `{"slug":"a","name":"a"}{}`: "valid JSON",
		`{'slug':'a'}`: "valid JSON", `[]`: "JSON object", `"text"`: "JSON object", `null`: "null",
		`{"slug":1}`: `"slug" has the wrong type`, `{"slug":["a"]}`: `"slug" has the wrong type`,
		`{"slug":"a","name":"a","id":5}`: `unknown field "id"`, `{"slug":"a","name":null}`: "null",
		"{\"slug\":\"a\",\"name\":\"\xb0\xa1\"}": "UTF-8", // Korean in the old Windows encoding.
	} {
		e.json("POST", path, body).refused(400, text)
	}
	e.json("POST", "/api/issues", `{"project_id":1.5,"title":"x"}`).refused(400, `"project_id" has the wrong type`)
	e.json("POST", "/api/issues", `{"project_id":"1","title":"x"}`).refused(400, `"project_id" has the wrong type`)
	e.json("POST", "/api/issues/1/verdict", `{"review_id":1,"verdict":"green","body":"","items":[{"id":1,"set":"x"}]}`).refused(400, `unknown field "set"`)
	e.json("POST", "/api/issues/1/comments", `{"body":"x","attachment_ids":["1"]}`).refused(400, "wrong type")

	const good = `{"slug":"ok","name":"ok"}`
	for _, contentType := range []string{"", "text/plain", "application/x-www-form-urlencoded", "application/json-patch+json", "nonsense;;"} {
		e.send("POST", path, strings.NewReader(good), "Content-Type", contentType).refused(400, "application/json")
	}
	if r := e.send("POST", path, strings.NewReader(good), "Content-Type", "application/json; charset=utf-8"); r.status != 201 {
		t.Errorf("with a charset: %d %s", r.status, r.body)
	}
	e.json("POST", path, `{"slug":"big","name":"`+strings.Repeat("가", maxJSONBytes/3+1)+`"}`).refused(413, "limit of 8 MB")
	// The board's own limit answers before the size of the request matters.
	e.json("POST", "/api/issues/1/comments", `{"body":"`+strings.Repeat("가", 100_001)+`"}`).refused(400, "100001 characters")
}

func TestAddresses(t *testing.T) {
	e := newEnv(t, testLimit)
	e.issue()
	for _, id := range []string{"0", "-1", "abc", "1.0", "+1", "01", "99999999999999999999", "%20"} {
		e.get("/api/issues/"+id).refused(400, "positive whole number")
		e.get("/api/media/"+id).refused(400, "positive whole number")
		e.json("PATCH", "/api/issues/"+id, `{"title":"x"}`).refused(400, "positive whole number")
		e.json("POST", "/api/issues/"+id+"/comments", `{"body":"x"}`).refused(400, "positive whole number")
		e.json("POST", "/api/issues/"+id+"/verdict", `{}`).refused(400, "positive whole number")
		e.json("PATCH", "/api/comments/"+id, `{"body":"x"}`).refused(400, "positive whole number")
		e.json("PATCH", "/api/projects/"+id, `{"name":"x"}`).refused(400, "positive whole number")
		e.json("PATCH", "/api/labels/"+id, `{"name":"x"}`).refused(400, "positive whole number")
		e.json("POST", "/api/projects/"+id+"/labels", `{"name":"x","colour":"#000000"}`).refused(400, "positive whole number")
		e.get("/api/projects/"+id+"/labels").refused(400, "positive whole number")
		for _, path := range []string{"/api/projects/", "/api/issues/", "/api/labels/"} {
			e.send("DELETE", path+id, nil).refused(400, "positive whole number")
		}
		e.upload(id, file("a.png", "x")).refused(400, "positive whole number")
	}
	for _, tc := range [][2]string{
		{"PUT", "/api/issues/1"}, {"DELETE", "/api/comments/1"}, {"GET", "/api/labels/1"}, {"POST", "/api/refs"}, {"DELETE", "/api/projects"}, {"GET", "/api/projects/1"},
		{"POST", "/api/media/1"}, {"GET", "/api/issues/"}, {"GET", "/api/issues/audio/1/nope"},
		{"PATCH", "/api/issues/audio/1"}, {"DELETE", "/api/issues/audio/1"}, {"POST", "/api/issues/1/nope"},
	} {
		e.send(tc[0], tc[1], nil).refused(404, "Nothing here")
	}
	e.send("POST", "/api/projects", strings.NewReader(`{"slug":"x","name":"x"}`),
		"Content-Type", "application/json", "Origin", "https://evil.example").refused(403, "other websites")
}

func TestFaultsAreLoggedButNotShown(t *testing.T) {
	e := newEnv(t, testLimit)
	e.issue()
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	e.db.Close()
	r := e.get("/api/issues/1")
	r.refused(500, "Something went wrong in the board")
	if strings.Contains(string(r.body), "sql") {
		t.Errorf("the answer has details: %s", r.body)
	}
	if got := logged.String(); !strings.Contains(got, "GET /api/issues/1: ") || !strings.Contains(got, "sql") {
		t.Errorf("the log has %q", got)
	}
}
