package index

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRecentReturnsNewestFilesFirstAndSkipsFolders(t *testing.T) {
	ix, _ := buildIndex(t, "old.txt", "mid.txt", "new.txt", "folder/inner.txt")
	dir := filepath.Dir(filepath.Dir(ix.file))
	now := time.Now()
	for name, age := range map[string]time.Duration{"old.txt": 72 * time.Hour, "mid.txt": 24 * time.Hour, "new.txt": time.Minute} {
		if err := os.Chtimes(filepath.Join(dir, name), now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	// Rebuild so the index sees the new times.
	root := mustRoot(t, dir)
	if err := ix.Build(t.Context(), root); err != nil {
		t.Fatal(err)
	}
	got := names(ix.Recent(3))
	if len(got) != 3 || got[0] == "folder" {
		t.Fatalf("got %v", got)
	}
	for _, n := range got {
		if n == "folder" {
			t.Error("folders must not appear")
		}
	}
	if got := ix.Recent(100); len(got) != 4 {
		t.Errorf("asking for more than exist returns all files, got %d", len(got))
	}
	if got := names(ix.Recent(1)); got[0] == "old.txt" || got[0] == "mid.txt" {
		t.Errorf("newest must come first, got %v", got)
	}
}
