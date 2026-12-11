package server

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"shin/internal/github"
	"shin/internal/safepath"
)

// newProjectServer returns a Server (not just its handler) so tests can swap in fakes.
func newProjectServer(t *testing.T) (*Server, string) {
	t.Helper()
	dir := t.TempDir()
	root, err := safepath.NewRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	static := fstest.MapFS{"index.html": {Data: []byte("x")}}
	return New(root, slog.New(slog.NewTextHandler(io.Discard, nil)), static, Options{}), root.Dir()
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// makeProject creates a fake git project of n files that all talk about the given words.
func makeProject(t *testing.T, dir, name, remote string, n int, words []string) {
	t.Helper()
	proj := filepath.Join(dir, name)
	writeFile(t, filepath.Join(proj, ".git", "HEAD"), "ref: refs/heads/main\n")
	if remote != "" {
		writeFile(t, filepath.Join(proj, ".git", "config"), "[remote \"origin\"]\n\turl = "+remote+"\n")
	}
	for i := 0; i < n; i++ {
		var b strings.Builder
		b.WriteString("package x\n")
		for k := 0; k < 12; k++ {
			fmt.Fprintf(&b, "func %s%d() { %s(%s) }\n", words[(i+k)%len(words)], k, words[(i*3+k)%len(words)], words[(i+2*k)%len(words)])
		}
		writeFile(t, filepath.Join(proj, fmt.Sprintf("file%02d.go", i)), b.String())
	}
}

func TestProjectsEndpoint(t *testing.T) {
	s, dir := newProjectServer(t)
	makeProject(t, dir, "drone", "https://tok@github.com/me/drone.git", 2, []string{"rotor"})
	makeProject(t, dir, "notes", "", 1, []string{"memo"})

	rec := do(s.Handler(), "GET", "/api/projects", "", "")
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "tok@") || strings.Contains(rec.Body.String(), dir) {
		t.Errorf("response leaks a token or an absolute path: %s", rec.Body)
	}
	var got []struct{ Name, Path, GitHub, Branch string }
	json.Unmarshal(rec.Body.Bytes(), &got)
	if len(got) != 2 || got[0].Name != "drone" || got[0].GitHub != "me/drone" || got[0].Branch != "main" || got[1].GitHub != "" {
		t.Errorf("projects = %+v", got)
	}
}

func TestGitHubReposRoute(t *testing.T) {
	s, _ := newProjectServer(t)
	h := s.Handler()

	rec := do(h, "GET", "/api/github/repos", "", "")
	if !strings.Contains(rec.Body.String(), `"configured":false`) {
		t.Errorf("unconfigured answer = %s", rec.Body)
	}

	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/users/akirst/repos" {
			t.Errorf("fake GitHub asked for %s", r.URL.Path)
		}
		fmt.Fprint(w, `[{"name":"shin","full_name":"akirst/shin","language":"Go","stargazers_count":1,"pushed_at":"2026-01-01T00:00:00Z","html_url":"https://github.com/akirst/shin"}]`)
	}))
	defer fake.Close()
	s.gh = github.NewWithBaseURL(fake.URL, "")

	put := do(h, "PUT", "/api/settings", "application/json", `{"quickLinks":[],"shortcuts":{},"watchLater":[],"github":"akirst"}`)
	if put.Code != 200 {
		t.Fatalf("saving settings: %d %s", put.Code, put.Body)
	}
	rec = do(h, "GET", "/api/github/repos", "", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"fullName":"akirst/shin"`) || !strings.Contains(rec.Body.String(), `"configured":true`) {
		t.Errorf("answer = %d %s", rec.Code, rec.Body)
	}

	// A bad user name is rejected when saved, so it can never reach GitHub.
	bad := do(h, "PUT", "/api/settings", "application/json", `{"quickLinks":[],"shortcuts":{},"watchLater":[],"github":"../etc"}`)
	if bad.Code != 400 {
		t.Errorf("bad github user: status %d", bad.Code)
	}
}

func TestInsightRunEndToEnd(t *testing.T) {
	s, dir := newProjectServer(t)
	h := s.Handler()
	makeProject(t, dir, "drone", "", 12, []string{"altitude", "rotor", "gyro", "throttle", "telemetry", "propeller"})
	makeProject(t, dir, "shop", "", 12, []string{"invoice", "checkout", "coupon", "inventory", "shipping", "refund"})

	if rec := do(h, "GET", "/api/insight/related?path=drone/file00.go", "", ""); rec.Code != http.StatusConflict {
		t.Errorf("related before analysis: status %d, want 409", rec.Code)
	}
	if rec := do(h, "GET", "/api/insight/last", "", ""); strings.TrimSpace(rec.Body.String()) != "null" {
		t.Errorf("last before analysis = %s", rec.Body)
	}

	rec := do(h, "POST", "/api/insight/run", "application/json", `{}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("run: %d %s", rec.Code, rec.Body)
	}
	var started struct{ ID string }
	json.NewDecoder(rec.Body).Decode(&started)

	var job struct {
		State  string
		Error  string
		Result struct {
			Files    int
			Projects []struct{ Name string }
			Eval     struct{ Test int }
		}
	}
	for i := 0; i < 400; i++ {
		job = struct {
			State  string
			Error  string
			Result struct {
				Files    int
				Projects []struct{ Name string }
				Eval     struct{ Test int }
			}
		}{}
		json.NewDecoder(do(h, "GET", "/api/jobs/"+started.ID, "", "").Body).Decode(&job)
		if job.State != "running" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if job.State != "done" || job.Result.Files != 24 || len(job.Result.Projects) != 2 {
		t.Fatalf("job = %+v", job)
	}

	rel := do(h, "GET", "/api/insight/related?path=drone/file00.go&k=3", "", "")
	var related []struct{ Path, Project string }
	json.Unmarshal(rel.Body.Bytes(), &related)
	if rel.Code != 200 || len(related) == 0 || related[0].Project != "drone" {
		t.Errorf("related = %d %s", rel.Code, rel.Body)
	}
	if rec := do(h, "GET", "/api/insight/related?path=nope.go", "", ""); rec.Code != 404 {
		t.Errorf("unknown file: status %d", rec.Code)
	}
	if last := do(h, "GET", "/api/insight/last", "", ""); !strings.Contains(last.Body.String(), `"projects"`) {
		t.Errorf("last = %s", last.Body)
	}
	if _, err := os.Stat(filepath.Join(dir, ".shin", "insight.json")); err != nil {
		t.Errorf("report was not saved: %v", err)
	}
}
