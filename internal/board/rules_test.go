package board

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"ilgampan/internal/db"
	"ilgampan/internal/events"
)

func TestProjects(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	p := must[db.Project](t)(e.CreateProject(ctx, db.NewProject{Slug: " audio-2 ", Name: "  The \n sound ", RepoTag: " engine "}))
	if p.Slug != "audio-2" || p.Name != "The sound" || p.RepoTag != "engine" {
		t.Errorf("not tidied: %+v", p)
	}
	e.wantEvents("project.changed")

	for _, slug := range []string{"", "Audio", "a b", "a_b", "é", strings.Repeat("a", 41), "a\nb"} {
		_, err := e.CreateProject(ctx, db.NewProject{Slug: slug, Name: "x"})
		wantErr(t, err, KindInvalid, "slug")
	}
	must[db.Project](t)(e.CreateProject(ctx, db.NewProject{Slug: strings.Repeat("a", 40), Name: "x"}))
	_, err := e.CreateProject(ctx, db.NewProject{Slug: "ok", Name: " "})
	wantErr(t, err, KindInvalid, "project name can't be empty")
	e.events()
	_, err = e.CreateProject(ctx, db.NewProject{Slug: "audio-2", Name: "x"})
	wantErr(t, err, KindConflict, `"audio-2" is already in use`)
	wantErr(t, e.DeleteProject(ctx, 99), KindNotFound, "no project 99")
	e.wantEvents()
}

func TestCreateIssue(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	p := e.project("audio")
	e.project("core")
	e.events()

	d := must[IssueDetail](t)(e.CreateIssue(ctx, NewIssue{
		ProjectID: p.ID, Title: "  Echo\n is short ", Body: "    code\n\n",
		Labels: []string{" Question ", "question", "", "Bug"}, RepoRef: " engine@main ",
	}))
	if d.Title != "Echo is short" || d.Body != "    code" || d.RepoRef != "engine@main" ||
		!slices.Equal(d.LabelNames(), []string{"bug", "question"}) || d.Author != db.AuthorHuman || d.Status != db.StatusOpen {
		t.Errorf("unexpected issue: %+v", d)
	}
	if d.Comments == nil || d.Attachments == nil {
		t.Error("lists must not be nil")
	}
	e.wantEvents("issue.changed")

	a := must[IssueDetail](t)(e.AgentCreateIssue(ctx, AgentIssue{AgentName: " claude ", Project: " core ", Title: "Blend"}))
	if a.Author != db.AuthorAgent || a.AgentName != "claude" || a.ProjectSlug != "core" || a.WaitingOn != "" {
		t.Errorf("unexpected issue: %+v", a)
	}
	e.wantEvents("issue.changed")

	many := make([]string, maxLabels+1)
	for i := range many {
		many[i] = strings.Repeat("a", i+1)
	}
	for _, c := range []struct {
		change func(*NewIssue)
		text   string
	}{
		{func(n *NewIssue) { n.Title = " \n\t" }, "title can't be empty"},
		{func(n *NewIssue) { n.Title = strings.Repeat("é", maxTitle+1) }, "title has 201 characters. The limit is 200"},
		{func(n *NewIssue) { n.Title = "a\xff" }, "title isn't valid UTF-8"},
		{func(n *NewIssue) { n.Title = "a\x1b[31m" }, "control characters"},
		{func(n *NewIssue) { n.Body = "a\xff" }, "body isn't valid UTF-8"},
		{func(n *NewIssue) { n.Body = "a\x00b" }, "null character"},
		{func(n *NewIssue) { n.Body = strings.Repeat("a", maxBody+1) }, "body has"},
		{func(n *NewIssue) { n.Labels = []string{strings.Repeat("a", maxLabel+1)} }, "label has"},
		{func(n *NewIssue) { n.Labels = many }, "21 labels"},
		{func(n *NewIssue) { n.Labels = []string{"bug", "dsp"} }, `no label "dsp". Use: bug, documentation, `},
		{func(n *NewIssue) { n.Assignee = "claude" }, "assignee must be"},
		{func(n *NewIssue) { n.RepoRef = strings.Repeat("a", maxRef+1) }, "repo ref has"},
	} {
		n := NewIssue{ProjectID: p.ID, Title: "ok"}
		c.change(&n)
		_, err := e.CreateIssue(ctx, n)
		wantErr(t, err, KindInvalid, c.text)
	}
	must[IssueDetail](t)(e.CreateIssue(ctx, NewIssue{ProjectID: p.ID, Title: strings.Repeat("é", maxTitle)}))
	e.events()

	_, err := e.CreateIssue(ctx, NewIssue{ProjectID: 99, Title: "x"})
	wantErr(t, err, KindNotFound, "no project 99")
	_, err = e.AgentCreateIssue(ctx, AgentIssue{Project: "sound", Title: "x"})
	wantErr(t, err, KindNotFound, "Use one of: audio, core.")
	_, err = newEnv(t).AgentCreateIssue(ctx, AgentIssue{Project: "sound", Title: "x"})
	wantErr(t, err, KindNotFound, "no projects yet")
	e.wantEvents()
}

