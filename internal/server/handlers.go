package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"shin/internal/browse"
	"shin/internal/category"
	"shin/internal/github"
	"shin/internal/insight"
	"shin/internal/jobs"
	"shin/internal/ops"
	"shin/internal/organize"
	"shin/internal/preview"
	"shin/internal/safepath"
	"shin/internal/settings"
	"shin/internal/thumb"
	"shin/internal/youtube"
)

// errBadRequest marks mistakes made by the client (wrong input), as opposed
// to failures on our side. The error helper turns it into a 400.
var errBadRequest = errors.New("bad request")

// maxBodyBytes caps how much JSON a client may send us.
const maxBodyBytes = 1 << 20 // 1 MiB

// maxSearchResults caps the number of search hits returned.
const maxSearchResults = 200

// --- Response shapes ---------------------------------------------------

type errorBody struct {
	Error string `json:"error"`
}

// listResponse is one page of a folder (see browse.Page).
type listResponse struct {
	Path string `json:"path"`
	browse.Page
}

type planResponse struct {
	Path  string          `json:"path"`
	Moves []organize.Move `json:"moves"`
}

// previewResponse is what the viewer needs to know about one file.
// Text is only filled in for text files (a pointer, so it can be omitted).
type previewResponse struct {
	Name     string               `json:"name"`
	Path     string               `json:"path"`
	Kind     preview.Kind         `json:"kind"`
	MIME     string               `json:"mime"`
	Size     int64                `json:"size"`
	Modified time.Time            `json:"modified"`
	Text     *preview.TextContent `json:"text,omitempty"`
	Image    *preview.ImageInfo   `json:"image,omitempty"` // pixel size, when we can read it
}

// --- Handlers ----------------------------------------------------------

// handleList returns one page of a folder:
//
//	GET /api/list?path=photos&sort=newest&category=Images&limit=200&cursor=...
//
// Only path is required. Send back the "next" value of a response as the
// cursor to get the following page.
func (s *Server) handleList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit")) // a missing or bad number is 0, meaning "default"

	page, err := browse.ListPage(s.root, q.Get("path"), browse.Query{
		Sort:     q.Get("sort"),
		Category: category.Category(q.Get("category")),
		Limit:    limit,
		Cursor:   q.Get("cursor"),
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, listResponse{Path: q.Get("path"), Page: page})
}

// handleStats returns totals for the whole tree: GET /api/stats
func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	// r.Context() is cancelled if the browser disconnects, which aborts the walk.
	stats, err := browse.Summarize(r.Context(), s.root)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

// handleSearch finds files by name: GET /api/search?q=invoice
func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query().Get("q")

	// Use the in-memory index when it is ready; before that (first start-up)
	// fall back to walking the disk, which gives the same kind of answer.
	if s.idx.Status().Ready {
		writeJSON(w, http.StatusOK, s.idx.Search(query, maxSearchResults))
		return
	}
	results, err := browse.Search(r.Context(), s.root, query, maxSearchResults)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, results)
}

// handleOrganizePreview shows what organizing a folder would do, without
// doing it: GET /api/organize/preview?path=downloads
func (s *Server) handleOrganizePreview(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")

	moves, err := organize.BuildPlan(s.root, path)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, planResponse{Path: path, Moves: moves})
}

