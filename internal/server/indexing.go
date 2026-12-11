package server

import (
	"context"
	"net/http"
	"time"
)

// reindexDelay waits for changes to settle before rebuilding, so a burst of
// changes (organizing 500 files) causes one rebuild, not 500.
const reindexDelay = 2 * time.Second

// StartBackground loads the saved search index and hash cache, then
// rebuilds the index so it is up to date. main calls it once at start-up.
// Searches work from the saved index while the rebuild runs.
func (s *Server) StartBackground(ctx context.Context) {
	for _, load := range []func() error{s.idx.Load, s.hashes.Load} {
		if err := load(); err != nil {
			s.log.Warn("ignoring unreadable cache", "error", err) // a damaged cache is only a cache
		}
	}
	s.reindexMu.Lock()
	s.indexOn = true
	s.reindexMu.Unlock()
	go s.BuildIndex(ctx)
}

// BuildIndex rebuilds the search index now and waits for it to finish.
func (s *Server) BuildIndex(ctx context.Context) {
	start := time.Now()
	if err := s.idx.Build(ctx, s.root); err != nil {
		s.log.Warn("index build failed", "error", err)
		return
	}
	s.log.Info("search index ready", "entries", s.idx.Status().Entries, "took", time.Since(start).Round(time.Millisecond))
}

// scheduleReindex is called whenever a folder changes. It restarts a short
// timer; only when changes stop for reindexDelay does the rebuild run.
func (s *Server) scheduleReindex() {
	s.reindexMu.Lock()
	defer s.reindexMu.Unlock()
	if !s.indexOn {
		return
	}
	if s.reindexTimer != nil {
		s.reindexTimer.Stop()
	}
	s.reindexTimer = time.AfterFunc(reindexDelay, func() { s.BuildIndex(context.Background()) })
}

// handleIndexStatus says whether instant search is ready: GET /api/index
func (s *Server) handleIndexStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.idx.Status())
}
