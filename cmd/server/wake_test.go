package main

import (
	"context"
	"errors"
	"slices"
	"testing"

	"ilgampan/internal/board"
)

func TestWakeAgent(t *testing.T) {
	a := board.Answered{SessionID: "0af475af-1822", ProjectSlug: "akbo", IssueNumber: 7}
	for _, fail := range []error{nil, errors.New("no such agent")} {
		var sent []string
		var notices []reviewNotice
		wakeAgent(a, func(_ context.Context, session, message string) error {
			sent = append(sent, session, message)
			return fail
		}, func(n reviewNotice) error {
			notices = append(notices, n)
			return nil
		})
		if len(sent) != 2 || sent[0] != a.SessionID {
			t.Fatalf("sent %q, want one message to the session", sent)
		}
		if want := "Ilgampan: the user answered your review of akbo #7."; sent[1] != want {
			t.Errorf("the message is %q, want %q", sent[1], want)
		}
		if want := fail != nil; (len(notices) == 1) != want {
			t.Errorf("after %v: notices %+v", fail, notices)
		} else if want && parseOpenHash(notices[0].LaunchURI) != "#/issues/akbo/7" {
			t.Errorf("the notice opens %q", notices[0].LaunchURI)
		}
	}
}

func TestOrcaError(t *testing.T) {
	exit := errors.New("exit status 1")
	for _, c := range []struct{ stdout, stderr, want string }{
		{`{"ok":false,"error":{"code":"agent_unknown","message":"No agent x on this Orca."}}`, "", "exit status 1: No agent x on this Orca."},
		{"", " Orca isn't running\n", "exit status 1: Orca isn't running"},
		{"", "", "exit status 1"},
	} {
		if err := orcaError(exit, []byte(c.stdout), c.stderr); err.Error() != c.want || !errors.Is(err, exit) {
			t.Errorf("got %q, want %q", err, c.want)
		}
	}
}

func TestWithoutOrca(t *testing.T) {
	got := withoutOrca([]string{"PATH=x", "ORCA_AGENT_SESSION_ID=1", "orca_environment=2", "NOT_ORCA_X=3"})
	if want := []string{"PATH=x", "NOT_ORCA_X=3"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
