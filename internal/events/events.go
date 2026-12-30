// Package events passes change notifications from the board to open browser tabs.
package events

import "sync"

// The event names in the API contract.
const (
	ProjectChanged    = "project.changed"
	IssueChanged      = "issue.changed"
	IssueDeleted      = "issue.deleted"
	CommentCreated    = "comment.created"
	AttachmentCreated = "attachment.created"
)

// Event says what changed. Its JSON form is the SSE data line; Name is sent
// separately on the SSE event line.
type Event struct {
	Name      string `json:"-"`
	ProjectID int64  `json:"project_id"`

	// These are not set on ProjectChanged.
	ProjectSlug string `json:"project_slug,omitempty"`
	IssueID     int64  `json:"issue_id,omitempty"`
	IssueNumber int64  `json:"issue_number,omitempty"` // Within the project

	Kind string `json:"kind,omitempty"` // The comment kind. Only set on CommentCreated.
}

// queueSize is how many events a subscriber may fall behind.
const queueSize = 64

// Hub sends every published event to every subscriber.
type Hub struct {
	mu     sync.Mutex
	subs   map[*Subscription]struct{}
	closed bool
}

func NewHub() *Hub {
	return &Hub{subs: make(map[*Subscription]struct{})}
}

// Subscription receives events until C is closed. That happens when either
// side calls Close, or when the subscriber falls too far behind.
type Subscription struct {
	C   <-chan Event
	c   chan Event
	hub *Hub
}

// Publish never blocks. A subscriber whose queue is full is dropped rather than
// silently missing an event: the browser reconnects and refetches everything.
func (h *Hub) Publish(e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs {
		select {
		case s.c <- e:
		default:
			h.remove(s)
		}
	}
}

// Subscribe starts receiving events. The caller must Close the subscription.
// After the hub is closed, C is already closed.
func (h *Hub) Subscribe() *Subscription {
	c := make(chan Event, queueSize)
	s := &Subscription{C: c, c: c, hub: h}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		close(c)
	} else {
		h.subs[s] = struct{}{}
	}
	return s
}

// Close ends every subscription, so that open SSE streams finish when the
// server shuts down. Publishing afterwards does nothing.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for s := range h.subs {
		h.remove(s)
	}
}

// Close stops the subscription. It is safe to call more than once.
func (s *Subscription) Close() {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	s.hub.remove(s)
}

// remove needs h.mu. Every send also holds it, so the channel is closed exactly
// once and never while something is sending to it.
func (h *Hub) remove(s *Subscription) {
	if _, ok := h.subs[s]; ok {
		delete(h.subs, s)
		close(s.c)
	}
}
