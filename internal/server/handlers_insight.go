package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"shin/internal/insight"
	"shin/internal/jobs"
	"shin/internal/safepath"
)

// errNoAnalysis is returned by "related files" before any analysis has run.
var errNoAnalysis = errors.New("run the analysis first")

// insightState holds the last analysis. The model (needed for "similar
// files") lives in memory only; the report is also saved to disk so the page
// can show it again after a restart.
type insightState struct {
	mu     sync.RWMutex
	model  *insight.Model
	report *insight.Report
}

func (s *Server) insightFile() string {
	return filepath.Join(s.root.Dir(), safepath.ReservedDir, "insight.json")
}

// handleInsightRun starts the analysis in the background: POST /api/insight/run
// Poll GET /api/jobs/{id}; the finished job's result is the report.
func (s *Server) handleInsightRun(w http.ResponseWriter, r *http.Request) {
	id := s.jobs.Start("insight", func(ctx context.Context, report jobs.Reporter) (any, error) {
		found, err := s.discoverProjects(ctx)
		if err != nil {
			return nil, err
		}
		sources := make([]insight.Source, 0, len(found))
		for _, p := range found {
			sources = append(sources, insight.Source{Label: p.Name, Dir: p.Dir, Prefix: p.Path})
		}
		progress := func(stage string, done, total int) { report(stage, done, total) }

		docs, skipped, err := insight.Load(ctx, sources, progress)
		if err != nil {
			return nil, err
		}
		model, rep, err := insight.Analyze(ctx, docs, progress)
		rep.Skipped = skipped
		if err != nil {
			return nil, err
		}
		s.insight.mu.Lock()
		s.insight.model, s.insight.report = model, &rep
		s.insight.mu.Unlock()
		if saveErr := saveJSON(s.insightFile(), rep); saveErr != nil {
			s.log.Warn("save insight report", "error", saveErr) // only means it will not survive a restart
		}
		return rep, nil
	})
	writeJSON(w, http.StatusAccepted, map[string]string{"id": id})
}

// handleInsightLast returns the most recent report, or null: GET /api/insight/last
func (s *Server) handleInsightLast(w http.ResponseWriter, r *http.Request) {
	s.insight.mu.RLock()
	rep := s.insight.report
	s.insight.mu.RUnlock()
	if rep == nil {
		var saved insight.Report
		if data, err := os.ReadFile(s.insightFile()); err == nil && json.Unmarshal(data, &saved) == nil {
			rep = &saved
		}
	}
	writeJSON(w, http.StatusOK, rep) // a nil pointer is written as null
}

// handleInsightRelated finds files similar to one file: GET /api/insight/related?path=...&k=5
func (s *Server) handleInsightRelated(w http.ResponseWriter, r *http.Request) {
	s.insight.mu.RLock()
	model := s.insight.model
	s.insight.mu.RUnlock()
	if model == nil {
		s.fail(w, errNoAnalysis)
		return
	}
	k, _ := strconv.Atoi(r.URL.Query().Get("k"))
	if k <= 0 || k > 20 {
		k = 5
	}
	related, err := model.Related(r.URL.Query().Get("path"), k)
	if err != nil {
		s.fail(w, err)
		return
	}
	if related == nil {
		related = []insight.Related{}
	}
	writeJSON(w, http.StatusOK, related)
}

// saveJSON writes v to file atomically: a half-written file is never visible.
func saveJSON(file string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), "tmp-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}
