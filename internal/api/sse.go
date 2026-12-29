package api

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"ilgampan/internal/events"
)

const (
	defaultHeartbeat = 25 * time.Second
	// sseWriteTimeout frees the stream of a browser that stops reading without
	// disconnecting. The server itself has no write timeout.
	sseWriteTimeout = 10 * time.Second
)

// streamEvents serves GET /api/events. It ends when the client leaves, falls
// too far behind, or the hub is closed at shutdown.
func streamEvents(hub *events.Hub, heartbeat time.Duration) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == http.MethodHead { // GET patterns also match HEAD.
			return
		}

		// Subscribe before answering, so nothing is missed once the client
		// knows it is connected.
		sub := hub.Subscribe()
		defer sub.Close()

		rc := http.NewResponseController(w)
		send := func(text string) bool {
			// Not every ResponseWriter has deadlines. Streaming works without.
			_ = rc.SetWriteDeadline(time.Now().Add(sseWriteTimeout))
			defer rc.SetWriteDeadline(time.Time{})
			if _, err := w.Write([]byte(text)); err != nil {
				return false
			}
			return rc.Flush() == nil
		}

		if !send(": connected\n\n") {
			return
		}
		ticker := time.NewTicker(heartbeat)
		defer ticker.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-ticker.C:
				if !send(": heartbeat\n\n") {
					return
				}
			case e, ok := <-sub.C:
				if !ok {
					return
				}
				data, err := json.Marshal(e)
				if err != nil {
					log.Printf("encoding event %s: %v", e.Name, err)
					return
				}
				if !send(fmt.Sprintf("event: %s\ndata: %s\n\n", e.Name, data)) {
					return
				}
			}
		}
	}
}
