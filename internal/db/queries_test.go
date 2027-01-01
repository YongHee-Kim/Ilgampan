package db

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"
)

func TestProjects(t *testing.T) {
	d, clock := openTest(t)
	ctx := t.Context()
	b := must[Project](t)(d.CreateProject(ctx, NewProject{Slug: "b", Name: "beta", RepoTag: "engine"}))
	a := must[Project](t)(d.CreateProject(ctx, NewProject{Slug: "a", Name: "Alpha"}))
	z := must[Project](t)(d.CreateProject(ctx, NewProject{Slug: "z", Name: "Zeta"}))

	want := Project{ID: b.ID, Slug: "b", Name: "beta", RepoTag: "engine", CreatedAt: clock.Now()}
	if b != want {
		t.Errorf("created %+v, want %+v", b, want)
	}

	for _, s := range []Status{StatusOpen, StatusOpen, StatusInProgress, StatusReview, StatusClosed, StatusClosed, StatusClosed} {
		must[Issue](t)(d.CreateIssue(ctx, NewIssue{ProjectID: b.ID, Author: AuthorHuman, Title: "x", Status: s}))
	}
	list := must[[]Project](t)(d.ListProjects(ctx))
	var ids []int64
	for _, p := range list {
		ids = append(ids, p.ID)
	}
	if !slices.Equal(ids, []int64{a.ID, b.ID, z.ID}) {
		t.Errorf("order %v, want by name ignoring case", ids)
	}
	if got, want := list[1].Counts, (StatusCounts{Open: 2, InProgress: 1, Review: 1, Closed: 3}); got != want {
		t.Errorf("counts %+v, want %+v", got, want)
	}
	if list[0].Counts != (StatusCounts{}) {
		t.Errorf("empty project has counts %+v", list[0].Counts)
	}
	if got := must[Project](t)(d.GetProjectBySlug(ctx, "b")); got != list[1] {
		t.Errorf("by slug %+v, want %+v", got, list[1])
	}

	if _, err := d.CreateProject(ctx, NewProject{Slug: "b", Name: "again"}); !errors.Is(err, ErrConflict) {
		t.Errorf("duplicate slug: %v, want ErrConflict", err)
	}
	if _, err := d.GetProject(ctx, 99); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown id: %v, want ErrNotFound", err)
	}
	if _, err := d.GetProjectBySlug(ctx, "none"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown slug: %v, want ErrNotFound", err)
	}
}

func TestEmptyListsAreNotNil(t *testing.T) {
	d, _ := openTest(t)
	ctx := t.Context()
	if l := must[[]Project](t)(d.ListProjects(ctx)); l == nil {
		t.Error("projects")
	}
	if l := must[[]IssueSummary](t)(d.ListIssues(ctx, IssueFilter{})); l == nil {
		t.Error("issues")
	}
	if l := must[[]Comment](t)(d.ListComments(ctx, 1, CommentFilter{})); l == nil {
		t.Error("comments")
	}
	if l := must[[]Attachment](t)(d.ListAttachments(ctx, 1)); l == nil {
		t.Error("attachments")
	}
	p := addProject(t, d, "p")
	is := addIssue(t, d, p.ID, "x")
	if is.Labels == nil {
		t.Error("labels")
	}
	if c := addReview(t, d, is.ID, NewChecklistItem{Text: "x"}); c.Checklist[0].Sets == nil {
		t.Error("sets")
	}
	if c := addComment(t, d, NewComment{IssueID: is.ID, Author: AuthorHuman}); c.Checklist == nil {
		t.Error("checklist")
	}
}

