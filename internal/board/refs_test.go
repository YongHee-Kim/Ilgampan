package board

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"ilgampan/internal/db"
)

func idsOf(refs []IssueRef) []int64 {
	ids := []int64{}
	for _, r := range refs {
		ids = append(ids, r.ID)
	}
	return ids
}

func TestRefs(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	core, p := e.project("core"), e.project("audio")
	for range 4 { // So that ids and numbers differ
		must[IssueDetail](t)(e.CreateIssue(ctx, NewIssue{ProjectID: core.ID, Title: "Other"}))
	}
	for i := range 3 {
		must[IssueDetail](t)(e.CreateIssue(ctx, NewIssue{
			ProjectID: p.ID, Title: fmt.Sprintf("Echo %d", i+1), Body: "**Too** long\n\n![](/api/media/1)", Labels: []string{"bug"},
		}))
	}
	refs := must[[]IssueRef](t)(e.Refs(ctx, p.ID, []int64{3, 4, 1, 3, 0, -1}))
	if got := idsOf(refs); !slices.Equal(got, []int64{7, 5}) {
		t.Fatalf("got %v", got)
	}
	if r := refs[0]; r.Title != "Echo 3" || r.Number != 3 || r.Excerpt != "Too long" || r.ProjectSlug != "audio" || !slices.Equal(r.LabelNames(), []string{"bug"}) {
		t.Errorf("unexpected card: %+v", r)
	}
	if refs := must[[]IssueRef](t)(e.Refs(ctx, p.ID, nil)); refs == nil || len(refs) != 0 {
		t.Errorf("no numbers: %+v", refs)
	}
	must[[]IssueRef](t)(e.Refs(ctx, p.ID, make([]int64, maxRefIDs)))
	_, err := e.Refs(ctx, p.ID, make([]int64, maxRefIDs+1))
	wantErr(t, err, KindInvalid, "101 issue numbers. The limit is 100")
	_, err = e.Refs(ctx, 99, []int64{1})
	wantErr(t, err, KindNotFound, "no project 99")
}

func TestFindRefs(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	audio, core := e.project("audio"), e.project("core")
	for i := 1; i <= 22; i++ { // Odd ids are 1 to 11 in audio, and even ones in core
		n := NewIssue{ProjectID: audio.ID, Title: "Knock"}
		if i%2 == 0 {
			n.ProjectID = core.ID
		}
		switch i {
		case 3, 4:
			n.Title = "Echo 2"
		case 5:
			n.Title = "100% done"
		}
		must[IssueDetail](t)(e.CreateIssue(ctx, n))
		e.events()
	}
	for _, c := range []struct {
		q       string
		project int64
		want    []int64
	}{
		{"2", 0, []int64{3, 4}},                    // Both match by number, so not again by title
		{"1", 0, []int64{1, 2, 19, 20, 21, 22, 5}}, // Numbers, then titles from the newest
		{"1", core.ID, []int64{2, 20, 22}},
		{"1", audio.ID, []int64{1, 19, 21, 5}},
		{"22", 0, []int64{}}, // An id, but not a number
		{" ECHO  2 ", 0, []int64{4, 3}},
		{"%", 0, []int64{5}},
		{"_", 0, []int64{}},
		{"knock", 0, []int64{22, 21, 20, 19, 18, 17, 16, 15}}, // Only maxFoundRefs
		{"", audio.ID, []int64{21, 19, 17, 15, 13, 11, 9, 7}},
		{"99", 0, []int64{}},
	} {
		if got := idsOf(must[[]IssueRef](t)(e.FindRefs(ctx, c.q, c.project))); !slices.Equal(got, c.want) {
			t.Errorf("%q in %d: got %v, want %v", c.q, c.project, got, c.want)
		}
	}
	_, err := e.FindRefs(ctx, strings.Repeat("a", maxQuery+1), 0)
	wantErr(t, err, KindInvalid, "search text has")
}

func TestMentionedIn(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	id := e.issue().ID
	add := func(body string) int64 {
		return must[IssueDetail](t)(e.CreateIssue(ctx, NewIssue{ProjectID: e.get(id).ProjectID, Title: "x", Body: body})).ID
	}
	say := func(issue int64, body string) db.Comment {
		return must[db.Comment](t)(e.AddNote(ctx, issue, NewNote{Body: body}))
	}
	want := func(ids ...int64) {
		t.Helper()
		if got := e.get(id).MentionedIn; got == nil || !slices.Equal(idsOf(got), ids) {
			t.Errorf("mentioned in %v, want %v", idsOf(got), ids)
		}
	}
	say(id, "This is #1") // An issue doesn't mention itself.
	want()

	inComment, inBody := add(""), add("After #1, see also #1.")
	add("Not `#1`, #12, #1.5 or [this #1](https://a.b)\n\n    #1")
	c := say(inComment, "Same as #1")
	say(inComment, "Again: #1")
	must[Posted](t)(e.postReply(ctx, inBody, AgentReply{Body: "#1"}))
	want(inComment, inBody)
	byAgent := add("")
	must[Posted](t)(e.postReview(ctx, byAgent, AgentReview{Summary: "- [x] #1"}))
	want(inComment, inBody, byAgent)
	if got := e.get(id).MentionedIn[1]; got.Excerpt != "After #1, see also #1." || got.Title != "x" {
		t.Errorf("unexpected card: %+v", got)
	}

	// It follows edits and deleted issues.
	must[db.Comment](t)(e.EditNote(ctx, c.ID, NewNote{Body: "Nothing"}))
	want(inComment, inBody, byAgent)
	must[db.Comment](t)(e.EditNote(ctx, c.ID+1, NewNote{Body: "Nothing"}))
	want(inBody, byAgent)
	if err := e.DeleteIssue(ctx, inBody); err != nil {
		t.Fatal(err)
	}
	want(byAgent)

	// Agents read a part of the comments, and this isn't for them.
	if d := must[IssueDetail](t)(e.Issue(ctx, id, CommentRange{Latest: AgentCommentLimit})); d.MentionedIn != nil || d.Events != nil {
		t.Errorf("mentioned in %+v, history %+v", d.MentionedIn, d.Events)
	}
}
