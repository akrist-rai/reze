// Package browse is the read-only half of the program: listing a folder,
// summarising the whole tree and searching by name. Nothing in here changes
// the disk.
package browse

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"shin/internal/category"
	"shin/internal/safepath"
)

// Entry describes one file or folder. The `json:"..."` tags control the
// field names the browser sees.
type Entry struct {
	Name     string            `json:"name"`
	Path     string            `json:"path"` // relative to the root, slash separated
	IsDir    bool              `json:"isDir"`
	Size     int64             `json:"size"`
	Modified time.Time         `json:"modified"`
	Category category.Category `json:"category"`
}

// List returns the visible contents of one folder: folders first, then files,
// each group sorted by name.
func List(root *safepath.Root, rel string) ([]Entry, error) {
	dir, err := root.Resolve(rel)
	if err != nil {
		return nil, err
	}
	dirEntries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read folder: %w", err)
	}

	entries := make([]Entry, 0, len(dirEntries))
	for _, de := range dirEntries {
		if isHidden(de.Name()) {
			continue
		}
		entry, err := newEntry(root, filepath.Join(dir, de.Name()), de)
		if err != nil {
			continue // the file vanished between ReadDir and Info; skip it
		}
		entries = append(entries, entry)
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir // folders sort before files
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	return entries, nil
}

// CategoryStat is the running total for one category.
type CategoryStat struct {
	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`
}

// Stats summarises everything beneath the root.
type Stats struct {
	TotalFiles int                                `json:"totalFiles"`
	TotalDirs  int                                `json:"totalDirs"`
	TotalBytes int64                              `json:"totalBytes"`
	ByCategory map[category.Category]CategoryStat `json:"byCategory"`
	Largest    []Entry                            `json:"largest"`
}

// largestCount is how many "biggest files" the dashboard shows.
const largestCount = 5

// Summarize walks the whole tree once and totals it up.
// The context lets the caller abort a long walk, for example when the
// browser tab is closed.
func Summarize(ctx context.Context, root *safepath.Root) (Stats, error) {
	stats := Stats{ByCategory: make(map[category.Category]CategoryStat)}
	for _, c := range category.All() {
		stats.ByCategory[c] = CategoryStat{} // so every category appears, even when empty
	}

	err := walk(ctx, root, func(e Entry) {
		if e.IsDir {
			stats.TotalDirs++
			return
		}
		stats.TotalFiles++
		stats.TotalBytes += e.Size

		cs := stats.ByCategory[e.Category]
		cs.Files++
		cs.Bytes += e.Size
		stats.ByCategory[e.Category] = cs

		stats.Largest = keepLargest(stats.Largest, e)
	})
	return stats, err
}

// Search finds files and folders whose name contains query (case-insensitive).
// It stops after limit results so a one-letter query cannot flood the browser.
func Search(ctx context.Context, root *safepath.Root, query string, limit int) ([]Entry, error) {
	query = strings.ToLower(strings.TrimSpace(query))
	results := []Entry{}
	if query == "" {
		return results, nil
	}

	err := walk(ctx, root, func(e Entry) {
		if len(results) < limit && strings.Contains(strings.ToLower(e.Name), query) {
			results = append(results, e)
		}
	})
	return results, err
}

// All returns every visible file and folder under the root, for callers that
// build their own lookup structure from it (the search index).
func All(ctx context.Context, root *safepath.Root) ([]Entry, error) {
	var entries []Entry
	err := walk(ctx, root, func(e Entry) { entries = append(entries, e) })
	return entries, err
}

// walk visits every visible file and folder under the root, calling visit for
// each. Sharing one walker keeps Summarize and Search from duplicating logic.
func walk(ctx context.Context, root *safepath.Root, visit func(Entry)) error {
	return filepath.WalkDir(root.Dir(), func(path string, de fs.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable item: skip it rather than abort everything
		}
		if err := ctx.Err(); err != nil {
			return err // cancelled: stop the walk
		}
		if path == root.Dir() {
			return nil
		}
		if isHidden(de.Name()) {
			if de.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		entry, err := newEntry(root, path, de)
		if err != nil {
			return nil
		}
		visit(entry)
		return nil
	})
}

// newEntry builds an Entry from a directory entry.
func newEntry(root *safepath.Root, absPath string, de fs.DirEntry) (Entry, error) {
	info, err := de.Info()
	if err != nil {
		return Entry{}, err
	}
	entry := Entry{
		Name:     de.Name(),
		Path:     root.Rel(absPath),
		IsDir:    de.IsDir(),
		Size:     info.Size(),
		Modified: info.ModTime(),
	}
	if entry.IsDir {
		entry.Size = 0 // a folder's own "size" is an OS detail nobody cares about
	} else {
		entry.Category = category.Of(entry.Name)
	}
	return entry, nil
}

// keepLargest inserts e into the (small, sorted) list of biggest files.
func keepLargest(list []Entry, e Entry) []Entry {
	list = append(list, e)
	sort.Slice(list, func(i, j int) bool { return list[i].Size > list[j].Size })
	if len(list) > largestCount {
		list = list[:largestCount]
	}
	return list
}

// isHidden treats dot-files as hidden, as most file managers do.
func isHidden(name string) bool {
	return strings.HasPrefix(name, ".")
}
