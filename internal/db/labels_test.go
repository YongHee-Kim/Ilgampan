package db

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"
)

func TestLabels(t *testing.T) {
	d, _ := openTest(t)
	ctx := t.Context()
	p, q := addProject(t, d, "p"), addProject(t, d, "q")
	got := []IssueLabel{}
	for _, l := range must[[]Label](t)(d.ListLabels(ctx, p.ID)) {
		got = append(got, l.IssueLabel)
	}
	if !reflect.DeepEqual(got, defaultLabels) {
		t.Errorf("a new project has the labels %+v", got)
	}

	ui := must[Label](t)(d.CreateLabel(ctx, p.ID, IssueLabel{"ui", "#123456", "Screens"}))
	is := must[Issue](t)(d.CreateIssue(ctx, NewIssue{ProjectID: p.ID, Author: AuthorHuman, Title: "x", Labels: []string{"ui", "bug", "ui"}}))
	if !slices.Equal(is.LabelNames(), []string{"bug", "ui"}) || is.Labels[1] != ui.IssueLabel {
		t.Errorf("labels %+v", is.Labels)
	}
	if _, err := d.CreateLabel(ctx, p.ID, IssueLabel{Name: "bug"}); !errors.Is(err, ErrConflict) {
		t.Errorf("same name: %v", err)
	}
	if _, err := d.CreateLabel(ctx, 99, IssueLabel{Name: "x"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown project: %v", err)
	}
	if _, err := d.UpdateLabel(ctx, ui.ID, LabelUpdate{Name: new("bug")}); !errors.Is(err, ErrConflict) {
		t.Errorf("renamed to another label: %v", err)
	}
	if _, err := d.UpdateLabel(ctx, 999, LabelUpdate{Name: new("x")}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown label: %v", err)
	}

	// Another project's label isn't known, and a refused label changes nothing.
	addLabels(t, d, q.ID, "elsewhere")
	for _, name := range []string{"elsewhere", "nope"} {
		if _, err := d.UpdateIssue(ctx, user, is.ID, IssueUpdate{Labels: &[]string{name}}); !errors.Is(err, ErrUnknownLabel) {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := d.CreateIssue(ctx, NewIssue{ProjectID: p.ID, Author: AuthorHuman, Title: "y", Labels: []string{"bug", name}}); !errors.Is(err, ErrUnknownLabel) {
			t.Errorf("new issue with %s: %v", name, err)
		}
	}
	if n := count(t, d, "issues"); n != 1 {
		t.Errorf("%d issues", n)
	}

	renamed := must[Label](t)(d.UpdateLabel(ctx, ui.ID, LabelUpdate{Name: new("interface")}))
	if renamed.Name != "interface" || renamed.Colour != "#123456" || renamed.Description != "Screens" || renamed.IssueCount != 1 {
		t.Errorf("renamed: %+v", renamed)
	}
	if got := must[Issue](t)(d.GetIssue(ctx, is.ID)); !slices.Equal(got.LabelNames(), []string{"bug", "interface"}) {
		t.Errorf("after renaming: %+v", got.Labels)
	}
	if err := d.DeleteLabel(ctx, user, ui.ID); err != nil {
		t.Fatal(err)
	}
	if got := must[Issue](t)(d.GetIssue(ctx, is.ID)); !slices.Equal(got.LabelNames(), []string{"bug"}) {
		t.Errorf("after deleting: %+v", got.Labels)
	}
	if e := must[[]IssueEvent](t)(d.ListIssueEvents(ctx, is.ID)); len(e) != 1 || e[0].Kind != EventLabelRemoved || e[0].Old != "interface" {
		t.Errorf("history after deleting: %+v", e)
	}
	if err := d.DeleteLabel(ctx, user, ui.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted twice: %v", err)
	}
}

func TestHistory(t *testing.T) {
	d, clock := openTest(t)
	ctx := t.Context()
	p := addProject(t, d, "p")
	is := must[Issue](t)(d.CreateIssue(ctx, NewIssue{ProjectID: p.ID, Author: AuthorHuman, Title: "Old", Body: "B", Labels: []string{"bug"}, Assignee: AssigneeAgent}))
	created := is

	// The same values again are no change, not even of the time.
	clock.Advance(time.Minute)
	is = must[Issue](t)(d.UpdateIssue(ctx, user, is.ID, IssueUpdate{
		Title: new("Old"), Status: new(StatusOpen), Body: new("B"), RepoRef: new(""), Assignee: new(AssigneeAgent), Labels: &[]string{"bug", "bug"},
	}))
	if !reflect.DeepEqual(is, created) {
		t.Errorf("got %+v, want %+v", is, created)
	}
	if e := must[[]IssueEvent](t)(d.ListIssueEvents(ctx, is.ID)); e == nil || len(e) != 0 {
		t.Errorf("history without a change: %+v", e)
	}

	claude := Actor{AuthorAgent, "claude"}
	must[Issue](t)(d.UpdateIssue(ctx, claude, is.ID, IssueUpdate{Body: new("C"), RepoRef: new("r")}))
	must[Issue](t)(d.UpdateIssue(ctx, claude, is.ID, IssueUpdate{
		Title: new("New"), Status: new(StatusInProgress), Assignee: new(AssigneeNobody), Labels: &[]string{"question", "wontfix"},
	}))
	must[Issue](t)(d.UpdateIssue(ctx, user, is.ID, IssueUpdate{Status: new(StatusClosed)}))
	want := []IssueEvent{
		{1, claude, EventBody, "B", "", clock.Now()},
		{2, claude, EventRepoRef, "", "r", clock.Now()},
		{3, claude, EventTitle, "Old", "New", clock.Now()},
		{4, claude, EventStatus, "open", "in_progress", clock.Now()},
		{5, claude, EventAssignee, "agent", "", clock.Now()},
		{6, claude, EventLabelRemoved, "bug", "", clock.Now()},
		{7, claude, EventLabelAdded, "", "question", clock.Now()},
		{8, claude, EventLabelAdded, "", "wontfix", clock.Now()},
		{9, user, EventStatus, "in_progress", "closed", clock.Now()},
	}
	if got := must[[]IssueEvent](t)(d.ListIssueEvents(ctx, is.ID)); !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%+v, want\n%+v", got, want)
	}
}

func TestEditedComments(t *testing.T) {
	d, clock := openTest(t)
	ctx := t.Context()
	is := addIssue(t, d, addProject(t, d, "p").ID, "x")
	other := addIssue(t, d, is.ProjectID, "y")
	note := func(issueID int64) int64 {
		clock.Advance(time.Minute)
		return addComment(t, d, NewComment{IssueID: issueID, Author: AuthorHuman, Body: "x"}).ID
	}
	edit := func(id int64) {
		clock.Advance(time.Minute)
		c := must[Comment](t)(d.EditComment(ctx, id, "y"))
		if c.Body != "y" || !c.EditedAt.Equal(clock.Now()) || c.CreatedAt.Equal(c.EditedAt) {
			t.Errorf("edited: %+v", c)
		}
	}
	one, two := note(is.ID), note(is.ID)
	edit(one) // Before the third one
	three := note(is.ID)
	edit(note(other.ID))
	edit(two)
	if got := must[Issue](t)(d.GetIssue(ctx, is.ID)).UpdatedAt; !got.Equal(clock.Now()) {
		t.Errorf("updated at %v", got)
	}
	for since, want := range map[int64][]int64{one: {one}, two: {one, two}, three: {two}, three + 1: {two}, 99: {two}, 0: {}} {
		if got := must[[]int64](t)(d.EditedComments(ctx, is.ID, since)); !slices.Equal(got, want) {
			t.Errorf("since %d: %v, want %v", since, got, want)
		}
	}
	if _, err := d.EditComment(ctx, 99, "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown comment: %v", err)
	}
}