// handleOrganizeApply organizes a folder for real: POST /api/organize/apply
// with a JSON body like {"path": "downloads"}.
//
// The client sends only the folder, never the list of moves. The server
// rebuilds the plan itself, so a forged request cannot ask us to move
// arbitrary files.
func (s *Server) handleOrganizeApply(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, err)
		return
	}

	plan, err := organize.BuildPlan(s.root, body.Path)
	if err != nil {
		s.fail(w, err)
		return
	}
	report := organize.Apply(s.root, plan)

	// Journal the whole organize run as ONE step, so a single Undo reverses it.
	resp := applyResponse{Report: report}
	if len(report.Moved) > 0 {
		moves := make([]ops.Move, len(report.Moved))
		for i, m := range report.Moved {
			moves[i] = ops.Move{From: m.From, To: m.To}
		}
		summary := fmt.Sprintf("Organized %d files", len(moves))
		if rec, err := s.ops.RecordMoves(ops.KindOrganize, summary, moves); err != nil {
			s.log.Error("journal organize", "error", err) // the files did move; only undo is lost
		} else {
			resp.RecordID = rec.ID
			s.notify(rec)
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// applyResponse is the organize report plus the id of its journal entry.
type applyResponse struct {
	organize.Report
	RecordID string `json:"recordId,omitempty"`
}

// handlePreview describes one file for the viewer: GET /api/preview?path=a/b.txt
// Images, video, audio and PDFs are then streamed from /files/...; for text
// files the first part of the content is included here directly.
func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	full, err := s.root.Resolve(r.URL.Query().Get("path"))
	if err != nil {
		s.fail(w, err)
		return
	}
	info, err := os.Stat(full)
	if err != nil {
		s.fail(w, err)
		return
	}
	if info.IsDir() {
		s.fail(w, fmt.Errorf("%w: that is a folder, not a file", errBadRequest))
		return
	}

	kind, err := preview.Detect(full)
	if err != nil {
		s.fail(w, err)
		return
	}

	resp := previewResponse{
		Name:     info.Name(),
		Path:     s.root.Rel(full),
		Kind:     kind,
		MIME:     mimeFor(info.Name()),
		Size:     info.Size(),
		Modified: info.ModTime(),
	}
	if kind == preview.Text {
		text, err := preview.ReadText(full)
		if err != nil {
			s.fail(w, err)
			return
		}
		resp.Text = &text
	}
	if kind == preview.Image {
		if dims, ok := preview.ReadImageInfo(full); ok {
			resp.Image = &dims
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleThumb sends a small JPEG of an image: GET /api/thumb?path=a.png&w=400
// Browsers may keep these for a day. The URL does not change when the image
// does, so we also send an ETag (the thumbnail's own file name, which already
// encodes the image's size and modified time) and let the browser revalidate.
func (s *Server) handleThumb(w http.ResponseWriter, r *http.Request) {
	full, err := s.root.Resolve(r.URL.Query().Get("path"))
	if err != nil {
		s.fail(w, err)
		return
	}
	width, _ := strconv.Atoi(r.URL.Query().Get("w")) // a bad number becomes 0, which Get clamps
	cached, err := s.thumbs.Get(full, width)
	switch {
	case errors.Is(err, thumb.ErrUnsupported):
		writeJSON(w, http.StatusUnsupportedMediaType, errorBody{"no thumbnail for this file type"})
		return
	case err != nil:
		s.fail(w, err)
		return
	}

	file, err := os.Open(cached)
	if err != nil {
		s.fail(w, err)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("ETag", `"`+strings.TrimSuffix(filepath.Base(cached), ".jpg")+`"`)
	w.Header().Set("Cache-Control", "private, max-age=86400, must-revalidate")
	w.Header().Set("Content-Type", "image/jpeg")
	http.ServeContent(w, r, "", info.ModTime(), file) // handles If-None-Match and Range for us
}

// handleFile sends one file's bytes: GET /files/photos/cat.jpg
// Add ?download=1 to make the browser save it instead of showing it.
func (s *Server) handleFile(w http.ResponseWriter, r *http.Request) {
	full, err := s.root.Resolve(r.PathValue("path"))
	if err != nil {
		s.fail(w, err)
		return
	}
	file, err := os.Open(full)
	if err != nil {
		s.fail(w, err)
		return
	}
	defer file.Close() // runs when handleFile returns

	info, err := file.Stat()
	if err != nil {
		s.fail(w, err)
		return
	}
	if info.IsDir() {
		s.fail(w, fmt.Errorf("%w: that is a folder, not a file", errBadRequest))
		return
	}

	// The user's files are untrusted content served from our origin. A
	// "sandbox" policy stops an HTML file from running scripts that could
	// call our API, and nosniff stops the browser guessing a risky type.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// Browsers will not draw a PDF inside a sandboxed response, and a PDF
	// cannot run scripts against our origin, so PDFs are the one exception.
	if !strings.EqualFold(filepath.Ext(info.Name()), ".pdf") {
		w.Header().Set("Content-Security-Policy", "sandbox")
	}
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition",
			mime.FormatMediaType("attachment", map[string]string{"filename": info.Name()}))
	}

	// ServeContent handles content type, Range requests and caching headers.
	http.ServeContent(w, r, info.Name(), info.ModTime(), file)
}

// --- Helpers -----------------------------------------------------------

// mimeFor guesses a content type from the file name.
func mimeFor(name string) string {
	if t := mime.TypeByExtension(strings.ToLower(filepath.Ext(name))); t != "" {
		return t
	}
	return "application/octet-stream"
}

// decodeJSON reads a small JSON request body into dst.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	// Browsers will not send application/json from a plain cross-site <form>,
	// so insisting on it blocks that style of forged request.
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		return fmt.Errorf("%w: Content-Type must be application/json", errBadRequest)
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		return fmt.Errorf("%w: invalid JSON", errBadRequest)
	}
	return nil
}

// writeJSON sends v as a JSON response with the given status code.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	// The header is already sent, so an encoding error can only be ignored.
	_ = json.NewEncoder(w).Encode(v)
}

