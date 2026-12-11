package index

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"shin/internal/safepath"
)

func buildIndex(t *testing.T, files ...string) (*Index, string) {
	t.Helper()
	dir := t.TempDir()
	for _, f := range files {
		p := filepath.Join(dir, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(f), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root, err := safepath.NewRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	ix := New(filepath.Join(dir, ".shin", "index.gob"))
	if err := ix.Build(context.Background(), root); err != nil {
		t.Fatal(err)
	}
	return ix, ix.file
}

func mustRoot(t *testing.T, dir string) *safepath.Root {
	t.Helper()
	root, err := safepath.NewRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func names(rs []Result) []string {
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = r.Name
	}
	return out
}

func TestSearchRanksBetterMatchesFirst(t *testing.T) {
	ix, _ := buildIndex(t, "holiday.png", "my-holiday-notes.txt", "photos/holidays/readme.md", "unrelated.txt")
	got := names(ix.Search("holiday", 10))
	pos := map[string]int{}
	for i, n := range got {
		pos[n] = i
	}
	if _, ok := pos["holiday.png"]; !ok || pos["holiday.png"] > pos["my-holiday-notes.txt"] {
		t.Errorf("got %v: a name starting with the query should beat one containing it mid-name", got)
	}
	for _, n := range got {
		if n == "unrelated.txt" {
			t.Error("unrelated file matched")
		}
	}
}

func TestSearchFindsByLettersInOrder(t *testing.T) {
	ix, _ := buildIndex(t, "holiday.png", "budget.xlsx")
	if got := names(ix.Search("hldy", 10)); len(got) != 1 || got[0] != "holiday.png" {
		t.Errorf("hldy -> %v, want [holiday.png]", got)
	}
	if got := ix.Search("zzz", 10); len(got) != 0 {
		t.Errorf("zzz should match nothing, got %v", names(got))
	}
}

func TestSearchMatchesFolderNamesAndHonoursLimit(t *testing.T) {
	ix, _ := buildIndex(t, "taxes/2024/a.pdf", "taxes/2024/b.pdf", "taxes/2024/c.pdf")
	if got := ix.Search("2024", 10); len(got) < 3 {
		t.Errorf("files under a matching folder should be found, got %v", names(got))
	}
	if got := ix.Search("pdf", 2); len(got) != 2 {
		t.Errorf("limit not applied: %d", len(got))
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	ix, file := buildIndex(t, "a.txt", "b.txt")
	fresh := New(file)
	if fresh.Status().Ready {
		t.Fatal("a new index is not ready before loading")
	}
	if err := fresh.Load(); err != nil {
		t.Fatal(err)
	}
	if st := fresh.Status(); !st.Ready || st.Entries != ix.Status().Entries {
		t.Errorf("status after load = %+v", st)
	}
	if got := fresh.Search("a.txt", 5); len(got) != 1 {
		t.Errorf("loaded index should be searchable, got %v", names(got))
	}
}

func TestLoadMissingFileIsFine(t *testing.T) {
	if err := New(filepath.Join(t.TempDir(), "nope.gob")).Load(); err != nil {
		t.Errorf("a missing cache is not an error: %v", err)
	}
}

func TestHashesTrustOnlyUnchangedFiles(t *testing.T) {
	h := NewHashes(filepath.Join(t.TempDir(), "h.gob"))
	mod := time.Unix(1000, 0)
	h.Store("/a", 10, mod, "abc")

	if v, ok := h.Lookup("/a", 10, mod); !ok || v != "abc" {
		t.Error("an unchanged file should hit the cache")
	}
	if _, ok := h.Lookup("/a", 11, mod); ok {
		t.Error("a different size must miss")
	}
	if _, ok := h.Lookup("/a", 10, mod.Add(time.Second)); ok {
		t.Error("a different modified time must miss")
	}

	if err := h.Save(); err != nil {
		t.Fatal(err)
	}
	again := NewHashes(h.file)
	if err := again.Load(); err != nil {
		t.Fatal(err)
	}
	if _, ok := again.Lookup("/a", 10, mod); !ok {
		t.Error("the cache should survive a save and load")
	}
}

func BenchmarkSearch200k(b *testing.B) {
	ix := New("")
	for i := 0; i < 200000; i++ {
		name := "file-" + string(rune('a'+i%26)) + "-report-" + string(rune('a'+(i/26)%26)) + ".txt"
		ix.entries = append(ix.entries, item{Lower: name})
		ix.entries[i].Name, ix.entries[i].Path = name, "dir/"+name
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ix.Search("rprt", 12)
	}
}

func BenchmarkSearchSelective200k(b *testing.B) {
	ix := New("")
	for i := 0; i < 200000; i++ {
		name := "file-" + string(rune('a'+i%26)) + "-report-" + string(rune('a'+(i/26)%26)) + ".txt"
		ix.entries = append(ix.entries, item{Lower: name})
		ix.entries[i].Name, ix.entries[i].Path = name, "dir/"+name
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ix.Search("q-report-z", 12)
	}
}
