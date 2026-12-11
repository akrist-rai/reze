package server

import (
	"fmt"
	"net/http"
	"time"
)

// heartbeat keeps an idle stream alive: proxies and browsers close
// connections that stay silent for too long.
const heartbeat = 25 * time.Second

// handleEvents streams "something changed" messages for one folder, using
// Server-Sent Events (SSE): GET /api/events?path=photos
//
// SSE is just a long-lived HTTP response with Content-Type text/event-stream.
// The browser's built-in EventSource reconnects by itself if the connection
// drops, so this handler is short.
func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	dir, err := s.root.Resolve(r.URL.Query().Get("path"))
	if err != nil {
		s.fail(w, err)
		return
	}

	// ResponseController finds the Flush method even through our logging wrapper.
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no") // ask nginx not to hold the stream back
	fmt.Fprint(w, "retry: 3000\n\n")          // if the stream drops, reconnect after 3 seconds
	if err := rc.Flush(); err != nil {
		return
	}

	// r.Context() ends when the browser goes away, which also removes our
	// subscription from the hub.
	changes := s.hub.Watch(r.Context(), dir)
	tick := time.NewTicker(heartbeat)
	defer tick.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-changes:
			fmt.Fprint(w, "event: changed\ndata: {}\n\n")
		case <-tick.C:
			fmt.Fprint(w, ": keep-alive\n\n") // a line starting with ":" is a comment
		}
		if err := rc.Flush(); err != nil {
			return
		}
	}
}
