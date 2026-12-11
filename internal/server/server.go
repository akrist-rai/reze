// Package server is the HTTP layer. It translates web requests into calls to
// the browse and organize packages and translates their results back into
// JSON. It contains no file-system logic of its own.
package server

import (
	"io/fs"
	"log/slog"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"shin/internal/github"
	"shin/internal/index"
	"shin/internal/jobs"
	"shin/internal/ops"
	"shin/internal/safepath"
	"shin/internal/settings"
	"shin/internal/thumb"
	"shin/internal/watch"
	"shin/internal/youtube"
)

// Options are the settings that change how the server behaves.
type Options struct {
	ReadOnly    bool   // refuse every route that changes files
	YouTubeKey  string // optional: enables YouTube search (never sent to the browser)
	GitHubToken string // optional: lets shin list your private repositories (never sent to the browser)
}

// Server holds everything the handlers need. Handlers are methods on it so
// they can reach these fields without global variables.
type Server struct {
	root         *safepath.Root
	log          *slog.Logger
	static       fs.FS // the dashboard's HTML, CSS and JS
	ops          *ops.Store
	thumbs       *thumb.Service
	hub          *watch.Hub
	jobs         *jobs.Manager
	idx          *index.Index
	hashes       *index.Hashes
	prefs        *settings.Store
	yt           *youtube.Client
	gh           *github.Client
	projects     projectCache
	insight      insightState
	reindexMu    sync.Mutex  // guards the two fields below
	reindexTimer *time.Timer // pending rebuild, if any
	indexOn      bool        // set by StartBackground; tests leave it off
	opts         Options
}

// New builds a Server. The static files are passed in rather than imported,
// so tests can supply a tiny fake file system.
func New(root *safepath.Root, log *slog.Logger, static fs.FS, opts Options) *Server {
	data := filepath.Join(root.Dir(), safepath.ReservedDir)
	s := &Server{root: root, log: log, static: static, ops: ops.New(root), hub: watch.NewHub(), jobs: jobs.NewManager(), opts: opts,
		thumbs: thumb.New(filepath.Join(data, "thumbs"), 4),
		prefs:  settings.New(filepath.Join(data, "settings.json")), yt: youtube.New(opts.YouTubeKey), gh: github.New(opts.GitHubToken),
		idx: index.New(filepath.Join(data, "index.gob")), hashes: index.NewHashes(filepath.Join(data, "hashes.gob"))}
	// Any folder change, from anyone, makes the index stale. See scheduleReindex.
	s.hub.OnChange(func(string) { s.scheduleReindex() })
	return s
}

// Handler wires URLs to handler methods and wraps them in middleware.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Since Go 1.22 a pattern may start with an HTTP method and contain
	// named wildcards such as {path...} (which matches slashes too).
	mux.HandleFunc("GET /api/list", s.handleList)
	mux.HandleFunc("GET /api/stats", s.handleStats)
	mux.HandleFunc("GET /api/search", s.handleSearch)
	mux.HandleFunc("GET /api/preview", s.handlePreview)
	mux.HandleFunc("GET /api/index", s.handleIndexStatus)
	mux.HandleFunc("GET /api/thumb", s.handleThumb)
	mux.HandleFunc("GET /api/events", s.handleEvents)
	mux.HandleFunc("GET /api/organize/preview", s.handleOrganizePreview)
	mux.HandleFunc("GET /api/config", s.handleConfig)
	mux.HandleFunc("GET /api/history", s.handleHistory)
	mux.HandleFunc("GET /api/recent", s.handleRecent)

	// Personal settings and YouTube. These change shin's own data folder, not
	// your files, so they stay available in read-only mode.
	mux.HandleFunc("GET /api/settings", s.handleSettingsGet)
	mux.HandleFunc("PUT /api/settings", s.handleSettingsPut)
	mux.HandleFunc("POST /api/youtube/resolve", s.handleYouTubeResolve)
	mux.HandleFunc("GET /api/youtube/search", s.handleYouTubeSearch)

	// Projects and what shin learns from them. These only read.
	mux.HandleFunc("GET /api/projects", s.handleProjects)
	mux.HandleFunc("GET /api/github/repos", s.handleGitHubRepos)
	mux.HandleFunc("POST /api/insight/run", s.handleInsightRun)
	mux.HandleFunc("GET /api/insight/last", s.handleInsightLast)
	mux.HandleFunc("GET /api/insight/related", s.handleInsightRelated)

	// Background jobs. Scanning only reads, so it is allowed in read-only mode.
	mux.HandleFunc("POST /api/duplicates/scan", s.handleDuplicateScan)
	mux.HandleFunc("GET /api/jobs/{id}", s.handleJob)
	mux.HandleFunc("POST /api/jobs/{id}/cancel", s.handleJobCancel)

	// Routes that change files go through s.writable, which refuses them in
	// read-only mode. Wrapping at the route table keeps that rule visible.
	mux.HandleFunc("POST /api/organize/apply", s.writable(s.handleOrganizeApply))
	mux.HandleFunc("POST /api/rename", s.writable(s.handleRename))
	mux.HandleFunc("POST /api/mkdir", s.writable(s.handleMkdir))
	mux.HandleFunc("POST /api/trash", s.writable(s.handleTrash))
	mux.HandleFunc("POST /api/undo", s.writable(s.handleUndo))
	mux.HandleFunc("GET /files/{path...}", s.handleFile)
	mux.Handle("GET /", http.FileServerFS(s.static))

	// The first middleware listed is the outermost one: a request passes
	// through them top to bottom on the way in.
	return chain(mux,
		s.securityHeaders,
		s.logRequests,
		s.recoverPanics,
		s.localHostOnly,
	)
}
