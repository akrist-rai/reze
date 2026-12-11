package server

import (
	"context"
	"net/http"
	"sync"
	"time"

	"shin/internal/projects"
)

// projectCache remembers the project list for a short while. Finding projects
// walks folders, and the start page asks every time it is shown.
type projectCache struct {
	mu   sync.Mutex
	at   time.Time
	list []projects.Project
}

const projectCacheFor = 20 * time.Second

func (s *Server) discoverProjects(ctx context.Context) ([]projects.Project, error) {
	s.projects.mu.Lock()
	defer s.projects.mu.Unlock()
	if s.projects.list != nil && time.Since(s.projects.at) < projectCacheFor {
		return s.projects.list, nil
	}
	list, err := projects.Discover(ctx, s.root)
	if err != nil {
		return nil, err
	}
	s.projects.list, s.projects.at = list, time.Now()
	return list, nil
}

// handleProjects lists the git projects inside the shared folder: GET /api/projects
func (s *Server) handleProjects(w http.ResponseWriter, r *http.Request) {
	list, err := s.discoverProjects(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// handleGitHubRepos lists your repositories on GitHub: GET /api/github/repos
// The user name comes from the saved settings, never from the request, so the
// page cannot be used to make the server look up arbitrary accounts.
func (s *Server) handleGitHubRepos(w http.ResponseWriter, r *http.Request) {
	prefs, err := s.prefs.Load()
	if err != nil {
		s.fail(w, err)
		return
	}
	if prefs.GitHub == "" {
		writeJSON(w, http.StatusOK, map[string]any{"configured": false, "user": "", "repos": []any{}})
		return
	}
	repos, err := s.gh.Repos(r.Context(), prefs.GitHub)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"configured": true, "user": prefs.GitHub, "repos": repos})
}