func TestUpdateIssue(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	id := e.issue().ID
	e.events()

	labels, title := []string{"Question", "bug", "question "}, " New "
	d := must[IssueDetail](t)(e.UpdateIssue(ctx, id, edit(db.IssueUpdate{Title: &title, Labels: &labels, Body: new("text ")})))
	if d.Title != "New" || d.Body != "text" || !slices.Equal(d.LabelNames(), []string{"bug", "question"}) || d.Status != db.StatusOpen {
		t.Errorf("unexpected issue: %+v", d)
	}
	if title != " New " || labels[0] != "Question" {
		t.Error("the caller's values were changed")
	}
	e.wantEvents("issue.changed")

	_, err := e.UpdateIssue(ctx, id, IssueEdit{})
	wantErr(t, err, KindInvalid, "nothing to change")
	_, err = e.UpdateIssue(ctx, id, edit(db.IssueUpdate{Title: new(" ")}))
	wantErr(t, err, KindInvalid, "title")
	_, err = e.UpdateIssue(ctx, id, edit(db.IssueUpdate{Status: new(db.Status("done"))}))
	wantErr(t, err, KindInvalid, "status must be")
	_, err = e.UpdateIssue(ctx, 99, edit(db.IssueUpdate{Title: new("x")}))
	wantErr(t, err, KindNotFound, "no issue #99")

	// Only a review can start a review, but saving the same status is fine.
	_, err = e.UpdateIssue(ctx, id, edit(db.IssueUpdate{Status: new(db.StatusReview), Title: new("Lost")}))
	wantErr(t, err, KindInvalid, "Only an agent can start a review")
	if got := e.get(id); got.Title != "New" {
		t.Error("a refused update changed the title")
	}
	e.wantEvents()
	e.review(id)
	must[IssueDetail](t)(e.UpdateIssue(ctx, id, edit(db.IssueUpdate{Status: new(db.StatusReview)})))
	for _, s := range []db.Status{db.StatusClosed, db.StatusInProgress, db.StatusOpen} {
		if d := must[IssueDetail](t)(e.UpdateIssue(ctx, id, edit(db.IssueUpdate{Status: &s}))); d.Status != s {
			t.Errorf("status %s, want %s", d.Status, s)
		}
	}
	// Once a review exists, the user can reopen it back to pending review.
	if d := must[IssueDetail](t)(e.UpdateIssue(ctx, id, edit(db.IssueUpdate{Status: new(db.StatusReview)}))); d.Status != db.StatusReview {
		t.Errorf("reopened status %s, want %s", d.Status, db.StatusReview)
	}
}

