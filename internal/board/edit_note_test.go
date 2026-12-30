package board

import (
	"slices"
	"strings"
	"testing"
	"time"

	"ilgampan/internal/db"
)

func TestEditNote(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	id := e.issue().ID
	other := e.issue().ID
	c := e.note(id)
	if !c.EditedAt.IsZero() {
		t.Errorf("a new comment was edited at %s", c.EditedAt)
	}
	e.reply(id, "")
	e.events()
	e.advance(time.Minute)

	same := must[db.Comment](t)(e.EditNote(ctx, c.ID, NewNote{Body: c.Body + " \n"}))
	if !same.EditedAt.IsZero() || same.Body != c.Body {
		t.Errorf("the same text again changed the comment: %+v", same)
	}
	e.wantEvents()

	got := must[db.Comment](t)(e.EditNote(ctx, c.ID, NewNote{Body: "  Better\n"}))
	if got.Body != "  Better" || !got.EditedAt.Equal(e.clock()) || !got.CreatedAt.Equal(c.CreatedAt) || got.ID != c.ID {
		t.Errorf("edited: %+v", got)
	}
	e.wantEvents("issue.changed")
	d := e.get(id)
	if d.CommentCount != 2 || d.Comments[0].Body != "  Better" || !d.UpdatedAt.Equal(e.clock()) {
		t.Errorf("the issue shows %+v", d)
	}
	e.step(id, db.StatusOpen, "") // The agent's answer is still the last word.

	// A file is a change too, and then the text may be empty.
	_, err := e.EditNote(ctx, c.ID, NewNote{Body: " \n"})
	wantErr(t, err, KindInvalid, "Write something or attach a file")
	shot, foreign := e.draft(id, "shot.png"), e.draft(other, "other.png")
	_, err = e.EditNote(ctx, c.ID, NewNote{Body: "Lost", AttachmentIDs: []int64{shot.ID, foreign.ID}})
	wantErr(t, err, KindInvalid, "isn't a draft on this issue")
	if d := e.get(id); d.Comments[0].Body != "  Better" || len(d.Attachments) != 0 {
		t.Errorf("a refused edit changed something: %+v", d)
	}
	e.wantEvents()
	e.advance(time.Minute)
	got = must[db.Comment](t)(e.EditNote(ctx, c.ID, NewNote{Body: "  Better", AttachmentIDs: []int64{shot.ID}}))
	if !got.EditedAt.Equal(e.clock()) {
		t.Errorf("a new file didn't mark the comment as edited: %+v", got)
	}
	e.wantEvents("issue.changed")
	if got := must[db.Comment](t)(e.EditNote(ctx, c.ID, NewNote{})); got.Body != "" {
		t.Errorf("body %q", got.Body)
	}
	if files := e.get(id).Attachments; len(files) != 1 || *files[0].CommentID != c.ID {
		t.Errorf("files: %+v", files)
	}
	e.wantEvents("issue.changed")

	// Files of other comments and of the description don't count.
	must[Attachment](t)(e.Upload(ctx, id, Upload{Filename: "body.png"}, strings.NewReader("x")))
	plain := e.note(id)
	_, err = e.EditNote(ctx, plain.ID, NewNote{})
	wantErr(t, err, KindInvalid, "Write something")
	both := e.draft(id, "late.png")
	must[db.Comment](t)(e.EditNote(ctx, plain.ID, NewNote{AttachmentIDs: []int64{both.ID}}))
	e.wantAgreement()
}

func TestEditNoteRefuses(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	id := e.issue().ID
	reply, review := e.reply(id, "").Comment, e.review(id).Comment
	d := e.verdict(id, db.VerdictRed)
	verdict := d.Comments[len(d.Comments)-1]
	e.events()
	for _, c := range []struct {
		id   int64
		body string
		kind Kind
		text string
	}{
		{reply.ID, "x", KindInvalid, "not an agent's"},
		{review.ID, "x", KindInvalid, "not an agent's"},
		{verdict.ID, "x", KindInvalid, "verdict can't be edited"},
		{99, "x", KindNotFound, "no comment 99"},
		{reply.ID, strings.Repeat("a", maxBody+1), KindInvalid, "comment has"},
	} {
		_, err := e.EditNote(ctx, c.id, NewNote{Body: c.body})
		wantErr(t, err, c.kind, c.text)
	}
	for i, c := range e.get(id).Comments {
		if c.Body != d.Comments[i].Body || !c.EditedAt.IsZero() {
			t.Errorf("a refused edit changed %+v", c)
		}
	}
	e.wantEvents()
}

// An agent that reads only what is new must still hear of older comments that
// changed since.
func TestEditedComments(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	id := e.issue().ID
	write := func() int64 { e.advance(time.Minute); return e.note(id).ID }
	change := func(comment int64) {
		t.Helper()
		e.advance(time.Minute)
		must[db.Comment](t)(e.EditNote(ctx, comment, NewNote{Body: e.clock().String()}))
	}
	one, two := write(), write()
	change(one)
	three := write()
	want := func(after int64, ids ...int64) {
		t.Helper()
		if d := must[IssueDetail](t)(e.Issue(ctx, id, CommentRange{AfterID: after})); !slices.Equal(d.Edited, ids) {
			t.Errorf("after %d: edited %v, want %v", after, d.Edited, ids)
		}
	}
	want(one, one)
	want(two, one)
	want(three) // Written after the edit, so its reader knows the new text.
	change(two)
	change(three)
	want(one, one)
	want(two, one, two)
	want(three, two, three)
	for _, r := range []CommentRange{{}, {Latest: 1}} {
		if d := must[IssueDetail](t)(e.Issue(ctx, id, r)); d.Edited != nil {
			t.Errorf("%+v: edited %v", r, d.Edited)
		}
	}
}
