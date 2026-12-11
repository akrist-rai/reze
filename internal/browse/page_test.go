package browse

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"shin/internal/safepath"
)

// folderWith creates a root with the named empty files (and folder "sub").
func folderWith(t *testing.T, names ...string) *safepath.Root {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root, err := safepath.NewRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func names(entries []Entry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Name
	}
	return out
}

func TestPagingVisitsEveryEntryOnceInOrder(t *testing.T) {
	var files []string
	for i := 1; i <= 25; i++ {
		files = append(files, fmt.Sprintf("f%02d.txt", i))
	}
	root := folderWith(t, files...)

	var got []string
	cursor := ""
	pages := 0
	for {
		page, err := ListPage(root, "", Query{Limit: 10, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, names(page.Entries)...)
		pages++
		if page.Next == "" {
			break
		}
		cursor = page.Next
	}
	if pages != 3 || len(got) != 26 { // 25 files + the "sub" folder
		t.Fatalf("pages = %d, entries = %d; want 3 pages and 26 entries", pages, len(got))
	}
	if got[0] != "sub" || got[1] != "f01.txt" || got[25] != "f25.txt" {
		t.Errorf("order wrong: folders first, then names; got %v", got)
	}
}

func TestPagingSurvivesDeletionBetweenPages(t *testing.T) {
	root := folderWith(t, "a", "b", "c", "d", "e", "f")
	first, _ := ListPage(root, "", Query{Limit: 3})                   // sub, a, b
	if err := os.Remove(filepath.Join(root.Dir(), "b")); err != nil { // the cursor's own item vanishes
		t.Fatal(err)
	}
	second, err := ListPage(root, "", Query{Limit: 3, Cursor: first.Next})
	if err != nil {
		t.Fatal(err)
	}
	if got := names(second.Entries); fmt.Sprint(got) != "[c d e]" {
		t.Errorf("second page = %v, want [c d e] (nothing skipped or repeated)", got)
	}
}

func TestNaturalNameOrder(t *testing.T) {
	root := folderWith(t, "file10.txt", "file2.txt", "File1.txt")
	page, _ := ListPage(root, "", Query{})
	if got := names(page.Entries); fmt.Sprint(got) != "[sub File1.txt file2.txt file10.txt]" {
		t.Errorf("got %v", got)
	}
}

func TestSortBySizeAndFilter(t *testing.T) {
	root := folderWith(t, "small.txt", "big.txt", "pic.png")
	os.WriteFile(filepath.Join(root.Dir(), "big.txt"), make([]byte, 5000), 0o644)

	page, _ := ListPage(root, "", Query{Sort: SortLargest})
	if page.Entries[1].Name != "big.txt" {
		t.Errorf("largest first after folders; got %v", names(page.Entries))
	}

	page, _ = ListPage(root, "", Query{Category: "Images"})
	if fmt.Sprint(names(page.Entries)) != "[pic.png]" || page.Total != 1 || page.Items != 4 {
		t.Errorf("filter: entries %v total %d items %d", names(page.Entries), page.Total, page.Items)
	}
	if page.Counts["Images"] != 1 || page.Counts["Documents"] != 2 {
		t.Errorf("counts ignore the filter: %v", page.Counts)
	}
}

func TestNewestSort(t *testing.T) {
	root := folderWith(t, "old.txt", "new.txt")
	past := time.Now().Add(-48 * time.Hour)
	os.Chtimes(filepath.Join(root.Dir(), "old.txt"), past, past)
	page, _ := ListPage(root, "", Query{Sort: SortNewest})
	if page.Entries[1].Name != "new.txt" {
		t.Errorf("got %v", names(page.Entries))
	}
}

func TestBadCursorAndBadSort(t *testing.T) {
	root := folderWith(t, "a")
	if _, err := ListPage(root, "", Query{Cursor: "%%%not-base64"}); !errors.Is(err, ErrBadCursor) {
		t.Errorf("got %v, want ErrBadCursor", err)
	}
	if _, err := ListPage(root, "", Query{Sort: "sideways"}); !errors.Is(err, ErrBadSort) {
		t.Errorf("got %v, want ErrBadSort", err)
	}
}

func BenchmarkListPage10k(b *testing.B) {
	dir := b.TempDir()
	for i := 0; i < 10000; i++ {
		os.WriteFile(filepath.Join(dir, fmt.Sprintf("file%05d.txt", i)), nil, 0o644)
	}
	root, _ := safepath.NewRoot(dir)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := ListPage(root, "", Query{Limit: 200}); err != nil {
			b.Fatal(err)
		}
	}
}