func TestNotes(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	id := e.issue().ID
	other := e.issue().ID
	e.events()

	c := must[db.Comment](t)(e.AddNote(ctx, id, NewNote{Body: "Hello\n"}))
	if c.Author != db.AuthorHuman || c.Kind != db.KindNote || c.Body != "Hello" || c.Checklist == nil {
		t.Errorf("unexpected comment: %+v", c)
	}
	e.wantEvents("comment.created note")

	draft := e.draft(id, "shot.png")
	e.wantEvents()
	if got := e.get(id); len(got.Attachments) != 0 || got.AttachmentCount != 0 {
		t.Error("a draft is visible")
	}
	c = must[db.Comment](t)(e.AddNote(ctx, id, NewNote{AttachmentIDs: []int64{draft.ID, draft.ID}}))
	if got := e.get(id).Attachments; len(got) != 1 || *got[0].CommentID != c.ID {
		t.Errorf("not claimed: %+v", got)
	}
	e.wantEvents("comment.created note")

	foreign := e.draft(other, "other.png")
	comments := e.get(id).CommentCount
	for _, ids := range [][]int64{{draft.ID}, {99}, {foreign.ID}} {
		_, err := e.AddNote(ctx, id, NewNote{Body: "x", AttachmentIDs: ids})
		wantErr(t, err, KindInvalid, "isn't a draft on this issue")
	}
	_, err := e.AddNote(ctx, id, NewNote{Body: " \n"})
	wantErr(t, err, KindInvalid, "Write something")
	_, err = e.AddNote(ctx, 99, NewNote{Body: "x"})
	wantErr(t, err, KindNotFound, "no issue #99")

	// Two drafts may have the same version, but one comment can't claim both.
	twins := []int64{}
	for range 2 {
		a := must[Attachment](t)(e.Upload(ctx, id, Upload{Filename: "a.wav", Set: "C4", Version: "new", Draft: true}, strings.NewReader("x")))
		twins = append(twins, a.ID)
	}
	_, err = e.AddNote(ctx, id, NewNote{Body: "x", AttachmentIDs: twins})
	wantErr(t, err, KindInvalid, "same set and version")
	if got := e.get(id).CommentCount; got != comments {
		t.Errorf("refused notes left %d comments, want %d", got, comments)
	}
	e.wantEvents()
	e.wantAgreement()
}

func TestVerdictRules(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	id := e.issue().ID
	old := e.review(id, Criterion{Text: "Old"})
	r := e.review(id, Criterion{Text: "One sound"}, Criterion{Text: "Long echo"})
	items := r.Comment.Checklist
	shot := e.draft(id, "marked.png")
	e.events()

	ok := NewVerdict{ReviewID: r.Comment.ID, Verdict: db.VerdictRed, Body: "No"}
	for _, c := range []struct {
		change func(*NewVerdict)
		kind   Kind
		text   string
	}{
		{func(v *NewVerdict) { v.Verdict = "" }, KindInvalid, "green, amber or red"},
		{func(v *NewVerdict) { v.Verdict = "blue" }, KindInvalid, "green, amber or red"},
		{func(v *NewVerdict) { v.Body = " \n" }, KindInvalid, "Say what needs to change"},
		{func(v *NewVerdict) { v.Verdict, v.Body = db.VerdictAmber, "" }, KindInvalid, "Say what needs to change"},
		{func(v *NewVerdict) {
			v.Body, v.Answers = "", []Answer{{ItemID: items[0].ID, Mark: db.MarkFail, Note: " "}}
		}, KindInvalid, "Say what"},
		{func(v *NewVerdict) { v.Body, v.AttachmentIDs = "", []int64{shot.ID} }, KindInvalid, "Say what"},
		{func(v *NewVerdict) { v.Answers = []Answer{{ItemID: items[0].ID, Mark: "maybe"}} }, KindInvalid, "mark must be"},
		{func(v *NewVerdict) { v.Answers = []Answer{{ItemID: items[0].ID}, {ItemID: items[0].ID}} }, KindInvalid, "listed twice"},
		{func(v *NewVerdict) { v.Answers = []Answer{{ItemID: old.Comment.Checklist[0].ID}} }, KindInvalid, "isn't part of this review"},
		{func(v *NewVerdict) {
			v.Answers = []Answer{{ItemID: items[0].ID, Mark: db.MarkPass}}
			v.AttachmentIDs = []int64{99}
		}, KindInvalid, "isn't a draft"},
		{func(v *NewVerdict) { v.ReviewID = old.Comment.ID }, KindConflict, "isn't the latest review"},
		{func(v *NewVerdict) { v.ReviewID = 99 }, KindConflict, "isn't the latest review"},
	} {
		v := ok
		c.change(&v)
		_, err := e.PostVerdict(ctx, id, v)
		wantErr(t, err, c.kind, c.text)
	}
	d := e.get(id)
	if d.Status != db.StatusReview || d.CommentCount != 2 || d.Comments[1].Checklist[0].Mark != "" {
		t.Fatalf("a refused verdict changed something: %+v", d)
	}
	_, err := e.PostVerdict(ctx, 99, ok)
	wantErr(t, err, KindNotFound, "no issue #99")
	e.wantEvents()

	// A checklist note counts as text, and items left out keep an empty mark.
	d = must[IssueDetail](t)(e.PostVerdict(ctx, id, NewVerdict{
		ReviewID: r.Comment.ID, Verdict: db.VerdictRed, AttachmentIDs: []int64{shot.ID},
		Answers: []Answer{{ItemID: items[1].ID, Mark: db.MarkFail, Note: "Better "}},
	}))
	e.wantEvents("comment.created feedback", "issue.changed")
	marks := d.Comments[1].Checklist
	if marks[0].Mark != "" || marks[1].Mark != db.MarkFail || marks[1].Note != "Better" {
		t.Errorf("unexpected marks: %+v", marks)
	}
	last := d.Comments[2]
	if last.Verdict != db.VerdictRed || *last.ReviewID != r.Comment.ID || len(d.Attachments) != 1 || *d.Attachments[0].CommentID != last.ID {
		t.Errorf("unexpected verdict: %+v, files %+v", last, d.Attachments)
	}

	_, err = e.PostVerdict(ctx, id, ok)
	wantErr(t, err, KindConflict, "no longer in review")
}

