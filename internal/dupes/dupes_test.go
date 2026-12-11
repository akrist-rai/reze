package dupes

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"shin/internal/safepath"
)

func put(t *testing.T, dir, name, content string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newRoot(t *testing.T) (*safepath.Root, string) {
	t.Helper()
	root, err := safepath.NewRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return root, root.Dir()
}

func TestFindsDuplicatesAcrossFolders(t *testing.T) {
	root, dir := newRoot(t)
	put(t, dir, "a.txt", "same content")
	put(t, dir, "sub/copy of a.txt", "same content")
	put(t, dir, "other.txt", "different one") // same length as nothing else
	put(t, dir, "empty1", "")
	put(t, dir, "empty2", "")

	groups, err := Find(context.Background(), root, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 {
		t.Fatalf("want 1 group, got %+v", groups)
	}
	g := groups[0]
	if len(g.Files) != 2 || g.Files[0] != "a.txt" || g.Files[1] != "sub/copy of a.txt" || g.Wasted != g.Size {
		t.Errorf("group = %+v", g)
	}
}

func TestSameSizeAndSamePrefixButDifferentEndIsNotDuplicate(t *testing.T) {
	root, dir := newRoot(t)
	big := strings.Repeat("x", prefixBytes+100)
	put(t, dir, "one.bin", big+"A")
	put(t, dir, "two.bin", big+"B") // identical for the first 64 KiB and the same length
	groups, err := Find(context.Background(), root, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 0 {
		t.Errorf("files differing only at the end must not match: %+v", groups)
	}
}

func TestBiggestSavingsFirstAndHiddenSkipped(t *testing.T) {
	root, dir := newRoot(t)
	put(t, dir, "s1", "tiny")
	put(t, dir, "s2", "tiny")
	put(t, dir, "b1", strings.Repeat("big!", 1000))
	put(t, dir, "b2", strings.Repeat("big!", 1000))
	put(t, dir, "b3", strings.Repeat("big!", 1000))
	put(t, dir, ".shin/trash/x/b1", strings.Repeat("big!", 1000)) // must be ignored

	groups, err := Find(context.Background(), root, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 || len(groups[0].Files) != 3 {
		t.Fatalf("want the 3-copy big group first, got %+v", groups)
	}
}

func TestCancelledScanReturnsContextError(t *testing.T) {
	root, dir := newRoot(t)
	put(t, dir, "a", "same")
	put(t, dir, "b", "same")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Find(ctx, root, "", nil); err == nil {
		t.Error("a cancelled scan must return an error")
	}
}

// fakeCache counts how often a hash is stored, so we can see what was read.
type fakeCache struct{ m map[string]string }

func (f *fakeCache) key(p string, size int64, mod time.Time) string {
	return fmt.Sprintf("%s|%d|%d", p, size, mod.UnixNano())
}
func (f *fakeCache) Lookup(p string, size int64, mod time.Time) (string, bool) {
	h, ok := f.m[f.key(p, size, mod)]
	return h, ok
}
func (f *fakeCache) Store(p string, size int64, mod time.Time, h string) {
	f.m[f.key(p, size, mod)] = h
}

func TestSecondScanUsesCachedHashes(t *testing.T) {
	root, dir := newRoot(t)
	put(t, dir, "a.txt", "same content")
	put(t, dir, "b.txt", "same content")
	cache := &fakeCache{m: map[string]string{}}

	first, err := FindWith(context.Background(), root, "", cache, nil)
	if err != nil || len(first) != 1 {
		t.Fatalf("first scan: %v %+v", err, first)
	}
	if len(cache.m) != 2 {
		t.Fatalf("both files should have been cached, got %d", len(cache.m))
	}

	// Poison the cache: if the second scan trusts it, it reports the poisoned
	// hashes (now different), proving it did not read the files again.
	for k := range cache.m {
		cache.m[k] = k
	}
	second, _ := FindWith(context.Background(), root, "", cache, nil)
	if len(second) != 0 {
		t.Errorf("a scan that trusts the cache must use the cached hashes: %+v", second)
	}
}
