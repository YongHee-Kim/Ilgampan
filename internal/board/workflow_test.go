package board

import (
	"slices"
	"testing"

	"ilgampan/internal/db"
)

// The table in section 5 of the plan, from every status it applies to.
func TestWorkflowTable(t *testing.T) {
	all := []db.Status{db.StatusOpen, db.StatusInProgress, db.StatusReview, db.StatusClosed}
	for _, start := range all {
		at := func(t *testing.T) (*env, int64) {
			e := newEnv(t)
			id := e.issue().ID
			if start == db.StatusReview {
				e.review(id)
			} else {
				must[IssueDetail](t)(e.UpdateIssue(t.Context(), id, edit(db.IssueUpdate{Status: &start})))
			}
			return e, id
		}
		t.Run("review from "+string(start), func(t *testing.T) {
			e, id := at(t)
			if got := e.review(id).Issue.Status; got != db.StatusReview {
				t.Errorf("status %s", got)
			}
		})
		t.Run("note from "+string(start), func(t *testing.T) {
			e, id := at(t)
			e.note(id)
			if got := e.get(id).Status; got != start {
				t.Errorf("status %s", got)
			}
		})
	}
	for verdict, want := range map[db.Verdict]db.Status{
		db.VerdictGreen: db.StatusClosed,
		db.VerdictAmber: db.StatusInProgress,
		db.VerdictRed:   db.StatusInProgress,
	} {
		t.Run(string(verdict), func(t *testing.T) {
			e := newEnv(t)
			id := e.issue().ID
			e.review(id)
			d := e.verdict(id, verdict)
			last := d.Comments[len(d.Comments)-1]
			if d.Status != want || d.LatestVerdict != verdict || last.Kind != db.KindFeedback || last.Author != db.AuthorHuman {
				t.Errorf("unexpected result: %+v", d)
			}
		})
	}
	t.Run("green without text", func(t *testing.T) {
		e := newEnv(t)
		id := e.issue().ID
		r := e.review(id)
		must[IssueDetail](t)(e.PostVerdict(t.Context(), id, NewVerdict{ReviewID: r.Comment.ID, Verdict: db.VerdictGreen}))
	})
}

// step checks the status and who is waited for after each move.
func (e *env) step(id int64, status db.Status, waiting db.WaitingOn) {
	e.t.Helper()
	d := e.get(id)
	if d.Status != status || d.WaitingOn != waiting {
		e.t.Fatalf("status %q waiting on %q, want %q and %q", d.Status, d.WaitingOn, status, waiting)
	}
	if got := slices.Contains(e.inbox(), id); got != (waiting == db.WaitingOnAgent) {
		e.t.Fatalf("in the inbox: %v", got)
	}
}

func TestConversationRequestChanges(t *testing.T) {
	e := newEnv(t)
	id := e.issue().ID
	e.step(id, db.StatusOpen, "agent")
	e.reply(id, db.StatusInProgress)
	e.step(id, db.StatusInProgress, "")
	e.review(id)
	e.step(id, db.StatusReview, "human")
	e.note(id) // A note during a review reaches the agent.
	e.step(id, db.StatusReview, "agent")
	e.verdict(id, db.VerdictRed)
	e.step(id, db.StatusInProgress, "agent")
	e.reply(id, "")
	e.step(id, db.StatusInProgress, "")
	e.review(id)
	e.step(id, db.StatusReview, "human")
	if got := e.get(id).LatestVerdict; got != db.VerdictRed {
		t.Errorf("latest verdict %q, want the last one given", got)
	}

	// Approval stays in the inbox until an agent acknowledges it.
	e.verdict(id, db.VerdictGreen)
	e.step(id, db.StatusClosed, "agent")
	if got := e.reply(id, db.StatusInProgress).Issue.Status; got != db.StatusClosed {
		t.Errorf("a reply reopened the issue: %s", got)
	}
	e.step(id, db.StatusClosed, "")

	// So does a late note.
	e.note(id)
	e.step(id, db.StatusClosed, "agent")
	e.reply(id, db.StatusClosed)
	e.step(id, db.StatusClosed, "")
}

// wantStatusFixed checks that an agent can't take a waiting review out of the
// user's queue, but can still reply.
func (e *env) wantStatusFixed(id int64) {
	e.t.Helper()
	before := e.get(id)
	e.events()
	for _, s := range []db.Status{db.StatusOpen, db.StatusInProgress, db.StatusClosed} {
		_, err := e.AgentReply(e.t.Context(), id, AgentReply{Body: "x", Status: s})
		wantErr(e.t, err, KindConflict, "post a new review instead")
	}
	_, err := e.AgentReply(e.t.Context(), id, AgentReply{Body: "x", Status: db.StatusReview})
	wantErr(e.t, err, KindInvalid, "Use post_review")
	e.wantEvents()
	if after := e.get(id); after.Status != db.StatusReview || after.CommentCount != before.CommentCount {
		e.t.Fatalf("a refused reply changed the issue: %+v", after)
	}
	if got := e.reply(id, "").Issue.Status; got != db.StatusReview {
		e.t.Fatalf("status %s after a plain reply", got)
	}
	e.step(id, db.StatusReview, "human")
}

func TestConversationAmber(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	id := e.issue().ID
	refused := func() {
		t.Helper()
		_, err := e.AgentReply(ctx, id, AgentReply{Body: "Done", Status: db.StatusClosed})
		wantErr(t, err, KindInvalid, "Only the user can close")
	}
	refused()
	e.review(id)
	e.wantStatusFixed(id)
	e.verdict(id, db.VerdictAmber)
	e.step(id, db.StatusInProgress, "agent")

	// A newer review takes the permission away again.
	e.review(id)
	e.wantStatusFixed(id)
	e.verdict(id, db.VerdictRed)
	refused()
	e.review(id)
	e.verdict(id, db.VerdictAmber)

	follow := must[IssueDetail](t)(e.AgentCreateIssue(ctx, AgentIssue{Project: "audio", Title: "Follow-up"}))
	e.step(follow.ID, db.StatusOpen, "")
	e.reply(id, "")
	e.note(id) // Later notes don't change the verdict.
	e.events()
	if got := e.reply(id, db.StatusClosed).Issue.Status; got != db.StatusClosed {
		t.Errorf("status %s", got)
	}
	e.wantEvents("comment.created note", "issue.changed")
	e.step(id, db.StatusClosed, "")
}

func TestUserClosesWithoutReview(t *testing.T) {
	e := newEnv(t)
	id := e.issue().ID
	must[IssueDetail](t)(e.UpdateIssue(t.Context(), id, edit(db.IssueUpdate{Status: new(db.StatusClosed)})))
	e.step(id, db.StatusClosed, "")
}