func TestReviewRules(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	id := e.issue().ID
	a, b := e.file("a.WAV", 5), e.file("b.wav", 6)
	e.events()

	for _, c := range []struct {
		review AgentReview
		text   string
	}{
		{AgentReview{Summary: " "}, "Write a summary or attach"},
		{AgentReview{Attachments: []LocalFile{{Path: a, Set: "C4"}}}, "both a set and a version"},
		{AgentReview{Attachments: []LocalFile{{Path: a, Version: "new"}}}, "both a set and a version"},
		{AgentReview{Attachments: []LocalFile{{Path: a, Set: "C4", Version: "new"}, {Path: b, Set: " C4", Version: "new "}}}, `set "C4" and the version "new"`},
		{AgentReview{Summary: "x", Checklist: []Criterion{{Text: " "}}}, "checklist item can't be empty"},
		{AgentReview{Summary: "x", Checklist: []Criterion{{Text: "x", Sets: []string{"C4"}}}}, `names the set "C4"`},
		{AgentReview{Summary: "x", AgentName: strings.Repeat("a", 51)}, "agent name has"},
		{AgentReview{Summary: "x", Checklist: make([]Criterion, maxChecklist+1)}, "101 checklist items"},
		{AgentReview{Summary: "x", Attachments: make([]LocalFile, maxAttachments+1)}, "201 attachments"},
	} {
		_, err := e.postReview(ctx, id, c.review)
		wantErr(t, err, KindInvalid, c.text)
	}
	e.wantUnknownIssues(func(project string, number int64) error {
		_, err := e.AgentPostReview(ctx, project, number, AgentReview{Summary: "x", Attachments: []LocalFile{{Path: a}}})
		return err
	})
	e.wantEvents()
	e.wantTree()

	p := must[Posted](t)(e.postReview(ctx, id, AgentReview{
		AgentName: "claude",
		Attachments: []LocalFile{
			{Path: b, Set: "C4", Version: "before"}, {Path: a, Set: " C4 ", Version: "new"}, {Path: a},
		},
		Checklist: []Criterion{{Text: " One  sound ", Sets: []string{"C4", " C4"}}, {Text: "Second"}},
	}))
	e.wantEvents("comment.created review_request", "issue.changed")
	if p.Issue.Status != db.StatusReview || p.Issue.AttachmentCount != 3 || p.Comment.Author != db.AuthorAgent ||
		p.Comment.AgentName != "claude" || p.Comment.Kind != db.KindReviewRequest {
		t.Errorf("unexpected review: %+v", p)
	}
	if got := p.Comment.Checklist; len(got) != 2 || got[0].Text != "One sound" || !slices.Equal(got[0].Sets, []string{"C4"}) || got[1].Position != 2 {
		t.Errorf("unexpected checklist: %+v", got)
	}
	names := []string{}
	for _, a := range p.Attachments {
		names = append(names, a.Set+"/"+a.Version+"/"+a.Filename+"/"+a.StoredName())
	}
	if want := []string{"C4/before/b.wav/1.wav", "C4/new/a.WAV/2.wav", "//a.WAV/3.wav"}; !slices.Equal(names, want) {
		t.Errorf("attachments %q, want %q", names, want)
	}
	if !reflect.DeepEqual(e.get(id).Attachments, p.Attachments) {
		t.Error("the detail shows other attachments")
	}
	e.wantAgreement()
}

