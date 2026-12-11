package server

import (
	"net/http"
	"sort"
	"strconv"

	"shin/internal/browse"
	"shin/internal/settings"
	"shin/internal/youtube"
)

// The handlers here feed the start page.

// handleRecent lists the most recently changed files: GET /api/recent?limit=8
func (s *Server) handleRecent(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 50 {
		limit = 8
	}
	if s.idx.Status().Ready {
		writeJSON(w, http.StatusOK, s.idx.Recent(limit))
		return
	}
	// The index is still building (first start): answer from a direct walk.
	all, err := browse.All(r.Context(), s.root)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, newestFiles(all, limit))
}

func sortNewestFirst(entries []browse.Entry) {
	sort.Slice(entries, func(i, j int) bool { return entries[i].Modified.After(entries[j].Modified) })
}

// newestFiles picks the newest files out of a list of entries.
func newestFiles(all []browse.Entry, limit int) []browse.Entry {
	files := make([]browse.Entry, 0, len(all))
	for _, e := range all {
		if !e.IsDir {
			files = append(files, e)
		}
	}
	sortNewestFirst(files)
	if len(files) > limit {
		files = files[:limit]
	}
	return files
}

// handleSettingsGet returns the saved settings: GET /api/settings
func (s *Server) handleSettingsGet(w http.ResponseWriter, r *http.Request) {
	prefs, err := s.prefs.Load()
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, settingsResponse{Settings: prefs, YouTubeSearch: s.yt.HasKey()})
}

// settingsResponse is the settings plus a flag telling the page whether YouTube
// search is configured. The key itself never leaves the server.
type settingsResponse struct {
	settings.Settings
	YouTubeSearch bool `json:"youtubeSearch"`
}

// handleSettingsPut replaces the settings: PUT /api/settings (a full settings document).
func (s *Server) handleSettingsPut(w http.ResponseWriter, r *http.Request) {
	var in settings.Settings
	if err := decodeJSON(w, r, &in); err != nil {
		s.fail(w, err)
		return
	}
	saved, err := s.prefs.Save(in)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, settingsResponse{Settings: saved, YouTubeSearch: s.yt.HasKey()})
}

// handleYouTubeResolve turns a pasted link into a video: POST /api/youtube/resolve {"url": "..."}
func (s *Server) handleYouTubeResolve(w http.ResponseWriter, r *http.Request) {
	var body struct{ URL string }
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, err)
		return
	}
	id, ok := youtube.ParseID(body.URL)
	if !ok {
		s.fail(w, youtube.ErrBadLink)
		return
	}
	video, err := s.yt.Resolve(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, video)
}

// handleYouTubeSearch searches YouTube: GET /api/youtube/search?q=lofi
func (s *Server) handleYouTubeSearch(w http.ResponseWriter, r *http.Request) {
	videos, err := s.yt.Search(r.Context(), r.URL.Query().Get("q"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, videos)
}
