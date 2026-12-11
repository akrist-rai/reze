// Package index keeps a searchable copy of every file name under the root.
//
// Walking a big tree for every search is slow, so we walk once, keep the
// result in memory, and search that. The index is only a CACHE: the disk is
// always the truth, and deleting the saved index file is always safe (it is
// simply rebuilt).
//
// It uses nothing but the standard library. The Index type is small on
// purpose, so a SQLite-backed version could replace it later without
// touching the callers (see the roadmap).
package index

import (
	"context"
	"encoding/gob"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"shin/internal/browse"
	"shin/internal/safepath"
)

// Index is a snapshot of the tree. Readers and the rebuilder share it, so
// every access goes through the mutex.
type Index struct {
	mu      sync.RWMutex // many searches may read at once; a rebuild takes the write lock briefly
	entries []item
	builtAt time.Time
	file    string // where the snapshot is saved
}

// item is an Entry plus its lowercased name, computed once at build time so
// searching does not lower-case a million strings per keystroke.
type item struct {
	browse.Entry
	Lower string
}

// New returns an empty Index that saves itself to file.
func New(file string) *Index { return &Index{file: file} }

// Status describes the index for the UI.
type Status struct {
	Ready   bool      `json:"ready"`
	Entries int       `json:"entries"`
	BuiltAt time.Time `json:"builtAt"`
}

// Status reports whether the index can be searched yet.
func (ix *Index) Status() Status {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	return Status{Ready: ix.builtAt != (time.Time{}), Entries: len(ix.entries), BuiltAt: ix.builtAt}
}

// Build walks the whole tree, replaces the in-memory snapshot, and saves it.
func (ix *Index) Build(ctx context.Context, root *safepath.Root) error {
	entries, err := browse.All(ctx, root)
	if err != nil {
		return err
	}
	items := make([]item, len(entries))
	for i, e := range entries {
		items[i] = item{Entry: e, Lower: strings.ToLower(e.Name)}
	}

	ix.mu.Lock()
	ix.entries, ix.builtAt = items, time.Now()
	ix.mu.Unlock()
	return ix.save()
}

// Result is one search hit.
type Result = browse.Entry

// Search returns up to limit entries best matching query, best first.
//
// A name matches when it CONTAINS the query, or when the query's letters
// appear in it in order ("hldy" matches "holiday"). Better matches score
// higher: contiguous beats scattered, an earlier match beats a later one,
// and a match at the start of a word gets a bonus.
func (ix *Index) Search(query string, limit int) []Result {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return []Result{}
	}

	// Keep only (position, score) pairs while scanning: copying whole entries
	// for hundreds of thousands of hits would waste memory and time.
	type scored struct{ at, score int }
	var hits []scored

	ix.mu.RLock()
	defer ix.mu.RUnlock()
	for i := range ix.entries {
		it := &ix.entries[i]
		if sc := score(q, it.Lower); sc > 0 {
			hits = append(hits, scored{i, sc})
		} else if strings.Contains(strings.ToLower(it.Path), q) {
			hits = append(hits, scored{i, 10}) // matched a folder name higher up
		}
	}

	path := func(h scored) string { return ix.entries[h.at].Path }
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		pi, pj := path(hits[i]), path(hits[j])
		if len(pi) != len(pj) {
			return len(pi) < len(pj) // shallower paths first
		}
		return pi < pj
	})
	results := make([]Result, 0, min(limit, len(hits)))
	for i := 0; i < len(hits) && i < limit; i++ {
		results = append(results, ix.entries[hits[i].at].Entry)
	}
	return results
}

// Recent returns the files (not folders) changed most recently, newest first.
func (ix *Index) Recent(limit int) []Result {
	ix.mu.RLock()
	defer ix.mu.RUnlock()

	// Keep a short list sorted newest-first and insert each candidate into it.
	// That is O(n x limit), much cheaper than sorting every entry for a handful of results.
	top := make([]Result, 0, limit+1)
	for i := range ix.entries {
		e := ix.entries[i].Entry
		if e.IsDir {
			continue
		}
		if len(top) == limit && !e.Modified.After(top[limit-1].Modified) {
			continue
		}
		at := sort.Search(len(top), func(j int) bool { return top[j].Modified.Before(e.Modified) })
		top = append(top, Result{})
		copy(top[at+1:], top[at:])
		top[at] = e
		if len(top) > limit {
			top = top[:limit]
		}
	}
	return top
}

// score rates how well name (already lowercase) matches q. 0 means no match.
func score(q, name string) int {
	if i := strings.Index(name, q); i >= 0 {
		s := 100 - min(i, 40) // earlier is better
		if i == 0 || isSeparator(name[i-1]) {
			s += 30 // the match starts a word: "report" in "annual-report.pdf"
		}
		if len(name) == len(q) {
			s += 40 // exact name
		}
		return s - min(len(name)-len(q), 30)/3 // shorter names are likelier what you meant
	}

	// Subsequence match: walk the name once, consuming the query's letters in order.
	qi, s, streak := 0, 40, 0
	runes := []rune(q)
	for i, r := range name {
		if qi < len(runes) && r == runes[qi] {
			qi++
			streak++
			s += streak * 2 // consecutive letters are worth more and more
			if i == 0 || isSeparator(name[i-1]) {
				s += 8
			}
		} else {
			streak = 0
		}
	}
	if qi < len(runes) {
		return 0
	}
	return max(s-utf8.RuneCountInString(name)/2, 1)
}

func isSeparator(c byte) bool { return c == ' ' || c == '-' || c == '_' || c == '.' || c == '/' }

// --- Saving and loading --------------------------------------------------

type snapshot struct {
	BuiltAt time.Time
	Entries []browse.Entry
}

// save writes the snapshot atomically: to a temporary file first, then rename.
func (ix *Index) save() error {
	ix.mu.RLock()
	snap := snapshot{BuiltAt: ix.builtAt, Entries: make([]browse.Entry, len(ix.entries))}
	for i := range ix.entries {
		snap.Entries[i] = ix.entries[i].Entry
	}
	ix.mu.RUnlock()
	return writeGob(ix.file, snap)
}

// Load reads a saved snapshot so searches work immediately after a restart,
// while a fresh build runs in the background. A missing file is not an error.
func (ix *Index) Load() error {
	var snap snapshot
	if err := readGob(ix.file, &snap); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	items := make([]item, len(snap.Entries))
	for i, e := range snap.Entries {
		items[i] = item{Entry: e, Lower: strings.ToLower(e.Name)}
	}
	ix.mu.Lock()
	ix.entries, ix.builtAt = items, snap.BuiltAt
	ix.mu.Unlock()
	return nil
}

func writeGob(file string, v any) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), "tmp-*.gob")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := gob.NewEncoder(tmp).Encode(v); err != nil {
		tmp.Close()
		return fmt.Errorf("encode: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}

func readGob(file string, v any) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	return gob.NewDecoder(f).Decode(v)
}

func ignoreMissing(err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
