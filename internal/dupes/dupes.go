// Package dupes finds files with identical contents.
//
// Comparing every file with every other would be hopeless, so the search
// narrows the candidates in three cheap-to-expensive stages:
//
//  1. Group by SIZE. Files of different sizes cannot be identical, and the
//     size is free (we already have it from the directory walk).
//  2. Within a size group, hash only the FIRST 64 KiB. Most non-duplicates
//     differ right at the start.
//  3. Hash the WHOLE file, but only for files that survived stages 1 and 2.
//
// Hashing runs on a small pool of worker goroutines, and everything checks
// the context so the user can cancel a long scan.
package dupes

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"shin/internal/safepath"
)

const prefixBytes = 64 * 1024

// Group is a set of two or more files with identical contents.
type Group struct {
	Hash   string   `json:"hash"`
	Size   int64    `json:"size"`
	Files  []string `json:"files"`  // paths relative to the root
	Wasted int64    `json:"wasted"` // bytes you would get back by keeping only one copy
}

// Progress is reported while a scan runs.
type Progress struct {
	Stage string // human-readable: "Listing files", "Reading starts", "Comparing contents"
	Done  int
	Total int
}

// HashCache lets repeated scans skip files whose contents we already hashed.
// It is an interface so this package does not depend on where hashes are kept.
type HashCache interface {
	Lookup(path string, size int64, mod time.Time) (hash string, ok bool)
	Store(path string, size int64, mod time.Time, hash string)
}

// Find is FindWith without a cache.
func Find(ctx context.Context, root *safepath.Root, folder string, report func(Progress)) ([]Group, error) {
	return FindWith(ctx, root, folder, nil, report)
}

// FindWith scans folder (and everything below it) and returns groups of
// duplicates, biggest savings first. report may be nil.
func FindWith(ctx context.Context, root *safepath.Root, folder string, cache HashCache, report func(Progress)) ([]Group, error) {
	if report == nil {
		report = func(Progress) {}
	}
	dir, err := root.Resolve(folder)
	if err != nil {
		return nil, err
	}

	// Stage 1: walk and group by size.
	report(Progress{Stage: "Listing files"})
	bySize := map[int64][]string{}
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if err != nil {
			return nil // unreadable entries are skipped, not fatal
		}
		if path != dir && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir // hidden folders, including shin's own
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil // folders and symlinks
		}
		info, err := d.Info()
		if err != nil || info.Size() == 0 {
			return nil // empty files are all "identical" and not worth reporting
		}
		bySize[info.Size()] = append(bySize[info.Size()], path)
		return nil
	})
	if err != nil {
		return nil, err
	}

	var candidates []string
	for _, paths := range bySize {
		if len(paths) > 1 {
			candidates = append(candidates, paths...)
		}
	}

	// Stage 2: hash the first 64 KiB of every candidate.
	prefixes, err := hashAll(ctx, candidates, prefixBytes, func(done int) {
		report(Progress{Stage: "Reading file starts", Done: done, Total: len(candidates)})
	})
	if err != nil {
		return nil, err
	}
	type sizeAndPrefix struct {
		size   int64
		prefix string
	}
	byPrefix := map[sizeAndPrefix][]string{}
	for _, p := range candidates {
		info, err := os.Stat(p)
		if err != nil {
			continue
		}
		key := sizeAndPrefix{info.Size(), prefixes[p]}
		byPrefix[key] = append(byPrefix[key], p)
	}
	var finalists []string
	for _, paths := range byPrefix {
		if len(paths) > 1 {
			finalists = append(finalists, paths...)
		}
	}

	// Stage 3: hash whole files, only for the finalists. Files whose hash we
	// remember from an earlier scan (same path, size and modified time) are
	// not read again.
	full := map[string]string{}
	var toHash []string
	for _, p := range finalists {
		if info, err := os.Stat(p); err == nil && cache != nil {
			if h, ok := cache.Lookup(p, info.Size(), info.ModTime()); ok {
				full[p] = h
				continue
			}
		}
		toHash = append(toHash, p)
	}
	fresh, err := hashAll(ctx, toHash, -1, func(done int) {
		report(Progress{Stage: "Comparing contents", Done: done, Total: len(toHash)})
	})
	if err != nil {
		return nil, err
	}
	for p, h := range fresh {
		full[p] = h
		if info, err := os.Stat(p); err == nil && cache != nil {
			cache.Store(p, info.Size(), info.ModTime(), h)
		}
	}

	byHash := map[string][]string{}
	for _, p := range finalists {
		if h := full[p]; h != "" {
			byHash[h] = append(byHash[h], p)
		}
	}
	return buildGroups(root, byHash), nil
}

func buildGroups(root *safepath.Root, byHash map[string][]string) []Group {
	groups := []Group{}
	for hash, paths := range byHash {
		if len(paths) < 2 {
			continue
		}
		sort.Strings(paths)
		info, err := os.Stat(paths[0])
		if err != nil {
			continue
		}
		g := Group{Hash: hash, Size: info.Size(), Wasted: info.Size() * int64(len(paths)-1)}
		for _, p := range paths {
			g.Files = append(g.Files, root.Rel(p))
		}
		groups = append(groups, g)
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].Wasted != groups[j].Wasted {
			return groups[i].Wasted > groups[j].Wasted
		}
		return groups[i].Hash < groups[j].Hash
	})
	return groups
}

// hashAll hashes every path using a pool of workers and returns path -> hash.
// limit is how many bytes to read from the start of each file; -1 means all.
// A file that cannot be read simply gets no entry.
func hashAll(ctx context.Context, paths []string, limit int64, progress func(done int)) (map[string]string, error) {
	workers := min(runtime.NumCPU(), 4)
	jobs := make(chan string)
	results := make(map[string]string, len(paths))
	var mu sync.Mutex // guards results and done
	done := 0

	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for p := range jobs { // each worker takes the next path until the channel closes
				h, err := hashFile(ctx, p, limit)
				mu.Lock()
				if err == nil {
					results[p] = h
				}
				done++
				n := done
				mu.Unlock()
				progress(n)
			}
		}()
	}

feed:
	for _, p := range paths {
		select {
		case jobs <- p:
		case <-ctx.Done():
			break feed
		}
	}
	close(jobs) // tells the workers there is no more work
	wg.Wait()

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return results, nil
}

func hashFile(ctx context.Context, path string, limit int64) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	var r io.Reader = &ctxReader{ctx: ctx, r: f}
	if limit >= 0 {
		r = io.LimitReader(r, limit)
	}
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ctxReader makes a long read stop when the context is cancelled, so
// cancelling a scan does not have to wait for a 4 GB file to finish hashing.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c *ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}
