package browse

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"shin/internal/category"
	"shin/internal/safepath"
)

// makeTree builds a small folder layout inside a temp dir:
//
//	notes.txt (5 bytes)   photo.jpg (100 bytes)   .secret (hidden)
//	sub/song.mp3 (50 bytes)
func makeTree(t *testing.T) *safepath.Root {
	t.Helper()
	dir := t.TempDir()
	files := map[string]int{
		"notes.txt":    5,
		"photo.jpg":    100,
		".secret":      1,
		"sub/song.mp3": 50,
	}
	for name, size := range files {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root, err := safepath.NewRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func TestListSortsFoldersFirstAndHidesDotFiles(t *testing.T) {
	root := makeTree(t)

	entries, err := List(root, "")
	if err != nil {
		t.Fatal(err)
	}

	var names []string
	for _, e := range entries {
		names = append(names, e.Name)
	}
	want := []string{"sub", "notes.txt", "photo.jpg"}
	if len(names) != len(want) {
		t.Fatalf("got %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("got %v, want %v", names, want)
		}
	}
}

func TestSummarize(t *testing.T) {
	root := makeTree(t)

	stats, err := Summarize(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if stats.TotalFiles != 3 || stats.TotalDirs != 1 || stats.TotalBytes != 155 {
		t.Errorf("totals wrong: %+v", stats)
	}
	if got := stats.ByCategory[category.Images].Bytes; got != 100 {
		t.Errorf("image bytes = %d, want 100", got)
	}
	if len(stats.Largest) == 0 || stats.Largest[0].Name != "photo.jpg" {
		t.Errorf("largest file should be photo.jpg, got %+v", stats.Largest)
	}
}

func TestSearch(t *testing.T) {
	root := makeTree(t)

	results, err := Search(context.Background(), root, "SONG", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Path != "sub/song.mp3" {
		t.Fatalf("unexpected results: %+v", results)
	}
}

func TestSearchStopsWhenContextCancelled(t *testing.T) {
	root := makeTree(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // already cancelled

	if _, err := Search(ctx, root, "a", 10); err == nil {
		t.Fatal("expected an error from a cancelled context")
	}
}
