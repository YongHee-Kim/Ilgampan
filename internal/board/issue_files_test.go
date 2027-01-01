package board

import (
	"errors"
	"io"
	"iter"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"ilgampan/internal/db"
)

func TestDeleteIssue(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	keep, id := e.issue().ID, e.issue().ID
	must[Attachment](t)(e.Upload(ctx, keep, Upload{Filename: "keep.png"}, strings.NewReader("x")))
	must[Attachment](t)(e.Upload(ctx, id, Upload{Filename: "body.png"}, strings.NewReader("x")))
	must[db.Comment](t)(e.AddNote(ctx, id, NewNote{Body: "x", AttachmentIDs: []int64{e.draft(id, "note.wav").ID}}))
	must[Posted](t)(e.postReview(ctx, id, AgentReview{Attachments: []LocalFile{{Path: e.file("a.wav", 5)}}, Checklist: []Criterion{{Text: "One"}}}))
	e.verdict(id, db.VerdictRed)
	draft := e.draft(id, "draft.png")
	e.wantTree("audio", "audio/1", "audio/1/1.png", "audio/2", "audio/2/2.png", "audio/2/3.wav", "audio/2/4.wav", "audio/2/5.png")
	project := e.get(id).ProjectID
	e.events()

	sub := e.hub.Subscribe()
	if err := e.DeleteIssue(ctx, id); err != nil {
		t.Fatal(err)
	}
	if ev := <-sub.C; ev.Name != "issue.deleted" || ev.IssueID != id || ev.ProjectID != project {
		t.Errorf("event %+v", ev)
	}
	e.wantEvents("issue.deleted")
	e.wantTree("audio", "audio/1", "audio/1/1.png")
	e.wantAgreement()
	_, err := e.Issue(ctx, id, CommentRange{})
	wantErr(t, err, KindNotFound, "no issue #2")
	if comments := must[[]db.Comment](t)(e.d.ListComments(ctx, id, db.CommentFilter{})); len(comments) != 0 {
		t.Errorf("comments are left: %+v", comments)
	}
	_, _, err = e.OpenMedia(ctx, draft.ID)
	wantErr(t, err, KindNotFound, "no attachment 5")
	wantErr(t, e.DeleteIssue(ctx, id), KindNotFound, "no issue #2")
	e.wantEvents()

	// Old links and texts must never lead to another issue or file.
	if next := e.issue().ID; next != id+1 {
		t.Errorf("the next issue is #%d", next)
	}
	if next := e.draft(keep, "next.png"); next.ID != draft.ID+1 {
		t.Errorf("the next file is %d", next.ID)
	}
}