func TestIssueFields(t *testing.T) {
	d, clock := openTest(t)
	ctx := t.Context()
	p := addProject(t, d, "p")
	addLabels(t, d, p.ID, "audio", "dsp", "new")
	label := func(name string) IssueLabel { return IssueLabel{Name: name, Colour: "#123456"} }
	created := clock.Now()
	is := must[Issue](t)(d.CreateIssue(ctx, NewIssue{
		ProjectID: p.ID, Author: AuthorAgent, AgentName: "claude", Title: "T",
		Labels: []string{"dsp", "audio", "dsp"}, RepoRef: "main", Body: "B",
	}))
	want := Issue{
		IssueSummary: IssueSummary{
			ID: is.ID, Number: 1, ProjectID: p.ID, ProjectSlug: "p", Author: AuthorAgent, AgentName: "claude",
			Title: "T", Status: StatusOpen, Labels: []IssueLabel{label("audio"), label("dsp")}, RepoRef: "main",
			CreatedAt: created, UpdatedAt: created,
		},
		Body: "B",
	}
	if !reflect.DeepEqual(is, want) {
		t.Errorf("created\n%+v, want\n%+v", is, want)
	}

	// Each field changes alone.
	clock.Advance(time.Minute)
	want.UpdatedAt = clock.Now()
	want.Title = ""
	is = must[Issue](t)(d.UpdateIssue(ctx, user, is.ID, IssueUpdate{Title: new("")}))
	if !reflect.DeepEqual(is, want) {
		t.Errorf("after title\n%+v, want\n%+v", is, want)
	}
	want.Labels = []IssueLabel{label("new")}
	is = must[Issue](t)(d.UpdateIssue(ctx, user, is.ID, IssueUpdate{Labels: &[]string{"new"}}))
	if !reflect.DeepEqual(is, want) {
		t.Errorf("after labels\n%+v, want\n%+v", is, want)
	}
	want.Status, want.RepoRef, want.Body, want.Labels = StatusReview, "dev", "C", []IssueLabel{}
	want.WaitingOn = WaitingOnHuman
	is = must[Issue](t)(d.UpdateIssue(ctx, user, is.ID, IssueUpdate{
		Status: new(StatusReview), RepoRef: new("dev"), Body: new("C"), Labels: new([]string(nil)),
	}))
	if !reflect.DeepEqual(is, want) {
		t.Errorf("after the rest\n%+v, want\n%+v", is, want)
	}

	// An empty update changes nothing, not even the time.
	clock.Advance(time.Minute)
	if got := must[Issue](t)(d.UpdateIssue(ctx, user, is.ID, IssueUpdate{})); !reflect.DeepEqual(got, want) {
		t.Errorf("after an empty update\n%+v, want\n%+v", got, want)
	}

	if _, err := d.CreateIssue(ctx, NewIssue{ProjectID: 99, Author: AuthorHuman, Title: "x"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown project: %v, want ErrNotFound", err)
	}
	if _, err := d.UpdateIssue(ctx, user, 99, IssueUpdate{Title: new("x")}); !errors.Is(err, ErrNotFound) {
		t.Errorf("update of unknown issue: %v, want ErrNotFound", err)
	}
	if _, err := d.GetIssue(ctx, 99); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown issue: %v, want ErrNotFound", err)
	}
}

func TestIssueCountsAndVerdict(t *testing.T) {
	d, _ := openTest(t)
	ctx := t.Context()
	p := addProject(t, d, "p")
	is := addIssue(t, d, p.ID, "x")
	other := addIssue(t, d, p.ID, "other")
	r1 := addReview(t, d, is.ID)
	addVerdict(t, d, is.ID, r1.ID, VerdictRed)
	r2 := addReview(t, d, is.ID)
	addVerdict(t, d, is.ID, r2.ID, VerdictAmber)
	addReview(t, d, is.ID)
	addFile(t, d, NewAttachment{IssueID: is.ID})
	addFile(t, d, NewAttachment{IssueID: is.ID, CommentID: &r1.ID})
	draft := addFile(t, d, NewAttachment{IssueID: is.ID, Draft: true})

	check := func(comments, attachments int) {
		t.Helper()
		full := must[Issue](t)(d.GetIssue(ctx, is.ID))
		if full.CommentCount != comments || full.AttachmentCount != attachments || full.LatestVerdict != VerdictAmber {
			t.Errorf("got %d comments, %d attachments, verdict %q; want %d, %d, amber",
				full.CommentCount, full.AttachmentCount, full.LatestVerdict, comments, attachments)
		}
		for _, s := range must[[]IssueSummary](t)(d.ListIssues(ctx, IssueFilter{})) {
			if s.ID == is.ID && !reflect.DeepEqual(s, full.IssueSummary) {
				t.Errorf("the list and the issue disagree:\n%+v\n%+v", s, full.IssueSummary)
			}
			if s.ID == other.ID && (s.CommentCount != 0 || s.AttachmentCount != 0 || s.LatestVerdict != "") {
				t.Errorf("counts leaked to another issue: %+v", s)
			}
		}
	}
	check(5, 2)
	note := addComment(t, d, NewComment{IssueID: is.ID, Author: AuthorHuman})
	if err := d.ClaimDrafts(ctx, note.ID, []int64{draft.ID}); err != nil {
		t.Fatal(err)
	}
	check(6, 3)
}

