package board

import (
	"slices"
	"testing"

	"ilgampan/internal/db"
)

func (e *env) assign(id int64, a db.Assignee) {
	e.t.Helper()
	if d := e.change(id, db.IssueUpdate{Assignee: &a}); d.Assignee != a {
		e.t.Fatalf("assigned to %q, want %q", d.Assignee, a)
	}
}

// agentIssue is an issue that an agent wrote, so it isn't in the inbox.
func (e *env) agentIssue(a db.Assignee) int64 {
	e.t.Helper()
	e.issue() // Makes sure that there is a project.
	return must[IssueDetail](e.t)(e.AgentCreateIssue(e.t.Context(), AgentIssue{Project: "audio", Title: "Blend", Assignee: a})).ID
}

func TestAssignedToTheUser(t *testing.T) {
	e := newEnv(t)
	id := e.issue().ID
	e.step(id, db.StatusOpen, "agent")
	e.assign(id, db.AssigneeHuman)
	e.step(id, db.StatusOpen, "")
	e.note(id)
	e.step(id, db.StatusOpen, "")
	e.review(id)
	e.step(id, db.StatusReview, "human")
	e.note(id)
	e.step(id, db.StatusReview, "human")

	// Agents must hear of every verdict, until one answers.
	for _, v := range []db.Verdict{db.VerdictRed, db.VerdictAmber, db.VerdictGreen} {
		e.review(id)
		status := e.verdict(id, v).Status
		e.step(id, status, "agent")
		e.reply(id, "")
		e.step(id, status, "")
	}

	// The same issue without an assignee follows the old rule.
	e.note(id)
	e.step(id, db.StatusClosed, "")
	e.assign(id, db.AssigneeNobody)
	e.step(id, db.StatusClosed, "agent")

	mine := must[IssueDetail](t)(e.CreateIssue(t.Context(), NewIssue{ProjectID: e.get(id).ProjectID, Title: "Mine", Assignee: db.AssigneeHuman}))
	e.step(mine.ID, db.StatusOpen, "")
}

func TestHandOver(t *testing.T) {
	answers := map[string]func(*env, int64){
		"reply":  func(e *env, id int64) { e.reply(id, "") },
		"review": func(e *env, id int64) { e.review(id) },
		"user":   func(e *env, id int64) { e.assign(id, db.AssigneeHuman) },
		"nobody": func(e *env, id int64) { e.assign(id, db.AssigneeNobody) },
		"agent assigns the user": func(e *env, id int64) {
			must[Posted](e.t)(e.AgentReply(e.t.Context(), id, AgentReply{Body: "Yours", Assignee: new(db.AssigneeHuman)}))
		},
	}
	for name, answer := range answers {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			id := e.agentIssue("")
			e.step(id, db.StatusOpen, "")
			e.assign(id, db.AssigneeAgent)
			e.step(id, db.StatusOpen, "agent")

			// Other changes don't end it, not even the same assignee again.
			e.change(id, db.IssueUpdate{Title: new("New"), Assignee: new(db.AssigneeAgent)})
			e.change(id, db.IssueUpdate{Labels: &[]string{"bug"}, Status: new(db.StatusInProgress)})
			e.step(id, db.StatusInProgress, "agent")

			answer(e, id)
			if slices.Contains(e.inbox(), id) {
				t.Error("still in the inbox")
			}
		})
	}
}

func TestHandOverOfAClosedIssue(t *testing.T) {
	e := newEnv(t)
	id := e.agentIssue("")
	e.change(id, db.IssueUpdate{Status: new(db.StatusClosed)})
	e.assign(id, db.AssigneeAgent)
	e.step(id, db.StatusClosed, "")
	e.change(id, db.IssueUpdate{Status: new(db.StatusOpen)})
	e.step(id, db.StatusOpen, "agent")
	e.change(id, db.IssueUpdate{Status: new(db.StatusClosed)})
	e.step(id, db.StatusClosed, "")

	// A verdict reaches the agent, although it closes the issue.
	e.review(id)
	e.verdict(id, db.VerdictGreen)
	e.step(id, db.StatusClosed, "agent")
}

// Only the user hands issues over. An agent that assigns one to an agent keeps it
// out of the inbox, or every agent would find its own work there.
func TestAgentsAssign(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	id := e.agentIssue(db.AssigneeAgent)
	if a := e.get(id).Assignee; a != db.AssigneeAgent {
		t.Errorf("assigned to %q", a)
	}
	e.step(id, db.StatusOpen, "")
	reply := func(r AgentReply) Posted {
		t.Helper()
		r.Body, r.AgentName = "x", "claude"
		return must[Posted](t)(e.AgentReply(ctx, id, r))
	}
	reply(AgentReply{Assignee: new(db.AssigneeNobody)})
	e.events()
	p := reply(AgentReply{Assignee: new(db.AssigneeAgent), Labels: &[]string{" Bug ", "question", "bug"}})
	if p.Issue.Assignee != db.AssigneeAgent || !slices.Equal(p.Issue.LabelNames(), []string{"bug", "question"}) || p.Issue.WaitingOn != "" {
		t.Errorf("after the reply: %+v", p.Issue)
	}
	e.wantEvents("comment.created note", "issue.changed")
	reply(AgentReply{Assignee: new(db.AssigneeAgent), Labels: &[]string{"question", "bug"}}) // The same again.
	e.wantEvents("comment.created note")
	if p := reply(AgentReply{Labels: &[]string{}}); len(p.Issue.Labels) != 0 || p.Issue.Assignee != db.AssigneeAgent {
		t.Errorf("after removing the labels: %+v", p.Issue)
	}
	e.wantEvents("comment.created note", "issue.changed")
	last := e.get(id).Events
	if got := last[len(last)-1]; got.Kind != db.EventLabelRemoved || got.By != (db.Actor{Author: db.AuthorAgent, AgentName: "claude"}) {
		t.Errorf("history: %+v", got)
	}

	const text = "assignee must be human, agent or empty"
	_, err := e.AgentReply(ctx, id, AgentReply{Body: "x", Assignee: new(db.Assignee("claude"))})
	wantErr(t, err, KindInvalid, text)
	_, err = e.UpdateIssue(ctx, id, edit(db.IssueUpdate{Assignee: new(db.Assignee("me"))}))
	wantErr(t, err, KindInvalid, text)
	_, err = e.Issues(ctx, IssueFilter{Assignee: "user"})
	wantErr(t, err, KindInvalid, text)
	e.wantEvents()
	got := must[[]db.IssueSummary](t)(e.Issues(ctx, IssueFilter{Assignee: db.AssigneeAgent}))
	if len(got) != 1 || got[0].ID != id {
		t.Errorf("assigned to agents: %+v", got)
	}
}