func TestReplyRules(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	id := e.issue().ID
	e.events()

	for _, c := range []struct {
		reply AgentReply
		text  string
	}{
		{AgentReply{Body: " "}, "can't be empty"},
		{AgentReply{Body: "x", Status: "done"}, "status must be"},
		{AgentReply{Body: "x", Status: db.StatusReview}, "Use post_review"},
		{AgentReply{Body: "x", Status: db.StatusClosed}, "Only the user can close"},
	} {
		_, err := e.postReply(ctx, id, c.reply)
		wantErr(t, err, KindInvalid, c.text)
	}
	e.wantUnknownIssues(func(project string, number int64) error {
		_, err := e.AgentReply(ctx, project, number, AgentReply{Body: "x"})
		return err
	})
	if e.get(id).CommentCount != 0 {
		t.Error("a refused reply was saved")
	}
	e.wantEvents()

	p := must[Posted](t)(e.postReply(ctx, id, AgentReply{AgentName: "codex", Body: "Hi"}))
	if p.Issue.Status != db.StatusOpen || p.Comment.Author != db.AuthorAgent || p.Comment.AgentName != "codex" || p.Comment.Kind != db.KindNote {
		t.Errorf("unexpected reply: %+v", p)
	}
	e.wantEvents("comment.created note")
	e.reply(id, db.StatusInProgress)
	e.wantEvents("comment.created note", "issue.changed")
	e.reply(id, db.StatusInProgress) // No change of status, no event for it.
	e.wantEvents("comment.created note")
}

func TestLists(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	audio, core := e.project("audio"), e.project("core")
	add := func(p db.Project, title string, labels ...string) int64 {
		e.advance(1e9)
		return must[IssueDetail](t)(e.CreateIssue(ctx, NewIssue{ProjectID: p.ID, Title: title, Labels: labels})).ID
	}
	one, two, three := add(audio, "Echo", "bug"), add(core, "100% blend"), add(audio, "Knock")
	e.reply(two, "")

	for _, c := range []struct {
		filter IssueFilter
		want   []int64
	}{
		{IssueFilter{}, []int64{three, two, one}},
		{IssueFilter{Limit: 2}, []int64{three, two}},
		{IssueFilter{Project: " audio "}, []int64{three, one}},
		{IssueFilter{ProjectID: core.ID}, []int64{two}},
		{IssueFilter{ProjectID: core.ID, Project: "audio"}, []int64{}},
		{IssueFilter{ProjectID: 99}, []int64{}},
		{IssueFilter{Label: " BUG "}, []int64{one}},
		{IssueFilter{Query: " 100% "}, []int64{two}},
		{IssueFilter{Status: db.StatusClosed}, []int64{}},
		{IssueFilter{Inbox: true}, []int64{three, one}},
		{IssueFilter{Inbox: true, Limit: 1}, []int64{three}},
	} {
		got := []int64{}
		for _, i := range must[[]db.IssueSummary](t)(e.Issues(ctx, c.filter)) {
			got = append(got, i.ID)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%+v: got %v, want %v", c.filter, got, c.want)
		}
	}
	_, err := e.Issues(ctx, IssueFilter{Status: "done"})
	wantErr(t, err, KindInvalid, "status must be")
	_, err = e.Issues(ctx, IssueFilter{Limit: -1})
	wantErr(t, err, KindInvalid, "negative")
	_, err = e.Issues(ctx, IssueFilter{Project: "nope"})
	wantErr(t, err, KindNotFound, "audio, core")
}

