package server

import (
	"net/http"
	"path"
	"path/filepath"

	"shin/internal/ops"
)

// The handlers in this file change files. Each one parses a tiny JSON body,
// calls the ops package, and returns the journal record it produced.

// writable wraps a handler so it refuses to run in read-only mode.
// A function that takes a handler and returns a handler is the same
// pattern as the middleware in middleware.go, applied to one route.
func (s *Server) writable(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.opts.ReadOnly {
			writeJSON(w, http.StatusForbidden, errorBody{"shin is running in read-only mode"})
			return
		}
		next(w, r)
	}
}

// handleConfig tells the browser which features are switched on: GET /api/config
func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"readOnly": s.opts.ReadOnly})
}

// handleHistory lists recent changes, newest first: GET /api/history
func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	records, err := s.ops.History(50)
	if err != nil {
		s.fail(w, err)
		return
	}
	if records == nil {
		records = []ops.Record{} // send [] rather than null
	}
	writeJSON(w, http.StatusOK, map[string]any{"records": records})
}

// handleRename: POST /api/rename {"path": "a/b.txt", "name": "c.txt"}
func (s *Server) handleRename(w http.ResponseWriter, r *http.Request) {
	var body struct{ Path, Name string }
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, err)
		return
	}
	s.respond(w)(s.ops.Rename(body.Path, body.Name))
}

// handleMkdir: POST /api/mkdir {"path": "parent/folder", "name": "new"}
func (s *Server) handleMkdir(w http.ResponseWriter, r *http.Request) {
	var body struct{ Path, Name string }
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, err)
		return
	}
	s.respond(w)(s.ops.Mkdir(body.Path, body.Name))
}

// handleTrash: POST /api/trash {"path": "a/b.txt"}. Moves to the trash; never deletes.
func (s *Server) handleTrash(w http.ResponseWriter, r *http.Request) {
	var body struct{ Path string }
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, err)
		return
	}
	s.respond(w)(s.ops.Trash(body.Path))
}

// handleUndo: POST /api/undo {"id": "..."}; an empty id undoes the latest change.
func (s *Server) handleUndo(w http.ResponseWriter, r *http.Request) {
	var body struct{ ID string }
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, err)
		return
	}
	s.respond(w)(s.ops.Undo(body.ID))
}

// respond returns a function that accepts the (record, error) pair every ops
// call produces and writes the matching response. It lets each handler end
// in one line.
func (s *Server) respond(w http.ResponseWriter) func(ops.Record, error) {
	return func(rec ops.Record, err error) {
		if err != nil {
			s.fail(w, err)
			return
		}
		s.notify(rec)
		writeJSON(w, http.StatusOK, rec)
	}
}

// notify wakes the live-update streams of every folder a change touched, so
// open pages refresh at once instead of waiting for the next poll.
func (s *Server) notify(rec ops.Record) {
	touch := func(rel string) {
		s.hub.Notify(filepath.Join(s.root.Dir(), filepath.FromSlash(path.Dir(rel))))
	}
	for _, m := range rec.Moves {
		touch(m.From)
		touch(m.To)
	}
	for _, c := range rec.Created {
		touch(c)
	}
}
