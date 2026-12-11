package safepath

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func newTestRoot(t *testing.T) *Root {
	t.Helper() // makes failures point at the caller, not this helper
	root, err := NewRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// A table-driven test: one slice of cases, one loop. This is the idiomatic
// Go way to test many inputs without repeating yourself.
func TestResolveStaysInsideRoot(t *testing.T) {
	root := newTestRoot(t)

	tests := []struct {
		name string
		rel  string
	}{
		{"empty is the root", ""},
		{"slash is the root", "/"},
		{"plain child", "photos/cat.jpg"},
		{"dot dot is clamped", "../../etc/passwd"},
		{"dot dot in the middle", "a/../../b"},
		{"leading slash", "/etc/passwd"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := root.Resolve(tc.rel)
			if err != nil {
				t.Fatalf("Resolve(%q) error: %v", tc.rel, err)
			}
			if !root.contains(got) {
				t.Fatalf("Resolve(%q) = %q, escaped root %q", tc.rel, got, root.Dir())
			}
		})
	}
}

func TestResolveRejectsSymlinkEscape(t *testing.T) {
	root := newTestRoot(t)
	outside := t.TempDir()

	link := filepath.Join(root.Dir(), "sneaky")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlinks not supported here: %v", err)
	}

	_, err := root.Resolve("sneaky")
	if !errors.Is(err, ErrOutsideRoot) {
		t.Fatalf("got %v, want ErrOutsideRoot", err)
	}
}

func TestRelRoundTrip(t *testing.T) {
	root := newTestRoot(t)
	abs, err := root.Resolve("docs/report.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if got := root.Rel(abs); got != "docs/report.pdf" {
		t.Fatalf("Rel = %q, want docs/report.pdf", got)
	}
}

func TestResolveRefusesReservedFolder(t *testing.T) {
	root, err := NewRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{".shin", ".shin/trash/x", "a/../.shin/journal.jsonl"} {
		if _, err := root.Resolve(p); !errors.Is(err, ErrReserved) {
			t.Errorf("Resolve(%q) = %v, want ErrReserved", p, err)
		}
	}
	if _, err := root.Resolve("a/.shin"); err != nil {
		t.Errorf("a nested folder with that name is fine, got %v", err)
	}
}

// FuzzResolve throws random strings at Resolve. Whatever it is given, the
// answer must be an error or a path inside the root. Run it for longer with:
//
//	go test ./internal/safepath -fuzz=FuzzResolve -fuzztime=30s
func FuzzResolve(f *testing.F) {
	for _, seed := range []string{"", "/", "a/b", "../x", "..", "a/../../b", "//etc/passwd", "a\x00b", ".shin/x", "a/./b/", `..\..\x`, "%2e%2e/x"} {
		f.Add(seed)
	}
	root, err := NewRoot(f.TempDir())
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, rel string) {
		full, err := root.Resolve(rel)
		if err != nil {
			return
		}
		if !root.contains(full) {
			t.Fatalf("Resolve(%q) = %q, which is outside the root", rel, full)
		}
	})
}
