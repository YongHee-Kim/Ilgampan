package board

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ilgampan/internal/db"
)

func TestVerdictReachesOnlyTheReviewersSession(t *testing.T) {
	e := newEnv(t)
	var got []Answered
	e.Board.answered = func(a Answered) { got = append(got, a) }
	id := e.issue().ID
	post := func(session string) {
		t.Helper()
		must[Posted](t)(e.postReview(t.Context(), id, AgentReview{AgentName: "claude", SessionID: session, Summary: "Look"}))
	}
	want := func(sessions ...string) {
		t.Helper()
		var have []string
		for _, a := range got {
			have = append(have, a.SessionID)
		}
		if !slices.Equal(have, sessions) {
			t.Fatalf("woke %q, want %q", have, sessions)
		}
	}

	post("one")
	e.note(id)
	e.reply(id, "")
	want() // Only a verdict wakes anyone.
	e.verdict(id, db.VerdictRed)
	want("one")
	if i := e.get(id); got[0] != (Answered{"one", i.ProjectSlug, i.Number}) {
		t.Errorf("got %+v", got[0])
	}

	post("") // Another agent that gives no session mustn't wake the first.
	e.verdict(id, db.VerdictAmber)
	want("one")

	post("one")
	post(" orca_session_id:codex_358a_4a8a ") // Replaces the review that waits.
	e.verdict(id, db.VerdictGreen)
	want("one", "codex_358a_4a8a")

	// A verdict that is refused wakes nobody.
	latest := e.get(id).Comments
	if _, err := e.PostVerdict(t.Context(), id, NewVerdict{ReviewID: latest[len(latest)-2].ID, Verdict: db.VerdictGreen}); err == nil {
		t.Error("a closed issue took a verdict")
	}
	want("one", "codex_358a_4a8a")
}

func TestSessionIDIsChecked(t *testing.T) {
	e := newEnv(t)
	id := e.issue().ID
	for _, session := range []string{"--now", "a b", "a\nb", "$ORCA_AGENT_SESSION_ID", "%ORCA%", "한글", strings.Repeat("a", 101), filepath.Join("a", "b")} {
		_, err := e.postReview(t.Context(), id, AgentReview{SessionID: session, Summary: "Look"})
		wantErr(t, err, KindInvalid, "ORCA_AGENT_SESSION_ID")
	}
}
