package board

import (
	"slices"
	"strings"
	"testing"

	"ilgampan/internal/db"
	"ilgampan/internal/events"
)

// wantUnknownIssues checks what an agent hears about a wrong project or number.
// It adds a project with more issues than audio has, to find mixed up numbers.
func (e *env) wantUnknownIssues(call func(project string, number int64) error) {
	e.t.Helper()
	core := e.project("core")
	for range 3 {
		must[IssueDetail](e.t)(e.CreateIssue(e.t.Context(), NewIssue{ProjectID: core.ID, Title: "x"}))
	}
	e.events()
	wantErr(e.t, call("nope", 1), KindNotFound, "Use one of: audio, core.")
	wantErr(e.t, call("", 1), KindNotFound, "Use one of: audio, core.")
	for _, number := range []int64{3, 0, -1} { // 3 is a number in core, and an id.
		wantErr(e.t, call(" audio ", number), KindNotFound, `in project "audio".`)
	}
	wantErr(e.t, call("audio", 3), KindNotFound, `There is no issue #3 in project "audio".`)
}

func TestIssueByNumber(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	e.issue()
	e.wantUnknownIssues(func(project string, number int64) error {
		_, err := e.IssueByNumber(ctx, project, number, CommentRange{})
		return err
	})
	e.note(3)
	e.note(3)
	d := must[IssueDetail](t)(e.IssueByNumber(ctx, " core ", 2, CommentRange{Latest: 1}))
	if d.ID != 3 || d.Number != 2 || d.ProjectSlug != "core" || len(d.Comments) != 1 || d.Omitted != 1 || d.MediaDir != e.get(3).MediaDir {
		t.Errorf("unexpected issue: %+v", d)
	}
	_, err := e.IssueByNumber(ctx, "core", 2, CommentRange{Latest: -1})
	wantErr(t, err, KindInvalid, "negative")
}

// Agents name an issue by project and number, and must never reach the issue
// that has the number as its id.
func TestAgentsWriteByNumber(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	audio, core := e.project("audio"), e.project("core")
	for _, p := range []db.Project{audio, audio, core, core} {
		must[IssueDetail](t)(e.CreateIssue(ctx, NewIssue{ProjectID: p.ID, Title: "x"}))
	}
	p := must[Posted](t)(e.AgentPostReview(ctx, "core", 2, AgentReview{Attachments: []LocalFile{{Path: e.file("a.wav", 5)}}}))
	if p.Issue.ID != 4 || p.Issue.Number != 2 || p.Comment.IssueID != 4 {
		t.Errorf("unexpected review: %+v", p)
	}
	e.wantTree("core", "core/2", "core/2/1.wav") // Folders are named after project slug and issue number.
	p = must[Posted](t)(e.AgentReply(ctx, " core ", 1, AgentReply{Body: "x", Status: db.StatusInProgress}))
	if p.Issue.ID != 3 || p.Issue.Number != 1 || p.Comment.IssueID != 3 {
		t.Errorf("unexpected reply: %+v", p)
	}
	for _, id := range []int64{1, 2} {
		if d := e.get(id); d.CommentCount != 0 || d.Status != db.StatusOpen {
			t.Errorf("issue %d was changed: %+v", id, d)
		}
	}
}

func TestMentionsStayInTheProject(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	audio, core := e.project("audio"), e.project("core")
	add := func(p db.Project, body string) int64 {
		return must[IssueDetail](t)(e.CreateIssue(ctx, NewIssue{ProjectID: p.ID, Title: "x", Body: body})).ID
	}
	a1, c1 := add(audio, ""), add(core, "")
	c2 := add(core, "See #1")
	c3 := add(core, "")
	must[db.Comment](t)(e.AddNote(ctx, c3, NewNote{Body: "Like #1"}))
	if got := e.get(a1).MentionedIn; len(got) != 0 {
		t.Errorf("audio #1 is mentioned in %v", idsOf(got))
	}
	if got := idsOf(e.get(c1).MentionedIn); !slices.Equal(got, []int64{c2, c3}) {
		t.Errorf("core #1 is mentioned in %v", got)
	}
	a2 := add(audio, "See #1 and #3")
	if got := idsOf(e.get(a1).MentionedIn); !slices.Equal(got, []int64{a2}) {
		t.Errorf("audio #1 is mentioned in %v", got)
	}
	if got := e.get(c3).MentionedIn; len(got) != 0 {
		t.Errorf("core #3 is mentioned in %v", idsOf(got))
	}
}

func TestEventsNameTheIssue(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	e.issue()
	core := e.project("core")
	e.events()
	id := must[IssueDetail](t)(e.CreateIssue(ctx, NewIssue{ProjectID: core.ID, Title: "x"})).ID
	e.note(id)
	must[Attachment](t)(e.Upload(ctx, id, Upload{Filename: "a.png"}, strings.NewReader("x")))
	if err := e.DeleteIssue(ctx, id); err != nil {
		t.Fatal(err)
	}
	for _, want := range []events.Event{
		{Name: events.IssueChanged}, {Name: events.CommentCreated, Kind: "note"}, {Name: events.AttachmentCreated}, {Name: events.IssueDeleted},
	} {
		want.ProjectID, want.ProjectSlug, want.IssueID, want.IssueNumber = core.ID, "core", id, 1
		if got := <-e.sub.C; got != want {
			t.Errorf("got %+v, want %+v", got, want)
		}
	}
}