func TestCommentRange(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	id := e.issue().ID
	must[Attachment](t)(e.Upload(ctx, id, Upload{Filename: "body.png"}, strings.NewReader("x")))
	comments := []int64{}
	for range 5 {
		d := e.draft(id, "a.png")
		comments = append(comments, must[db.Comment](t)(e.AddNote(ctx, id, NewNote{AttachmentIDs: []int64{d.ID}})).ID)
	}
	for _, c := range []struct {
		r              CommentRange
		first, count   int
		omitted, files int
	}{
		{CommentRange{}, 0, 5, 0, 6},
		{CommentRange{Latest: 2}, 3, 2, 3, 3},
		{CommentRange{Latest: 5}, 0, 5, 0, 6},
		{CommentRange{AfterID: comments[2]}, 3, 2, 0, 2},
		{CommentRange{AfterID: comments[0], Latest: 1}, 4, 1, 3, 1},
		{CommentRange{AfterID: comments[4]}, 5, 0, 0, 0},
	} {
		d := must[IssueDetail](t)(e.Issue(ctx, id, c.r))
		if len(d.Comments) != c.count || d.Omitted != c.omitted || len(d.Attachments) != c.files {
			t.Errorf("%+v: %d comments, %d omitted, %d files", c.r, len(d.Comments), d.Omitted, len(d.Attachments))
		} else if c.count > 0 && d.Comments[0].ID != comments[c.first] {
			t.Errorf("%+v: starts at %d", c.r, d.Comments[0].ID)
		}
	}
	_, err := e.Issue(ctx, 99, CommentRange{})
	wantErr(t, err, KindNotFound, "no issue #99")
	_, err = e.Issue(ctx, id, CommentRange{Latest: -1})
	wantErr(t, err, KindInvalid, "negative")
}

// Faults must not look like the caller's mistake, or show paths or SQL.
func TestInternalErrors(t *testing.T) {
	e := newEnv(t)
	id := e.issue().ID
	e.exec(`CREATE TRIGGER fail BEFORE INSERT ON comments BEGIN SELECT RAISE(ABORT, 'secret detail'); END`)
	_, err := e.AddNote(t.Context(), id, NewNote{Body: "x"})
	kind, message := Explain(err)
	if kind != KindInternal || strings.Contains(message, "secret") || !strings.Contains(err.Error(), "secret detail") {
		t.Errorf("got kind %d, message %q, error %v", kind, message, err)
	}

	_, err = e.PostVerdict(t.Context(), 99, NewVerdict{Verdict: db.VerdictGreen})
	if strings.Contains(err.Error(), "row") || !errors.Is(err, db.ErrNotFound) {
		t.Errorf("the message must hide the cause, which stays available: %v", err)
	}
}

// Whoever hears of a change must be able to read it at once.
func TestEventsFollowTheCommit(t *testing.T) {
	e := newEnv(t)
	id := e.issue().ID
	e.events()
	sub := e.hub.Subscribe()
	seen := make(chan int, 1)
	go func() {
		ev := <-sub.C
		d, err := e.Issue(context.Background(), ev.IssueID, CommentRange{})
		if err != nil || ev.Name != events.CommentCreated || ev.ProjectID != d.ProjectID || ev.ProjectSlug != "audio" || ev.IssueNumber != 1 {
			t.Errorf("event %+v, error %v", ev, err)
		}
		seen <- d.CommentCount
	}()
	e.note(id)
	if got := <-seen; got != 1 {
		t.Errorf("saw %d comments, want 1", got)
	}
}