func TestClaimDraftsForBody(t *testing.T) {
	d, _ := openTest(t)
	ctx := t.Context()
	is := addIssue(t, d, addProject(t, d, "p").ID, "x")
	other := addIssue(t, d, is.ProjectID, "y")
	draft := func(issueID int64, version string) int64 {
		return addFile(t, d, NewAttachment{IssueID: issueID, Set: "s", Version: version, Draft: true}).ID
	}
	a, b, again, foreign := draft(is.ID, "a"), draft(is.ID, "b"), draft(is.ID, "a"), draft(other.ID, "c")
	for _, c := range []struct {
		ids  []int64
		want error
	}{{[]int64{a, foreign}, ErrNotDraft}, {[]int64{99}, ErrNotDraft}, {[]int64{a, again}, ErrDuplicateVersion}, {[]int64{a, b, a}, nil}, {[]int64{a}, ErrNotDraft}, {[]int64{again}, ErrDuplicateVersion}} {
		if err := d.ClaimDraftsForBody(ctx, is.ID, c.ids); !errors.Is(err, c.want) || (err == nil) != (c.want == nil) {
			t.Errorf("%v: %v, want %v", c.ids, err, c.want)
		}
	}
	files := must[[]Attachment](t)(d.ListAttachments(ctx, is.ID))
	if len(files) != 2 || files[0].ID != a || files[0].CommentID != nil || files[1].ID != b {
		t.Errorf("claimed: %+v", files)
	}
}

