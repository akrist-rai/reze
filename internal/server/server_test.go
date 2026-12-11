package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"shin/internal/browse"
	"shin/internal/index"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"shin/internal/safepath"
)

// newTestServer builds a server over a temp folder holding two files.
func newTestServer(t *testing.T) (http.Handler, string) {
	return newTestServerWith(t, Options{})
}

func newTestServerWith(t *testing.T, opts Options) (http.Handler, string) {
	t.Helper()
	dir := t.TempDir()
	for name, content := range map[string]string{"cat.jpg": "meow", "notes.txt": "hello"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root, err := safepath.NewRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	static := fstest.MapFS{"index.html": {Data: []byte("<h1>dash</h1>")}}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(root, logger, static, opts).Handler(), root.Dir()
}

// do sends a request through the handler without opening a real network port.
func do(h http.Handler, method, target, contentType, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Host = "localhost:8080" // the host guard only accepts loopback names
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestListReturnsEntries(t *testing.T) {
	h, _ := newTestServer(t)

	rec := do(h, "GET", "/api/list?path=", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	var got listResponse
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(got.Entries) != 2 {
		t.Fatalf("want 2 entries, got %+v", got.Entries)
	}
}

func TestRejectsNonLocalHost(t *testing.T) {
	h, _ := newTestServer(t)

	req := httptest.NewRequest("GET", "/api/list", nil)
	req.Host = "evil.example.com"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestSymlinkEscapeIsForbidden(t *testing.T) {
	h, dir := newTestServer(t)
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "escape")); err != nil {
		t.Skip("symlinks unavailable")
	}

	rec := do(h, "GET", "/api/list?path=escape", "", "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestFileDownloadHeaders(t *testing.T) {
	h, _ := newTestServer(t)

	rec := do(h, "GET", "/files/notes.txt?download=1", "", "")
	if rec.Code != http.StatusOK || rec.Body.String() != "hello" {
		t.Fatalf("status = %d, body = %q", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Content-Security-Policy"); got != "sandbox" {
		t.Errorf("CSP = %q, want sandbox", got)
	}
	if got := rec.Header().Get("Content-Disposition"); !strings.HasPrefix(got, "attachment") {
		t.Errorf("Content-Disposition = %q", got)
	}
}

func TestFileMissingIs404(t *testing.T) {
	h, _ := newTestServer(t)
	if rec := do(h, "GET", "/files/nope.txt", "", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestApplyRequiresJSONContentType(t *testing.T) {
	h, _ := newTestServer(t)

	rec := do(h, "POST", "/api/organize/apply", "text/plain", `{"path":""}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestOrganizeEndToEnd(t *testing.T) {
	h, dir := newTestServer(t)

	preview := do(h, "GET", "/api/organize/preview?path=", "", "")
	var plan planResponse
	if err := json.NewDecoder(preview.Body).Decode(&plan); err != nil || len(plan.Moves) != 2 {
		t.Fatalf("bad preview: err=%v plan=%+v", err, plan)
	}

	rec := do(h, "POST", "/api/organize/apply", "application/json", `{"path":""}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(filepath.Join(dir, "Images", "cat.jpg")); err != nil {
		t.Errorf("cat.jpg was not moved: %v", err)
	}
}

func TestServesDashboardPage(t *testing.T) {
	h, _ := newTestServer(t)
	rec := do(h, "GET", "/", "", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "dash") {
		t.Fatalf("status = %d, body = %q", rec.Code, rec.Body)
	}
}

func TestPreviewReturnsTextForTextFiles(t *testing.T) {
	h, _ := newTestServer(t)

	rec := do(h, "GET", "/api/preview?path=notes.txt", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	var got previewResponse
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.Kind != "text" || got.Text == nil || got.Text.Content != "hello" {
		t.Fatalf("unexpected preview: %+v", got)
	}
}

func TestPreviewForImageHasNoInlineText(t *testing.T) {
	h, _ := newTestServer(t)

	rec := do(h, "GET", "/api/preview?path=cat.jpg", "", "")
	var got previewResponse
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.Kind != "image" || got.Text != nil || got.MIME != "image/jpeg" {
		t.Fatalf("unexpected preview: %+v", got)
	}
}

func TestPreviewRejectsFolders(t *testing.T) {
	h, dir := newTestServer(t)
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if rec := do(h, "GET", "/api/preview?path=sub", "", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestPDFIsServedWithoutSandboxButOthersAreSandboxed(t *testing.T) {
	h, dir := newTestServer(t)
	if err := os.WriteFile(filepath.Join(dir, "doc.pdf"), []byte("%PDF-1.4"), 0o644); err != nil {
		t.Fatal(err)
	}

	if got := do(h, "GET", "/files/doc.pdf", "", "").Header().Get("Content-Security-Policy"); got != "" {
		t.Errorf("pdf CSP = %q, want none", got)
	}
	if got := do(h, "GET", "/files/notes.txt", "", "").Header().Get("Content-Security-Policy"); got != "sandbox" {
		t.Errorf("txt CSP = %q, want sandbox", got)
	}
}

func TestTrashThenUndoOverHTTP(t *testing.T) {
	h, dir := newTestServer(t)

	if rec := do(h, "POST", "/api/trash", "application/json", `{"path":"notes.txt"}`); rec.Code != http.StatusOK {
		t.Fatalf("trash status = %d, body = %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(filepath.Join(dir, "notes.txt")); !os.IsNotExist(err) {
		t.Fatal("notes.txt should be out of the folder")
	}
	// The trash is invisible to the browser.
	if rec := do(h, "GET", "/api/list?path=.shin", "", ""); rec.Code != http.StatusForbidden {
		t.Errorf("listing the reserved folder: status = %d, want 403", rec.Code)
	}

	if rec := do(h, "POST", "/api/undo", "application/json", `{}`); rec.Code != http.StatusOK {
		t.Fatalf("undo status = %d, body = %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(filepath.Join(dir, "notes.txt")); err != nil {
		t.Fatal("notes.txt should be back")
	}
}

func TestRenameConflictIs409(t *testing.T) {
	h, _ := newTestServer(t)
	rec := do(h, "POST", "/api/rename", "application/json", `{"path":"notes.txt","name":"cat.jpg"}`)
	if rec.Code != http.StatusConflict {
		t.Errorf("status = %d, want 409", rec.Code)
	}
}

func TestOrganizeIsUndoableInOneStep(t *testing.T) {
	h, dir := newTestServer(t)
	do(h, "POST", "/api/organize/apply", "application/json", `{"path":""}`)
	if _, err := os.Stat(filepath.Join(dir, "Images", "cat.jpg")); err != nil {
		t.Fatal("organize did not move cat.jpg")
	}
	if rec := do(h, "POST", "/api/undo", "application/json", `{}`); rec.Code != http.StatusOK {
		t.Fatalf("undo status = %d, body = %s", rec.Code, rec.Body)
	}
	for _, name := range []string{"cat.jpg", "notes.txt"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("%s should be back after one undo", name)
		}
	}
}

func TestReadOnlyModeRefusesEveryWrite(t *testing.T) {
	h, dir := newTestServerWith(t, Options{ReadOnly: true})
	writes := map[string]string{
		"/api/trash":          `{"path":"notes.txt"}`,
		"/api/rename":         `{"path":"notes.txt","name":"x"}`,
		"/api/mkdir":          `{"path":"","name":"d"}`,
		"/api/undo":           `{}`,
		"/api/organize/apply": `{"path":""}`,
	}
	for route, body := range writes {
		if rec := do(h, "POST", route, "application/json", body); rec.Code != http.StatusForbidden {
			t.Errorf("%s: status = %d, want 403", route, rec.Code)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "notes.txt")); err != nil {
		t.Error("read-only mode must leave files untouched")
	}
	// Reading still works.
	if rec := do(h, "GET", "/api/list?path=", "", ""); rec.Code != http.StatusOK {
		t.Errorf("list in read-only mode: status = %d", rec.Code)
	}
}

func TestThumbnailServedCachedAndRevalidated(t *testing.T) {
	h, dir := newTestServer(t)
	img := image.NewRGBA(image.Rect(0, 0, 600, 400))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pic.png"), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	rec := do(h, "GET", "/api/thumb?path=pic.png&w=100", "", "")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("status = %d, type = %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	cfg, err := jpeg.DecodeConfig(rec.Body)
	if err != nil || cfg.Width != 100 {
		t.Fatalf("thumbnail width = %d (%v), want 100", cfg.Width, err)
	}

	// Asking again with the ETag must give 304 Not Modified.
	req := httptest.NewRequest("GET", "/api/thumb?path=pic.png&w=100", nil)
	req.Host = "localhost:8080"
	req.Header.Set("If-None-Match", rec.Header().Get("ETag"))
	again := httptest.NewRecorder()
	h.ServeHTTP(again, req)
	if again.Code != http.StatusNotModified {
		t.Errorf("revalidation status = %d, want 304", again.Code)
	}

	// A file we cannot decode answers 415, and the browser falls back to the original.
	if rec := do(h, "GET", "/api/thumb?path=cat.jpg&w=100", "", ""); rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("undecodable image: status = %d, want 415", rec.Code)
	}
}

func TestListPagingOverHTTP(t *testing.T) {
	h, dir := newTestServer(t)
	for _, n := range []string{"a.txt", "b.txt", "c.txt"} {
		os.WriteFile(filepath.Join(dir, n), nil, 0o644)
	}

	var first listResponse
	rec := do(h, "GET", "/api/list?path=&limit=2", "", "")
	if err := json.NewDecoder(rec.Body).Decode(&first); err != nil || len(first.Entries) != 2 || first.Next == "" {
		t.Fatalf("first page: %+v (%v)", first, err)
	}
	var second listResponse
	rec = do(h, "GET", "/api/list?path=&limit=2&cursor="+first.Next, "", "")
	if err := json.NewDecoder(rec.Body).Decode(&second); err != nil || len(second.Entries) != 2 || second.Total != 5 {
		t.Fatalf("second page: %+v (%v)", second, err)
	}

	if rec := do(h, "GET", "/api/list?path=&cursor=garbage!", "", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("bad cursor: status = %d, want 400", rec.Code)
	}
	if rec := do(h, "GET", "/api/list?path=&sort=sideways", "", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("bad sort: status = %d, want 400", rec.Code)
	}
}

func TestEventStreamReportsChanges(t *testing.T) {
	h, _ := newTestServer(t)
	srv := httptest.NewServer(h) // a real listener, because streaming needs one
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/events?path=", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("Content-Type = %q", ct)
	}

	lines := make(chan string, 16)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	waitFor := func(want string) bool {
		deadline := time.After(3 * time.Second)
		for {
			select {
			case line, ok := <-lines:
				if !ok {
					return false
				}
				if line == want {
					return true
				}
			case <-deadline:
				return false
			}
		}
	}
	if !waitFor("retry: 3000") {
		t.Fatal("stream did not start")
	}

	post, _ := http.NewRequest("POST", srv.URL+"/api/trash", strings.NewReader(`{"path":"notes.txt"}`))
	post.Header.Set("Content-Type", "application/json")
	if r, err := http.DefaultClient.Do(post); err != nil || r.StatusCode != 200 {
		t.Fatalf("trash failed: %v", err)
	}
	if !waitFor("event: changed") {
		t.Error("expected a changed event after the folder was modified")
	}
}

func TestDuplicateScanJobOverHTTP(t *testing.T) {
	h, dir := newTestServer(t)
	os.WriteFile(filepath.Join(dir, "copy.txt"), []byte("hello"), 0o644) // same bytes as notes.txt

	rec := do(h, "POST", "/api/duplicates/scan", "application/json", `{"path":""}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	var started struct{ ID string }
	json.NewDecoder(rec.Body).Decode(&started)

	snap := waitForJob(t, h, started.ID)
	if snap.State != "done" || len(snap.Result) != 1 || len(snap.Result[0].Files) != 2 {
		t.Fatalf("job result = %+v", snap)
	}

	if rec := do(h, "GET", "/api/jobs/nope", "", ""); rec.Code != http.StatusNotFound {
		t.Errorf("unknown job: status = %d, want 404", rec.Code)
	}
	// "../.." is clamped inside the root by safepath, so scanning it is harmless.
	rec = do(h, "POST", "/api/duplicates/scan", "application/json", `{"path":"../.."}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("clamped path: status = %d", rec.Code)
	}
	json.NewDecoder(rec.Body).Decode(&started)
	// Wait for it: a job still writing into the temp folder would break the test's cleanup.
	waitForJob(t, h, started.ID)
}

type jobSnapshot struct {
	State  string
	Result []struct{ Files []string }
}

// waitForJob polls a job until it stops running.
func waitForJob(t *testing.T, h http.Handler, id string) jobSnapshot {
	t.Helper()
	var snap jobSnapshot
	for i := 0; i < 200; i++ {
		snap = jobSnapshot{}
		json.NewDecoder(do(h, "GET", "/api/jobs/"+id, "", "").Body).Decode(&snap)
		if snap.State != "running" {
			return snap
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("job %s still running after 4 s", id)
	return snap
}

func TestSearchUsesTheIndexOnceBuilt(t *testing.T) {
	h, dir := newTestServer(t)
	os.WriteFile(filepath.Join(dir, "holiday.png"), nil, 0o644)

	search := func() (n int) {
		var got []browse.Entry
		json.NewDecoder(do(h, "GET", "/api/search?q=hldy", "", "").Body).Decode(&got)
		return len(got)
	}
	if n := search(); n != 0 {
		t.Fatalf("before the index exists, search is substring-only; hldy found %d", n)
	}

	// Build the index synchronously through the same code the server uses.
	idx := index.New(filepath.Join(dir, ".shin", "index.gob"))
	root, _ := safepath.NewRoot(dir)
	if err := idx.Build(context.Background(), root); err != nil {
		t.Fatal(err)
	}
	if got := idx.Search("hldy", 5); len(got) != 1 {
		t.Fatalf("index search: %v", got)
	}

	var st index.Status
	json.NewDecoder(do(h, "GET", "/api/index", "", "").Body).Decode(&st)
	if st.Ready {
		t.Error("this server has not built its own index, so it should report not ready")
	}
}

func TestSettingsRoundTripAndValidationOverHTTP(t *testing.T) {
	h, _ := newTestServer(t)

	var start settingsResponse
	json.NewDecoder(do(h, "GET", "/api/settings", "", "").Body).Decode(&start)
	if len(start.QuickLinks) == 0 || start.Shortcuts["g"] == "" || start.YouTubeSearch {
		t.Fatalf("defaults expected, with search off: %+v", start)
	}

	good := `{"quickLinks":[{"title":"Go","url":"https://go.dev"}],"shortcuts":{"d":"https://duckduckgo.com/?q=%s"},"watchLater":[]}`
	if rec := do(h, "PUT", "/api/settings", "application/json", good); rec.Code != http.StatusOK {
		t.Fatalf("save: status %d, %s", rec.Code, rec.Body)
	}
	var back settingsResponse
	json.NewDecoder(do(h, "GET", "/api/settings", "", "").Body).Decode(&back)
	if len(back.QuickLinks) != 1 || back.QuickLinks[0].Title != "Go" {
		t.Errorf("saved settings not returned: %+v", back)
	}

	evil := `{"quickLinks":[{"title":"x","url":"javascript:alert(1)"}],"shortcuts":{},"watchLater":[]}`
	if rec := do(h, "PUT", "/api/settings", "application/json", evil); rec.Code != http.StatusBadRequest {
		t.Errorf("javascript: link: status %d, want 400", rec.Code)
	}
	if rec := do(h, "PUT", "/api/settings", "text/plain", good); rec.Code != http.StatusBadRequest {
		t.Errorf("wrong content type: status %d, want 400", rec.Code)
	}
}

func TestSettingsStayEditableInReadOnlyMode(t *testing.T) {
	h, _ := newTestServerWith(t, Options{ReadOnly: true})
	body := `{"quickLinks":[],"shortcuts":{},"watchLater":[]}`
	if rec := do(h, "PUT", "/api/settings", "application/json", body); rec.Code != http.StatusOK {
		t.Errorf("settings do not change your files, so read-only must allow them; status %d", rec.Code)
	}
}

func TestYouTubeRoutesRefuseBadInputWithoutNetwork(t *testing.T) {
	h, _ := newTestServer(t)
	if rec := do(h, "POST", "/api/youtube/resolve", "application/json", `{"url":"https://evil.example/watch?v=dQw4w9WgXcQ"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("foreign host: status %d, want 400", rec.Code)
	}
	if rec := do(h, "GET", "/api/youtube/search?q=lofi", "", ""); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("search without a key: status %d, want 503", rec.Code)
	}
}

func TestRecentFilesNewestFirst(t *testing.T) {
	h, dir := newTestServer(t)
	old := time.Now().Add(-48 * time.Hour)
	os.Chtimes(filepath.Join(dir, "cat.jpg"), old, old)

	var got []browse.Entry
	json.NewDecoder(do(h, "GET", "/api/recent?limit=5", "", "").Body).Decode(&got)
	if len(got) != 2 || got[0].Name != "notes.txt" {
		t.Errorf("got %+v, want notes.txt first", got)
	}
}

func TestSecurityHeaders(t *testing.T) {
	h, _ := newTestServer(t)

	page := do(h, "GET", "/", "", "")
	csp := page.Header().Get("Content-Security-Policy")
	for _, want := range []string{"default-src 'self'", "frame-src 'self' https://www.youtube-nocookie.com", "object-src 'none'", "frame-ancestors 'none'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP is missing %q: %s", want, csp)
		}
	}
	if strings.Contains(csp, "unsafe-inline") || strings.Contains(csp, "unsafe-eval") {
		t.Error("the policy must not allow inline or eval scripts")
	}

	// Files keep their own sandbox policy, and must stay frameable for the PDF viewer.
	file := do(h, "GET", "/files/notes.txt", "", "")
	if got := file.Header().Get("Content-Security-Policy"); got != "sandbox" {
		t.Errorf("file CSP = %q, want the sandbox policy", got)
	}
	if file.Header().Get("X-Frame-Options") != "" {
		t.Error("files must not carry X-Frame-Options, or the PDF viewer cannot show them")
	}
}
