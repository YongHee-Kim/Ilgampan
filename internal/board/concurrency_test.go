package board

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"ilgampan/internal/db"
)

// race runs all functions at the same moment and returns their errors.
func race(fns ...func() error) []error {
	errs := make([]error, len(fns))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, fn := range fns {
		wg.Go(func() {
			<-start
			errs[i] = fn()
		})
	}
	close(start)
	wg.Wait()
	return errs
}

// oneWins checks that exactly one call succeeded, and why the others didn't.
func oneWins(t *testing.T, errs []error, kind Kind, text string) {
	t.Helper()
	won := 0
	for _, err := range errs {
		if err == nil {
			won++
		} else {
			wantErr(t, err, kind, text)
		}
	}
	if won != 1 {
		t.Fatalf("%d calls succeeded, want 1", won)
	}
}

func TestTwoVerdictsAtOnce(t *testing.T) {
	e := newEnv(t)
	id := e.issue().ID
	for range 20 {
		review := e.review(id).Comment.ID
		before := e.get(id).CommentCount
		answer := func(v db.Verdict) func() error {
			return func() error {
				_, err := e.PostVerdict(context.Background(), id, NewVerdict{ReviewID: review, Verdict: v, Body: "x"})
				return err
			}
		}
		oneWins(t, race(answer(db.VerdictGreen), answer(db.VerdictRed), answer(db.VerdictAmber)), KindConflict, "no longer in review")
		if got := e.get(id).CommentCount; got != before+1 {
			t.Fatalf("%d comments added, want 1", got-before)
		}
	}
}

func TestVerdictWhileReviewArrives(t *testing.T) {
	e := newEnv(t)
	id := e.issue().ID
	path := e.file("a.wav", 10)
	for range 20 {
		old := e.review(id).Comment.ID
		errs := race(func() error {
			_, err := e.PostVerdict(context.Background(), id, NewVerdict{ReviewID: old, Verdict: db.VerdictGreen})
			return err
		}, func() error {
			_, err := e.AgentPostReview(context.Background(), id, AgentReview{Attachments: []LocalFile{{Path: path}}})
			return err
		})
		if errs[1] != nil {
			t.Fatal(errs[1])
		}
		// The new review is waiting in any case. The verdict came either before
		// it or not at all.
		d := e.get(id)
		last := d.Comments[len(d.Comments)-1]
		if d.Status != db.StatusReview || last.Kind != db.KindReviewRequest {
			t.Fatalf("status %s, last comment %s", d.Status, last.Kind)
		}
		if errs[0] != nil {
			wantErr(t, errs[0], KindConflict, "isn't the latest review")
		}
	}
	e.wantAgreement()
}

func TestDraftIsClaimedOnce(t *testing.T) {
	e := newEnv(t)
	id := e.issue().ID
	for range 10 {
		draft := e.draft(id, "a.png").ID
		claim := func() error {
			_, err := e.AddNote(context.Background(), id, NewNote{AttachmentIDs: []int64{draft}})
			return err
		}
		oneWins(t, race(claim, claim, claim), KindInvalid, "isn't a draft")
	}
}

func TestSlugIsUsedOnce(t *testing.T) {
	e := newEnv(t)
	create := func() error {
		_, err := e.CreateProject(context.Background(), db.NewProject{Slug: "audio", Name: "x"})
		return err
	}
	oneWins(t, race(create, create, create, create), KindConflict, "already in use")
}

// Failed saves give their ids back. Undoing them must never touch the files
// that other uploads have stored under the same ids by then.
func TestFailedUploadsAmongOthers(t *testing.T) {
	e := newEnv(t)
	id := e.issue().ID
	e.exec(failCommit)
	fns := []func() error{}
	for i := range 40 {
		name := "bad.wav"
		if i%2 == 0 {
			name = fmt.Sprintf("good%d.wav", i)
		}
		fns = append(fns, func() error {
			_, err := e.Upload(context.Background(), id, Upload{Filename: name}, strings.NewReader(name))
			return err
		})
	}
	for i, err := range race(fns...) {
		if (err == nil) != (i%2 == 0) {
			t.Errorf("upload %d: %v", i, err)
		}
	}
	if got := e.get(id).AttachmentCount; got != 20 {
		t.Errorf("%d attachments, want 20", got)
	}
	e.wantAgreement()
}

func TestDeleteProjectDuringUploads(t *testing.T) {
	e := newEnv(t)
	for range 10 {
		p := e.project("audio")
		id := e.issue().ID
		fns := []func() error{func() error { return e.DeleteProject(context.Background(), p.ID) }}
		for range 6 {
			fns = append(fns, func() error {
				_, err := e.Upload(context.Background(), id, Upload{Filename: "a.wav"}, strings.NewReader("x"))
				return err
			})
		}
		for i, err := range race(fns...) {
			if err != nil {
				if i == 0 {
					t.Fatal(err)
				}
				wantErr(t, err, KindNotFound, "no issue")
			}
		}
		e.wantTree()
	}
}