// fail turns an error from a lower layer into the right HTTP response.
// Internal details are logged but never shown to the client.
func (s *Server) fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errBadRequest):
		writeJSON(w, http.StatusBadRequest, errorBody{err.Error()})
	case errors.Is(err, settings.ErrInvalid), errors.Is(err, youtube.ErrBadLink):
		writeJSON(w, http.StatusBadRequest, errorBody{err.Error()})
	case errors.Is(err, github.ErrBadUser), errors.Is(err, insight.ErrTooFewProjects):
		writeJSON(w, http.StatusBadRequest, errorBody{err.Error()})
	case errors.Is(err, github.ErrNotFound), errors.Is(err, insight.ErrUnknownFile):
		writeJSON(w, http.StatusNotFound, errorBody{err.Error()})
	case errors.Is(err, github.ErrRateLimited):
		writeJSON(w, http.StatusTooManyRequests, errorBody{err.Error()})
	case errors.Is(err, github.ErrUpstream):
		writeJSON(w, http.StatusBadGateway, errorBody{err.Error()})
	case errors.Is(err, errNoAnalysis):
		writeJSON(w, http.StatusConflict, errorBody{err.Error()})
	case errors.Is(err, youtube.ErrNoKey):
		writeJSON(w, http.StatusServiceUnavailable, errorBody{err.Error()})
	case errors.Is(err, youtube.ErrUpstream):
		writeJSON(w, http.StatusBadGateway, errorBody{err.Error()})
	case errors.Is(err, browse.ErrBadCursor), errors.Is(err, browse.ErrBadSort):
		writeJSON(w, http.StatusBadRequest, errorBody{err.Error()})
	case errors.Is(err, ops.ErrInvalidName):
		writeJSON(w, http.StatusBadRequest, errorBody{err.Error()})
	case errors.Is(err, ops.ErrExists), errors.Is(err, ops.ErrConflict):
		writeJSON(w, http.StatusConflict, errorBody{err.Error()})
	case errors.Is(err, ops.ErrNotFound), errors.Is(err, jobs.ErrNotFound):
		writeJSON(w, http.StatusNotFound, errorBody{err.Error()})
	case errors.Is(err, safepath.ErrOutsideRoot), errors.Is(err, safepath.ErrReserved):
		writeJSON(w, http.StatusForbidden, errorBody{"that path is outside the shared folder"})
	case errors.Is(err, os.ErrNotExist):
		writeJSON(w, http.StatusNotFound, errorBody{"not found"})
	default:
		s.log.Error("request failed", "error", err)
		writeJSON(w, http.StatusInternalServerError, errorBody{"internal error"})
	}
}