func TestListIssueFilters(t *testing.T) {
	d, _ := openTest(t)
	ctx := t.Context()
	p := addProject(t, d, "p")
	q := addProject(t, d, "q")
	addLabels(t, d, p.ID, "audio", "dsp", "shader")
	addLabels(t, d, q.ID, "audio", "audio-old")
	add := func(n NewIssue) int64 {
		return must[Issue](t)(d.CreateIssue(ctx, n)).ID
	}
	a := add(NewIssue{ProjectID: p.ID, Author: AuthorHuman, Title: "Reverb 100%", Labels: []string{"audio", "dsp"}})
	b := add(NewIssue{ProjectID: p.ID, Author: AuthorAgent, Title: "Blend", Body: "the reverb tail", Status: StatusReview, Labels: []string{"shader"}})
	c := add(NewIssue{ProjectID: q.ID, Author: AuthorHuman, Title: "snake_case", Body: `C:\temp`, Labels: []string{"audio"}})
	e := add(NewIssue{ProjectID: q.ID, Author: AuthorAgent, Title: "snakeXcase 1000", Status: StatusClosed, Labels: []string{"audio-old"}, Assignee: AssigneeHuman})

	tests := []struct {
		name string
		f    IssueFilter
		want []int64
	}{
		{"none", IssueFilter{}, []int64{e, c, b, a}},
		{"project", IssueFilter{ProjectID: p.ID}, []int64{b, a}},
		{"unknown project", IssueFilter{ProjectID: 99}, []int64{}},
		{"status", IssueFilter{Status: StatusReview}, []int64{b}},
		{"label is exact", IssueFilter{Label: "audio"}, []int64{c, a}},
		{"assignee", IssueFilter{Assignee: AssigneeHuman}, []int64{e}},
		{"label is not a pattern", IssueFilter{Label: "audi%"}, []int64{}},
		{"title or body, any case", IssueFilter{Query: "REVERB"}, []int64{a, b}},
		{"percent", IssueFilter{Query: "100%"}, []int64{a}},
		{"only percent", IssueFilter{Query: "%"}, []int64{a}},
		{"underscore", IssueFilter{Query: "e_c"}, []int64{c}},
		{"backslash", IssueFilter{Query: `:\t`}, []int64{c}},
		{"quote", IssueFilter{Query: `' OR 1=1 --`}, []int64{}},
		{"limit", IssueFilter{Limit: 2}, []int64{e, c}},
		{"inbox", IssueFilter{Inbox: true}, []int64{c, a}},
		{"inbox and limit", IssueFilter{Inbox: true, Limit: 1}, []int64{c}},
		{"combined", IssueFilter{ProjectID: p.ID, Status: StatusOpen, Label: "dsp", Query: "rev", Inbox: true, Limit: 5}, []int64{a}},
		{"combined, one fails", IssueFilter{ProjectID: q.ID, Label: "dsp"}, []int64{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := listIDs(t, d, tt.f); !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestIssueOrder(t *testing.T) {
	d, clock := openTest(t)
	p := addProject(t, d, "p")
	a := addIssue(t, d, p.ID, "a").ID
	b := addIssue(t, d, p.ID, "b").ID
	c := addIssue(t, d, p.ID, "c").ID
	check := func(when string, want ...int64) {
		t.Helper()
		if got := listIDs(t, d, IssueFilter{}); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", when, got, want)
		}
	}
	check("same second", c, b, a)

	clock.Advance(time.Second)
	addComment(t, d, NewComment{IssueID: a, Author: AuthorHuman})
	check("after a comment", a, c, b)

	clock.Advance(time.Second)
	addFile(t, d, NewAttachment{IssueID: b})
	check("after an attachment", b, a, c)

	clock.Advance(time.Second)
	addFile(t, d, NewAttachment{IssueID: c, Draft: true})
	check("after a draft, which the user hasn't posted", b, a, c)
}

func TestInbox(t *testing.T) {
	human := func(id int64) NewComment { return NewComment{IssueID: id, Author: AuthorHuman} }
	agent := func(id int64) NewComment { return NewComment{IssueID: id, Author: AuthorAgent} }
	tests := []struct {
		name   string
		author Author
		steps  func(t *testing.T, d *DB, id int64)
		want   WaitingOn
	}{
		{"new from the user", AuthorHuman, func(t *testing.T, d *DB, id int64) {}, WaitingOnAgent},
		{"new from an agent", AuthorAgent, func(t *testing.T, d *DB, id int64) {}, WaitingOnNobody},
		{"in progress, no comments", AuthorHuman, func(t *testing.T, d *DB, id int64) {
			setStatus(t, d, id, StatusInProgress)
		}, WaitingOnAgent},
		{"user commented", AuthorAgent, func(t *testing.T, d *DB, id int64) {
			addComment(t, d, human(id))
		}, WaitingOnAgent},
		{"agent replied", AuthorHuman, func(t *testing.T, d *DB, id int64) {
			addComment(t, d, human(id))
			addComment(t, d, agent(id))
		}, WaitingOnNobody},
		{"in review", AuthorHuman, func(t *testing.T, d *DB, id int64) {
			addReview(t, d, id)
			setStatus(t, d, id, StatusReview)
		}, WaitingOnHuman},
		{"user noted something during review", AuthorHuman, func(t *testing.T, d *DB, id int64) {
			addReview(t, d, id)
			setStatus(t, d, id, StatusReview)
			addComment(t, d, human(id))
		}, WaitingOnAgent},
		{"changes requested", AuthorAgent, func(t *testing.T, d *DB, id int64) {
			addVerdict(t, d, id, addReview(t, d, id).ID, VerdictRed)
			setStatus(t, d, id, StatusInProgress)
		}, WaitingOnAgent},
		{"approved", AuthorAgent, func(t *testing.T, d *DB, id int64) {
			addVerdict(t, d, id, addReview(t, d, id).ID, VerdictGreen)
			setStatus(t, d, id, StatusClosed)
		}, WaitingOnAgent},
		{"approved and acknowledged", AuthorAgent, func(t *testing.T, d *DB, id int64) {
			addVerdict(t, d, id, addReview(t, d, id).ID, VerdictGreen)
			setStatus(t, d, id, StatusClosed)
			addComment(t, d, agent(id))
		}, WaitingOnNobody},
		{"approved, then the user added a note", AuthorAgent, func(t *testing.T, d *DB, id int64) {
			addVerdict(t, d, id, addReview(t, d, id).ID, VerdictGreen)
			setStatus(t, d, id, StatusClosed)
			addComment(t, d, human(id))
		}, WaitingOnAgent},
		{"closed after a note from the user", AuthorAgent, func(t *testing.T, d *DB, id int64) {
			addComment(t, d, human(id))
			setStatus(t, d, id, StatusClosed)
		}, WaitingOnAgent},
		{"closed after a note from an agent", AuthorHuman, func(t *testing.T, d *DB, id int64) {
			addComment(t, d, agent(id))
			setStatus(t, d, id, StatusClosed)
		}, WaitingOnNobody},
		{"closed without comments", AuthorHuman, func(t *testing.T, d *DB, id int64) {
			setStatus(t, d, id, StatusClosed)
		}, WaitingOnNobody},
		{"assigned to the user", AuthorHuman, func(t *testing.T, d *DB, id int64) {
			assign(t, d, user, id, AssigneeHuman)
		}, WaitingOnNobody},
		{"assigned to the user, who commented", AuthorAgent, func(t *testing.T, d *DB, id int64) {
			assign(t, d, user, id, AssigneeHuman)
			addComment(t, d, human(id))
		}, WaitingOnNobody},
		{"assigned to the user, who approved it", AuthorAgent, func(t *testing.T, d *DB, id int64) {
			assign(t, d, user, id, AssigneeHuman)
			addVerdict(t, d, id, addReview(t, d, id).ID, VerdictGreen)
			setStatus(t, d, id, StatusClosed)
		}, WaitingOnAgent},
		{"assigned to the user, who commented after a verdict", AuthorAgent, func(t *testing.T, d *DB, id int64) {
			assign(t, d, user, id, AssigneeHuman)
			addVerdict(t, d, id, addReview(t, d, id).ID, VerdictRed)
			addComment(t, d, human(id))
		}, WaitingOnNobody},
		{"handed over", AuthorAgent, func(t *testing.T, d *DB, id int64) {
			addComment(t, d, agent(id))
			assign(t, d, user, id, AssigneeAgent)
		}, WaitingOnAgent},
		{"handed over, then closed", AuthorAgent, func(t *testing.T, d *DB, id int64) {
			assign(t, d, user, id, AssigneeAgent)
			setStatus(t, d, id, StatusClosed)
		}, WaitingOnNobody},
		{"handed over and answered", AuthorAgent, func(t *testing.T, d *DB, id int64) {
			assign(t, d, user, id, AssigneeAgent)
			addComment(t, d, agent(id))
		}, WaitingOnAgent},
		{"handed over, then claimed", AuthorAgent, func(t *testing.T, d *DB, id int64) {
			assign(t, d, user, id, AssigneeAgent)
			addComment(t, d, agent(id))
			setStatus(t, d, id, StatusInProgress)
		}, WaitingOnNobody},
		{"handed over and reviewed", AuthorAgent, func(t *testing.T, d *DB, id int64) {
			assign(t, d, user, id, AssigneeAgent)
			addReview(t, d, id)
			setStatus(t, d, id, StatusReview)
		}, WaitingOnHuman},
		{"handed over, then taken back", AuthorAgent, func(t *testing.T, d *DB, id int64) {
			assign(t, d, user, id, AssigneeAgent)
			assign(t, d, user, id, AssigneeNobody)
		}, WaitingOnNobody},
		{"handed over, answered, and assigned to an agent again", AuthorAgent, func(t *testing.T, d *DB, id int64) {
			assign(t, d, user, id, AssigneeAgent)
			addComment(t, d, agent(id))
			setStatus(t, d, id, StatusInProgress)
			assign(t, d, user, id, AssigneeAgent) // No change
		}, WaitingOnNobody},
		{"assigned to an agent by an agent", AuthorAgent, func(t *testing.T, d *DB, id int64) {
			assign(t, d, Actor{AuthorAgent, "claude"}, id, AssigneeAgent)
		}, WaitingOnAgent},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d, _ := openTest(t)
			p := addProject(t, d, "p")
			is := must[Issue](t)(d.CreateIssue(t.Context(), NewIssue{ProjectID: p.ID, Author: tt.author, Title: "x"}))
			tt.steps(t, d, is.ID)

			if got := must[Issue](t)(d.GetIssue(t.Context(), is.ID)).WaitingOn; got != tt.want {
				t.Errorf("waiting on %q, want %q", got, tt.want)
			}
			inbox := listIDs(t, d, IssueFilter{Inbox: true})
			if got, want := len(inbox) == 1, tt.want == WaitingOnAgent; got != want {
				t.Errorf("in the inbox: %v, want %v", got, want)
			}
		})
	}
}

func TestComments(t *testing.T) {
	d, clock := openTest(t)
	ctx := t.Context()
	p := addProject(t, d, "p")
	is := addIssue(t, d, p.ID, "x")
	other := addIssue(t, d, p.ID, "other")

	review := must[Comment](t)(d.AddComment(ctx, NewComment{
		IssueID: is.ID, Author: AuthorAgent, AgentName: "claude", Kind: KindReviewRequest, Body: "look",
		Checklist: []NewChecklistItem{{Text: "one", Sets: []string{"strikes C4", `q"uote`}}, {Text: "two"}},
	}))
	want := Comment{
		ID: review.ID, IssueID: is.ID, Author: AuthorAgent, AgentName: "claude", Kind: KindReviewRequest,
		Body: "look", CreatedAt: clock.Now(),
		Checklist: []ChecklistItem{
			{ID: review.Checklist[0].ID, CommentID: review.ID, Position: 1, Text: "one", Sets: []string{"strikes C4", `q"uote`}},
			{ID: review.Checklist[1].ID, CommentID: review.ID, Position: 2, Text: "two", Sets: []string{}},
		},
	}
	if !reflect.DeepEqual(review, want) {
		t.Errorf("got\n%+v, want\n%+v", review, want)
	}

	if err := d.AnswerChecklistItem(ctx, review.ID, review.Checklist[1].ID, MarkFail, "no"); err != nil {
		t.Fatal(err)
	}
	want.Checklist[1].Mark, want.Checklist[1].Note = MarkFail, "no"
	verdict := addVerdict(t, d, is.ID, review.ID, VerdictRed)
	if verdict.ReviewID == nil || *verdict.ReviewID != review.ID {
		t.Errorf("review id %v, want %d", verdict.ReviewID, review.ID)
	}
	note := addComment(t, d, NewComment{IssueID: is.ID, Author: AuthorHuman, Body: "note"})
	second := addReview(t, d, is.ID, NewChecklistItem{Text: "three"})
	elsewhere := addReview(t, d, other.ID, NewChecklistItem{Text: "other"})

	all := must[[]Comment](t)(d.ListComments(ctx, is.ID, CommentFilter{}))
	if !reflect.DeepEqual(all, []Comment{want, verdict, note, second}) {
		t.Errorf("all comments: %+v", all)
	}
	for _, tt := range []struct {
		f    CommentFilter
		want []Comment
	}{
		{CommentFilter{Latest: 2}, all[2:]},
		{CommentFilter{Latest: 9}, all},
		{CommentFilter{AfterID: review.ID}, all[1:]},
		{CommentFilter{AfterID: review.ID, Latest: 1}, all[3:]},
		{CommentFilter{AfterID: second.ID}, []Comment{}},
	} {
		if got := must[[]Comment](t)(d.ListComments(ctx, is.ID, tt.f)); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%+v: got %+v", tt.f, got)
		}
	}

	if err := d.AnswerChecklistItem(ctx, review.ID, elsewhere.Checklist[0].ID, MarkPass, ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("item of another review: %v, want ErrNotFound", err)
	}
	if _, err := d.AddComment(ctx, NewComment{IssueID: 99, Author: AuthorHuman}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown issue: %v, want ErrNotFound", err)
	}
	if _, err := d.GetComment(ctx, 99); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown comment: %v, want ErrNotFound", err)
	}
}