func TestFindIssues(t *testing.T) {
	d, _ := openTest(t)
	p, q := addProject(t, d, "p"), addProject(t, d, "q")
	for i := range 24 { // Odd ids in p, even ones in q, so 1 to 12 in each
		addIssue(t, d, []int64{p.ID, q.ID}[i%2], []string{"Echo 1%", "echo"}[i%2])
	}
	for _, c := range []struct {
		q       string
		project int64
		limit   int
		want    []int64
	}{
		{"1", 0, 11, []int64{1, 2, 19, 20, 21, 22, 23, 24, 17, 15, 13}}, // Numbers, then titles from the newest
		{"1", p.ID, 6, []int64{1, 19, 21, 23, 17, 15}},
		{"1", q.ID, 8, []int64{2, 20, 22, 24}},
		{"12", 0, 8, []int64{23, 24}},
		{"24", 0, 8, []int64{}}, // An id, but not a number
		{"ECHO", q.ID, 3, []int64{24, 22, 20}},
		{"ECHO", 0, 3, []int64{24, 23, 22}},
		{"%", 0, 2, []int64{23, 21}},
		{"%", q.ID, 2, []int64{}},
		{"", p.ID, 3, []int64{23, 21, 19}},
		{"", 99, 3, []int64{}},
		{"nothing", 0, 8, []int64{}},
	} {
		if got := must[[]int64](t)(d.FindIssues(t.Context(), c.q, c.project, c.limit)); !slices.Equal(got, c.want) {
			t.Errorf("%q in %d: %v, want %v", c.q, c.project, got, c.want)
		}
	}
}

func TestDeleteIssue(t *testing.T) {
	d, _ := openTest(t)
	ctx := t.Context()
	p := addProject(t, d, "p")
	kept := addIssue(t, d, p.ID, "kept")
	is := must[Issue](t)(d.CreateIssue(ctx, NewIssue{ProjectID: p.ID, Author: AuthorHuman, Title: "x", Labels: []string{"bug"}}))
	r := addReview(t, d, is.ID, NewChecklistItem{Text: "one"})
	addVerdict(t, d, is.ID, r.ID, VerdictRed)
	setStatus(t, d, is.ID, StatusClosed)
	addFile(t, d, NewAttachment{IssueID: is.ID, CommentID: &r.ID})
	if err := d.DeleteIssue(ctx, is.ID); err != nil {
		t.Fatal(err)
	}
	for table, want := range map[string]int{"issues": 1, "labels": len(defaultLabels), "issue_labels": 0, "issue_events": 0, "comments": 0, "checklist_items": 0, "attachments": 0} {
		if n := count(t, d, table); n != want {
			t.Errorf("%s has %d rows, want %d", table, n, want)
		}
	}
	if err := d.DeleteIssue(ctx, is.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted twice: %v", err)
	}
	if next := addIssue(t, d, p.ID, "next"); next.ID <= is.ID || next.Number != is.Number+1 || kept.Number != 1 {
		t.Errorf("used again: %+v", next)
	}
}
