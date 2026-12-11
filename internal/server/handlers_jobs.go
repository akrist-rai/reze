package server

import (
	"context"
	"net/http"

	"shin/internal/dupes"
	"shin/internal/jobs"
)

// handleDuplicateScan starts a background scan: POST /api/duplicates/scan {"path": "photos"}
// It answers at once with {"id": "..."}; poll GET /api/jobs/{id} for progress.
func (s *Server) handleDuplicateScan(w http.ResponseWriter, r *http.Request) {
	var body struct{ Path string }
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, err)
		return
	}
	// Check the folder now, so a bad path is an immediate error and not a failed job.
	if _, err := s.root.Resolve(body.Path); err != nil {
		s.fail(w, err)
		return
	}

	id := s.jobs.Start("duplicates", func(ctx context.Context, report jobs.Reporter) (any, error) {
		groups, err := dupes.FindWith(ctx, s.root, body.Path, s.hashes, func(p dupes.Progress) { report(p.Stage, p.Done, p.Total) })
		if saveErr := s.hashes.Save(); saveErr != nil {
			s.log.Warn("save hash cache", "error", saveErr) // only slows the next scan
		}
		if err != nil {
			return nil, err
		}
		return groups, nil
	})
	writeJSON(w, http.StatusAccepted, map[string]string{"id": id})
}

// handleJob reports on a background job: GET /api/jobs/{id}
func (s *Server) handleJob(w http.ResponseWriter, r *http.Request) {
	snap, err := s.jobs.Get(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

// handleJobCancel asks a job to stop: POST /api/jobs/{id}/cancel
func (s *Server) handleJobCancel(w http.ResponseWriter, r *http.Request) {
	if err := s.jobs.Cancel(r.PathValue("id")); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
