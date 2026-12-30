package events

import (
	"encoding/json"
	"sync"
	"testing"
	"time"
)

func TestEventJSONMatchesContract(t *testing.T) {
	for _, tc := range []struct {
		event Event
		want  string
	}{
		{Event{Name: ProjectChanged, ProjectID: 1}, `{"project_id":1}`},
		{Event{Name: IssueChanged, ProjectID: 1, ProjectSlug: "audio", IssueID: 42, IssueNumber: 7}, `{"project_id":1,"project_slug":"audio","issue_id":42,"issue_number":7}`},
		{Event{Name: IssueDeleted, ProjectID: 1, ProjectSlug: "audio", IssueID: 42, IssueNumber: 7}, `{"project_id":1,"project_slug":"audio","issue_id":42,"issue_number":7}`},
		{Event{Name: CommentCreated, ProjectID: 1, ProjectSlug: "audio", IssueID: 42, IssueNumber: 7, Kind: "note"}, `{"project_id":1,"project_slug":"audio","issue_id":42,"issue_number":7,"kind":"note"}`},
	} {
		got, err := json.Marshal(tc.event)
		if err != nil || string(got) != tc.want {
			t.Errorf("%s: got %s, %v; want %s", tc.event.Name, got, err, tc.want)
		}
	}
}

func TestPublishReachesEverySubscriberInOrder(t *testing.T) {
	h := NewHub()
	a, b := h.Subscribe(), h.Subscribe()
	defer a.Close()
	defer b.Close()
	h.Publish(Event{ProjectID: 1})
	h.Publish(Event{ProjectID: 2})
	for _, s := range []*Subscription{a, b} {
		if first, second := <-s.C, <-s.C; first.ProjectID != 1 || second.ProjectID != 2 {
			t.Errorf("got %v then %v", first, second)
		}
	}
}

func TestSlowSubscriberIsDroppedWithoutBlocking(t *testing.T) {
	h := NewHub()
	slow, healthy := h.Subscribe(), h.Subscribe()
	defer healthy.Close()

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range queueSize + 1 {
			h.Publish(Event{ProjectID: int64(i)})
			if e := <-healthy.C; e.ProjectID != int64(i) {
				t.Errorf("healthy subscriber got %d, want %d", e.ProjectID, i)
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Publish blocked on a slow subscriber")
	}

	received := 0
	for range slow.C { // Ends only if the channel was closed.
		received++
	}
	if received != queueSize {
		t.Errorf("slow subscriber received %d events, want %d", received, queueSize)
	}
	if len(h.subs) != 1 {
		t.Errorf("hub still holds %d subscribers, want 1", len(h.subs))
	}
	slow.Close() // Closing after being dropped must not panic.
}

func TestClose(t *testing.T) {
	h := NewHub()
	s := h.Subscribe()
	s.Close()
	s.Close()
	if len(h.subs) != 0 {
		t.Error("a closed subscription is still held")
	}

	s = h.Subscribe()
	h.Close()
	h.Close()
	if _, open := <-s.C; open {
		t.Error("closing the hub left a subscription open")
	}
	s.Close()
	h.Publish(Event{})
	if _, open := <-h.Subscribe().C; open {
		t.Error("subscribing to a closed hub gave an open channel")
	}
}

func TestConcurrentUse(t *testing.T) {
	h := NewHub()
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			for range 200 {
				s := h.Subscribe()
				h.Publish(Event{})
				<-s.C
				s.Close()
			}
		})
	}
	wg.Wait()
	if len(h.subs) != 0 {
		t.Errorf("%d subscribers left over", len(h.subs))
	}
}