func TestLatestReview(t *testing.T) {
	d, _ := openTest(t)
	ctx := t.Context()
	p := addProject(t, d, "p")
	is := addIssue(t, d, p.ID, "x")
	if _, err := d.LatestReview(ctx, is.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("no review: %v, want ErrNotFound", err)
	}
	check := func(want ReviewState) {
		t.Helper()
		if got := must[ReviewState](t)(d.LatestReview(ctx, is.ID)); got != want {
			t.Errorf("got %+v, want %+v", got, want)
		}
	}
	first := addReview(t, d, is.ID)
	check(ReviewState{first.ID, VerdictNone})
	addVerdict(t, d, is.ID, first.ID, VerdictAmber)
	addComment(t, d, NewComment{IssueID: is.ID, Author: AuthorAgent})
	check(ReviewState{first.ID, VerdictAmber})
	second := addReview(t, d, is.ID)
	addReview(t, d, addIssue(t, d, p.ID, "other").ID)
	check(ReviewState{second.ID, VerdictNone})
}

func TestAttachments(t *testing.T) {
	d, clock := openTest(t)
	ctx := t.Context()
	p := addProject(t, d, "p")
	is := addIssue(t, d, p.ID, "x")
	other := addIssue(t, d, p.ID, "other")
	review := addReview(t, d, is.ID)

	wav := NewAttachment{
		IssueID: is.ID, CommentID: &review.ID, Set: "strikes C4", Version: "before",
		Filename: "a.wav", Ext: ".wav", MimeType: "audio/wav", SizeBytes: 5 << 30,
	}
	a := must[Attachment](t)(d.AddAttachment(ctx, wav))
	want := Attachment{
		ID: a.ID, IssueID: is.ID, IssueNumber: is.Number, ProjectSlug: "p", CommentID: &review.ID, Set: "strikes C4", Version: "before",
		Filename: "a.wav", Ext: ".wav", MimeType: "audio/wav", SizeBytes: 5 << 30, CreatedAt: clock.Now(),
	}
	if !reflect.DeepEqual(a, want) {
		t.Errorf("got\n%+v, want\n%+v", a, want)
	}
	if _, err := d.AddAttachment(ctx, wav); !errors.Is(err, ErrDuplicateVersion) || errors.Is(err, ErrConflict) {
		t.Errorf("same version twice: %v, want only ErrDuplicateVersion", err)
	}
	wav.IssueID = other.ID
	if _, err := d.AddAttachment(ctx, wav); !errors.Is(err, ErrNotFound) {
		t.Errorf("comment on another issue: %v, want ErrNotFound", err)
	}
	if _, err := d.AddAttachment(ctx, NewAttachment{IssueID: 99}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown issue: %v, want ErrNotFound", err)
	}

	old := addFile(t, d, NewAttachment{IssueID: is.ID, Draft: true})
	clock.Advance(time.Hour)
	recent := addFile(t, d, NewAttachment{IssueID: other.ID, Draft: true})
	body := addFile(t, d, NewAttachment{IssueID: is.ID})

	if got := must[[]Attachment](t)(d.ListAttachments(ctx, is.ID)); !reflect.DeepEqual(got, []Attachment{a, body}) {
		t.Errorf("list: %+v", got)
	}
	if got := must[Attachment](t)(d.GetAttachment(ctx, old.ID)); !got.Draft {
		t.Error("GetAttachment lost the draft flag")
	}
	if got := must[[]Attachment](t)(d.ListDraftsBefore(ctx, recent.CreatedAt)); !reflect.DeepEqual(got, []Attachment{old}) {
		t.Errorf("old drafts: %+v", got)
	}
	ids := must[map[int64][]int64](t)(d.AttachmentIDs(ctx))
	if want := map[int64][]int64{is.ID: {a.ID, old.ID, body.ID}, other.ID: {recent.ID}}; !reflect.DeepEqual(ids, want) {
		t.Errorf("ids %v, want %v", ids, want)
	}

	if err := d.DeleteAttachment(ctx, old.ID); err != nil {
		t.Fatal(err)
	}
	if err := d.DeleteAttachment(ctx, old.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second delete: %v, want ErrNotFound", err)
	}
	if _, err := d.GetAttachment(ctx, old.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted attachment: %v, want ErrNotFound", err)
	}
}