// What the board didn't write isn't its to delete, and nothing goes if the rows stay.
func TestDeleteIssueKeepsOtherFiles(t *testing.T) {
	e := newEnv(t)
	id := e.issue().ID
	e.draft(id, "a.png")
	e.exec(`CREATE TRIGGER fail BEFORE DELETE ON issues BEGIN SELECT RAISE(ABORT, 'x'); END`)
	e.events()
	wantErr(t, e.DeleteIssue(t.Context(), id), KindInternal, "")
	e.wantEvents()
	e.wantAgreement()
	e.exec(`DROP TRIGGER fail`)

	if err := os.WriteFile(filepath.Join(e.mediaDir, "audio", "1", "mine.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := e.DeleteIssue(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	e.wantTree("audio", "audio/1", "audio/1/mine.txt")
}

func files(list ...NewFile) iter.Seq2[NewFile, error] {
	return func(yield func(NewFile, error) bool) {
		for _, f := range list {
			if !yield(f, nil) {
				return
			}
		}
	}
}

func file(name, content string) NewFile {
	return NewFile{Filename: name, Content: strings.NewReader(content)}
}

func TestCreateIssueWithFiles(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	p := e.project("audio")
	e.events()
	d := must[IssueDetail](t)(e.CreateIssue(ctx, NewIssue{
		ProjectID: p.ID, Title: "Echo", Assignee: db.AssigneeAgent, Labels: []string{"bug"},
		Body:  "![shot](upload:1) and [log](<upload:2> \"Log\"), again ![](upload:1)\n\n`![x](upload:9)` upload:1\n\n[l]: upload:2\n",
		Files: files(file(`C:\fakepath\Shot.PNG`, "picture"), file("log.txt", "text"), file("extra.wav", "sound")),
	}))
	want := "![shot](/api/media/1) and [log](</api/media/2> \"Log\"), again ![](/api/media/1)\n\n`![x](upload:9)` upload:1\n\n[l]: /api/media/2"
	if d.Body != want || e.get(d.ID).Body != want {
		t.Errorf("body %q\nwant %q", d.Body, want)
	}
	if len(d.Attachments) != 3 || d.AttachmentCount != 3 || len(d.Events) != 0 || d.WaitingOn != db.WaitingOnAgent {
		t.Errorf("unexpected issue: %+v", d)
	}
	for i, name := range []string{"Shot.PNG", "log.txt", "extra.wav"} {
		if a := d.Attachments[i]; a.Filename != name || a.CommentID != nil || a.Draft {
			t.Errorf("file %d: %+v", i+1, a)
		}
	}
	e.wantEvents("issue.changed") // One event, when all of it can be read.
	e.wantTree("audio", "audio/1", "audio/1/1.png", "audio/1/2.txt", "audio/1/3.wav")
	e.wantAgreement()

	// Without files, the text is only text.
	if d := must[IssueDetail](t)(e.CreateIssue(ctx, NewIssue{ProjectID: p.ID, Title: "x", Body: "![](upload:1)"})); d.Body != "![](upload:1)" {
		t.Errorf("body %q", d.Body)
	}
	if d := must[IssueDetail](t)(e.CreateIssue(ctx, NewIssue{ProjectID: p.ID, Title: "x", Body: "Text", Files: files()})); d.Body != "Text" {
		t.Errorf("body %q", d.Body)
	}
}

func TestCreateIssueWithFilesFails(t *testing.T) {
	lost := errors.New("connection lost")
	good := file("good.wav", "x")
	many := make([]NewFile, maxAttachments+1)
	for i := range many {
		many[i] = file("a.wav", "x")
	}
	for _, c := range []struct {
		name   string
		change func(*env, *NewIssue)
		kind   Kind
		text   string
	}{
		{"number too high", func(_ *env, n *NewIssue) { n.Body = "![](upload:1) ![](upload:3)" }, KindInvalid, "uses upload:3, but there are 2 files"},
		{"number zero", func(_ *env, n *NewIssue) { n.Body = "[x](upload:0)" }, KindInvalid, "uses upload:0"},
		{"no files", func(_ *env, n *NewIssue) { n.Body, n.Files = "![](upload:1)", files() }, KindInvalid, "there are 0 files"},
		{"text grows past the limit", func(_ *env, n *NewIssue) {
			n.Body = "![](upload:1)" + strings.Repeat("a", maxBody-len("![](upload:1)"))
		}, KindInvalid, "body has 100004 characters"},
		{"file can't be read", func(_ *env, n *NewIssue) {
			n.Files = files(good, NewFile{Filename: "bad.wav", Content: io.MultiReader(strings.NewReader("half"), iotest.ErrReader(lost))})
		}, KindInvalid, "upload stopped"},
		{"request ends early", func(_ *env, n *NewIssue) {
			n.Files = func(yield func(NewFile, error) bool) {
				if yield(file("good.wav", "x"), nil) {
					yield(NewFile{}, invalid("The form is broken."))
				}
			}
		}, KindInvalid, "The form is broken."},
		{"file too large", func(_ *env, n *NewIssue) { n.Files = files(good, file("big.wav", strings.Repeat("x", testLimit+1))) }, KindTooLarge, "limit"},
		{"file name too long", func(_ *env, n *NewIssue) { n.Files = files(good, file(strings.Repeat("a", maxFilename+1), "x")) }, KindInvalid, "file name has"},
		{"too many files", func(_ *env, n *NewIssue) { n.Files = files(many...) }, KindInvalid, "201 files"},
		{"commit fails", func(e *env, _ *NewIssue) { e.exec(failCommit) }, KindInternal, ""},
		{"project is deleted meanwhile", func(e *env, n *NewIssue) {
			n.Files = func(yield func(NewFile, error) bool) {
				if yield(file("good.wav", "x"), nil) {
					if err := e.DeleteProject(e.t.Context(), n.ProjectID); err != nil {
						e.t.Error(err)
					}
					e.events()
				}
			}
		}, KindNotFound, "no project"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			n := NewIssue{ProjectID: e.project("audio").ID, Title: "x", Files: files(file("good.wav", "x"), file("bad.wav", "x"))}
			c.change(e, &n)
			e.events()
			_, err := e.CreateIssue(t.Context(), n)
			wantErr(t, err, c.kind, c.text)
			e.wantEvents()
			e.wantTree()
			if issues := must[[]db.IssueSummary](t)(e.Issues(t.Context(), IssueFilter{})); len(issues) != 0 {
				t.Errorf("an issue was left: %+v", issues)
			}
			if rows := must[map[int64][]int64](t)(e.d.AttachmentIDs(t.Context())); len(rows) != 0 {
				t.Errorf("attachments were left: %v", rows)
			}
		})
	}
}

// What can be refused at once is refused before any file is received.
func TestCreateIssueChecksBeforeFiles(t *testing.T) {
	e := newEnv(t)
	p := e.project("audio")
	unread := func(func(NewFile, error) bool) { t.Error("asked for a file") }
	for _, c := range []struct {
		issue NewIssue
		kind  Kind
		text  string
	}{
		{NewIssue{ProjectID: p.ID, Files: unread}, KindInvalid, "title"},
		{NewIssue{ProjectID: p.ID, Title: "x", Labels: []string{"nope"}, Files: unread}, KindInvalid, `no label "nope"`},
		{NewIssue{ProjectID: 99, Title: "x", Files: unread}, KindNotFound, "no project 99"},
	} {
		_, err := e.CreateIssue(t.Context(), c.issue)
		wantErr(t, err, c.kind, c.text)
	}
}

func TestExpectedBody(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	id := e.issue().ID
	e.change(id, db.IssueUpdate{Body: new("- [ ] One")})
	shot := e.draft(id, "a.png")
	e.events()

	stale := IssueEdit{IssueUpdate: db.IssueUpdate{Title: new("Lost"), Body: new("- [x] Old")}, ExpectedBody: new("- [ ] Old"), AttachmentIDs: []int64{shot.ID}}
	_, err := e.UpdateIssue(ctx, id, stale)
	wantErr(t, err, KindConflict, "has changed since you read it")
	_, err = e.UpdateIssue(ctx, id, IssueEdit{IssueUpdate: db.IssueUpdate{Body: new("x")}, ExpectedBody: new("")})
	wantErr(t, err, KindConflict, "has changed")
	_, err = e.UpdateIssue(ctx, id, IssueEdit{ExpectedBody: new("- [ ] One")})
	wantErr(t, err, KindInvalid, "nothing to change")
	if d := e.get(id); d.Title != "Echo" || d.Body != "- [ ] One" || len(d.Attachments) != 0 {
		t.Errorf("a refused update changed something: %+v", d)
	}
	e.wantEvents()

	d := must[IssueDetail](t)(e.UpdateIssue(ctx, id, IssueEdit{IssueUpdate: db.IssueUpdate{Body: new("- [x] One")}, ExpectedBody: new("- [ ] One")}))
	if d.Body != "- [x] One" {
		t.Errorf("body %q", d.Body)
	}
	e.wantEvents("issue.changed")
}

func TestFilesOfTheDescription(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	id, other := e.issue().ID, e.issue().ID
	shot, foreign := e.draft(id, "a.png"), e.draft(other, "b.png")
	e.events()
	claim := func(ids ...int64) (IssueDetail, error) {
		return e.UpdateIssue(ctx, id, IssueEdit{IssueUpdate: db.IssueUpdate{Body: new("Text")}, AttachmentIDs: ids})
	}
	for _, ids := range [][]int64{{shot.ID, foreign.ID}, {shot.ID, 99}} {
		_, err := claim(ids...)
		wantErr(t, err, KindInvalid, "isn't a draft on this issue")
	}
	_, err := claim(make([]int64, maxAttachments+1)...)
	wantErr(t, err, KindInvalid, "201 attachments")
	if d := e.get(id); d.Body != "" || len(d.Attachments) != 0 {
		t.Errorf("a refused claim changed something: %+v", d)
	}
	e.wantEvents()

	d := must[IssueDetail](t)(claim(shot.ID, shot.ID))
	if d.Body != "Text" || len(d.Attachments) != 1 || d.Attachments[0].ID != shot.ID || d.Attachments[0].CommentID != nil || d.Attachments[0].Draft {
		t.Errorf("not claimed: %+v", d)
	}
	e.wantEvents("issue.changed")
	_, err = claim(shot.ID)
	wantErr(t, err, KindInvalid, "isn't a draft")

	// Files alone are a change, too.
	set := Upload{Filename: "a.wav", Set: "C4", Version: "new", Draft: true}
	one := must[Attachment](t)(e.Upload(ctx, id, set, strings.NewReader("x")))
	two := must[Attachment](t)(e.Upload(ctx, id, set, strings.NewReader("x")))
	d = must[IssueDetail](t)(e.UpdateIssue(ctx, id, IssueEdit{AttachmentIDs: []int64{one.ID}}))
	if d.Body != "Text" || d.AttachmentCount != 2 {
		t.Errorf("unexpected issue: %+v", d)
	}
	e.wantEvents("issue.changed")
	_, err = e.UpdateIssue(ctx, id, IssueEdit{AttachmentIDs: []int64{two.ID}})
	wantErr(t, err, KindInvalid, "same set and version")
	e.wantEvents()
	e.wantAgreement()
}

func TestUpdateIssueWithoutChange(t *testing.T) {
	e := newEnv(t)
	id := e.issue().ID
	before := e.change(id, db.IssueUpdate{Labels: &[]string{"bug", "question"}, Body: new("Text")})
	e.events()
	e.advance(time.Minute)
	after := e.change(id, db.IssueUpdate{
		Title: new(" Echo "), Status: new(db.StatusOpen), Labels: &[]string{"Question", "bug"},
		Assignee: new(db.AssigneeNobody), RepoRef: new(" "), Body: new("Text\n"),
	})
	if !after.UpdatedAt.Equal(before.UpdatedAt) || len(after.Events) != len(before.Events) {
		t.Errorf("changed from %+v to %+v", before, after)
	}
	e.wantEvents()
}
