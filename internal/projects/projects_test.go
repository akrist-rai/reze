package projects

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"shin/internal/safepath"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestParseRemote(t *testing.T) {
	tests := []struct {
		raw, display, slug string
	}{
		{"https://github.com/me/app.git", "github.com/me/app", "me/app"},
		{"https://ghp_SECRET@github.com/me/app.git", "github.com/me/app", "me/app"}, // token must not survive
		{"https://user:pass@gitlab.com/team/app", "gitlab.com/team/app", ""},
		{"git@github.com:me/app.git", "github.com/me/app", "me/app"},
		{"ssh://git@github.com/me/app.git", "github.com/me/app", "me/app"},
		{"https://github.com/me", "github.com/me", ""}, // not a repo
		{"/some/local/path", "", ""},
		{"", "", ""},
	}
	for _, tc := range tests {
		display, slug := ParseRemote(tc.raw)
		if display != tc.display || slug != tc.slug {
			t.Errorf("ParseRemote(%q) = %q, %q; want %q, %q", tc.raw, display, slug, tc.display, tc.slug)
		}
	}
}

func TestDiscover(t *testing.T) {
	dir := t.TempDir()
	// A project with a remote and a branch.
	write(t, filepath.Join(dir, "code", "app", ".git", "HEAD"), "ref: refs/heads/main\n")
	write(t, filepath.Join(dir, "code", "app", ".git", "config"),
		"[core]\n\turl = nope\n[remote \"origin\"]\n\turl = https://tok@github.com/me/app.git\n\tfetch = +refs/heads/*:refs/remotes/origin/*\n")
	write(t, filepath.Join(dir, "code", "app", "main.go"), "package main")
	write(t, filepath.Join(dir, "code", "app", "util.go"), "package main")
	write(t, filepath.Join(dir, "code", "app", "README.md"), "# app")
	// Code inside a project's dependencies must not become a second project.
	write(t, filepath.Join(dir, "code", "app", "node_modules", "dep", ".git", "HEAD"), "ref: refs/heads/x")
	// A second project without a remote, and a detached HEAD.
	write(t, filepath.Join(dir, "lab", ".git", "HEAD"), "0123456789abcdef\n")
	write(t, filepath.Join(dir, "lab", "a.py"), "print(1)")
	// A plain folder is not a project.
	write(t, filepath.Join(dir, "photos", "cat.jpg"), "x")

	root, err := safepath.NewRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Discover(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("found %d projects, want 2: %+v", len(got), got)
	}
	app, lab := got[0], got[1]
	if app.Name != "app" || app.Path != "code/app" || app.Branch != "main" || app.GitHub != "me/app" || app.Remote != "github.com/me/app" {
		t.Errorf("app = %+v", app)
	}
	if len(app.Languages) == 0 || app.Languages[0].Name != "Go" || app.Languages[0].Files != 2 {
		t.Errorf("app languages = %+v", app.Languages)
	}
	if lab.Name != "lab" || lab.Branch != "" || lab.Remote != "" || lab.Languages[0].Name != "Python" {
		t.Errorf("lab = %+v", lab)
	}
}

func TestDiscoverStopsWhenCancelled(t *testing.T) {
	root, _ := safepath.NewRoot(t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Discover(ctx, root); err == nil {
		t.Error("expected an error from a cancelled context")
	}
}