func TestClaimDrafts(t *testing.T) {
	d, _ := openTest(t)
	ctx := t.Context()
	p := addProject(t, d, "p")
	is := addIssue(t, d, p.ID, "x")
	other := addIssue(t, d, p.ID, "other")
	comment := addComment(t, d, NewComment{IssueID: is.ID, Author: AuthorHuman})
	draft := func(issueID int64, set, version string) int64 {
		return addFile(t, d, NewAttachment{IssueID: issueID, Set: set, Version: version, Draft: true}).ID
	}
	a, b := draft(is.ID, "", ""), draft(is.ID, "", "")
	foreign := draft(other.ID, "", "")
	posted := addFile(t, d, NewAttachment{IssueID: is.ID}).ID
	same1, same2 := draft(is.ID, "s", "v"), draft(is.ID, "s", "v")

	for _, tt := range []struct {
		name    string
		comment int64
		ids     []int64
		want    error
	}{
		{"another issue", comment.ID, []int64{a, foreign}, ErrNotDraft},
		{"already posted", comment.ID, []int64{a, posted}, ErrNotDraft},
		{"unknown", comment.ID, []int64{a, 99}, ErrNotDraft},
		{"same version twice", comment.ID, []int64{a, same1, same2}, ErrDuplicateVersion},
		{"unknown comment", 99, []int64{a}, ErrNotFound},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// Commit in spite of the error: the failed claim itself must leave
			// nothing behind.
			err := d.Update(ctx, func(w *Writer) error {
				if err := w.ClaimDrafts(ctx, tt.comment, tt.ids); !errors.Is(err, tt.want) {
					t.Errorf("got %v, want %v", err, tt.want)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := must[Attachment](t)(d.GetAttachment(ctx, a)); !got.Draft || got.CommentID != nil {
				t.Errorf("a draft was claimed: %+v", got)
			}
		})
	}

	if err := d.ClaimDrafts(ctx, comment.ID, []int64{b, a, b}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{a, b} {
		got := must[Attachment](t)(d.GetAttachment(ctx, id))
		if got.Draft || got.CommentID == nil || *got.CommentID != comment.ID {
			t.Errorf("not claimed: %+v", got)
		}
	}
	if err := d.ClaimDrafts(ctx, comment.ID, []int64{a}); !errors.Is(err, ErrNotDraft) {
		t.Errorf("claiming twice: %v, want ErrNotDraft", err)
	}
	if err := d.ClaimDrafts(ctx, comment.ID, nil); err != nil {
		t.Errorf("claiming nothing: %v", err)
	}
}

// The writes of a verdict must be all or nothing, whichever step fails.
func TestVerdictIsAtomic(t *testing.T) {
	d, _ := openTest(t)
	ctx := t.Context()
	p := addProject(t, d, "p")
	is := addIssue(t, d, p.ID, "x")
	review := addReview(t, d, is.ID, NewChecklistItem{Text: "one"})
	setStatus(t, d, is.ID, StatusReview)
	draft := addFile(t, d, NewAttachment{IssueID: is.ID, Draft: true})

	post := func(attachments ...int64) error {
		return d.Update(ctx, func(w *Writer) error {
			c, err := w.AddComment(ctx, NewComment{IssueID: is.ID, Author: AuthorHuman, Kind: KindFeedback, Verdict: VerdictGreen, ReviewID: &review.ID})
			if err != nil {
				return err
			}
			if err := w.AnswerChecklistItem(ctx, review.ID, review.Checklist[0].ID, MarkPass, ""); err != nil {
				return err
			}
			if _, err := w.UpdateIssue(ctx, user, is.ID, IssueUpdate{Status: new(StatusClosed)}); err != nil {
				return err
			}
			return w.ClaimDrafts(ctx, c.ID, attachments)
		})
	}

	before := must[Issue](t)(d.GetIssue(ctx, is.ID))
	if err := post(draft.ID, 99); !errors.Is(err, ErrNotDraft) {
		t.Fatalf("got %v, want ErrNotDraft", err)
	}
	if after := must[Issue](t)(d.GetIssue(ctx, is.ID)); !reflect.DeepEqual(after, before) {
		t.Errorf("a failed verdict changed the issue:\n%+v\n%+v", before, after)
	}
	if c := must[Comment](t)(d.GetComment(ctx, review.ID)); c.Checklist[0].Mark != MarkNone {
		t.Error("a failed verdict left a mark")
	}

	if err := post(draft.ID); err != nil {
		t.Fatal(err)
	}
	after := must[Issue](t)(d.GetIssue(ctx, is.ID))
	if after.Status != StatusClosed || after.LatestVerdict != VerdictGreen || after.WaitingOn != WaitingOnAgent || after.AttachmentCount != 1 {
		t.Errorf("after the verdict: %+v", after)
	}
}
