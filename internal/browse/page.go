package browse

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"shin/internal/category"
	"shin/internal/safepath"
)

// This file adds paging to folder listings, so a folder with 50,000 files
// can be shown a screenful at a time.
//
// The paging uses a KEYSET cursor, not page numbers. The cursor remembers the
// last item the browser received. "Give me what comes after it" stays correct
// even if files are added or removed between requests, where "give me page 3"
// would skip or repeat items.

// ErrBadCursor is returned for a cursor we did not create or cannot read.
var ErrBadCursor = errors.New("invalid cursor")

// ErrBadSort is returned for a sort name we do not know.
var ErrBadSort = errors.New("unknown sort order")

// Sort names, as the browser sends them.
const (
	SortNameAsc  = "name-asc"
	SortNameDesc = "name-desc"
	SortNewest   = "newest"
	SortOldest   = "oldest"
	SortLargest  = "largest"
	SortSmallest = "smallest"
)

// Paging limits.
const (
	DefaultLimit = 200
	MaxLimit     = 1000
)

// Query says which part of a folder the browser wants.
type Query struct {
	Sort     string            // one of the Sort constants; empty means name-asc
	Category category.Category // only files of this category; empty means everything
	Limit    int               // page size; 0 means DefaultLimit
	Cursor   string            // from the previous page's Next; empty means the first page
}

// Page is one slice of a folder plus the numbers the page header needs.
type Page struct {
	Entries []Entry                   `json:"entries"`
	Total   int                       `json:"total"`          // entries that match the filter, across all pages
	Items   int                       `json:"items"`          // everything in the folder, ignoring the filter
	Counts  map[category.Category]int `json:"counts"`         // files per category, ignoring the filter
	Next    string                    `json:"next,omitempty"` // empty on the last page
}

// ListPage returns one page of a folder.
func ListPage(root *safepath.Root, rel string, q Query) (Page, error) {
	less, err := comparator(q.Sort)
	if err != nil {
		return Page{}, err
	}
	all, err := List(root, rel)
	if err != nil {
		return Page{}, err
	}

	page := Page{Entries: []Entry{}, Items: len(all), Counts: map[category.Category]int{}}
	matching := make([]Entry, 0, len(all))
	for _, e := range all {
		if !e.IsDir {
			page.Counts[e.Category]++
		}
		if q.Category == "" || (!e.IsDir && e.Category == q.Category) {
			matching = append(matching, e)
		}
	}
	page.Total = len(matching)
	sort.SliceStable(matching, func(i, j int) bool { return less(matching[i], matching[j]) })

	// Find where this page starts: the first entry that sorts after the cursor.
	start := 0
	if q.Cursor != "" {
		anchor, err := decodeCursor(q.Cursor)
		if err != nil {
			return Page{}, err
		}
		start = sort.Search(len(matching), func(i int) bool { return less(anchor, matching[i]) })
	}

	limit := q.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	limit = min(limit, MaxLimit)

	end := min(start+limit, len(matching))
	page.Entries = append(page.Entries, matching[start:end]...)
	if end < len(matching) {
		page.Next = encodeCursor(matching[end-1])
	}
	return page, nil
}

// comparator returns "a sorts before b" for a sort name. Folders always come
// first. Ties fall back to the name and then the path, so the order is total:
// two different entries are never "equal", which keyset paging depends on.
func comparator(name string) (func(a, b Entry) bool, error) {
	byKey := map[string]func(a, b Entry) int{
		SortNameAsc:  func(a, b Entry) int { return compareNames(a.Name, b.Name) },
		SortNameDesc: func(a, b Entry) int { return compareNames(b.Name, a.Name) },
		SortNewest:   func(a, b Entry) int { return b.Modified.Compare(a.Modified) },
		SortOldest:   func(a, b Entry) int { return a.Modified.Compare(b.Modified) },
		SortLargest:  func(a, b Entry) int { return cmpInt(b.Size, a.Size) },
		SortSmallest: func(a, b Entry) int { return cmpInt(a.Size, b.Size) },
	}
	if name == "" {
		name = SortNameAsc
	}
	key, ok := byKey[name]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrBadSort, name)
	}

	return func(a, b Entry) bool {
		if a.IsDir != b.IsDir {
			return a.IsDir
		}
		if c := key(a, b); c != 0 {
			return c < 0
		}
		if c := compareNames(a.Name, b.Name); c != 0 {
			return c < 0
		}
		return a.Path < b.Path
	}, nil
}

func cmpInt(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// compareNames compares two file names the way a person expects: ignoring
// case, and treating runs of digits as numbers, so "file2" comes before "file10".
func compareNames(a, b string) int {
	a, b = strings.ToLower(a), strings.ToLower(b)
	for a != "" && b != "" {
		if isDigit(a[0]) && isDigit(b[0]) {
			na, restA := leadingDigits(a)
			nb, restB := leadingDigits(b)
			// Compare as numbers: fewer digits (after leading zeros) is smaller.
			ta, tb := strings.TrimLeft(na, "0"), strings.TrimLeft(nb, "0")
			if len(ta) != len(tb) {
				return cmpInt(int64(len(ta)), int64(len(tb)))
			}
			if c := strings.Compare(ta, tb); c != 0 {
				return c
			}
			a, b = restA, restB
			continue
		}
		ra, sa := firstRune(a)
		rb, sb := firstRune(b)
		if ra != rb {
			return cmpInt(int64(ra), int64(rb))
		}
		a, b = a[sa:], b[sb:]
	}
	return cmpInt(int64(len(a)), int64(len(b)))
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func leadingDigits(s string) (digits, rest string) {
	i := 0
	for i < len(s) && isDigit(s[i]) {
		i++
	}
	return s[:i], s[i:]
}

func firstRune(s string) (rune, int) { return utf8.DecodeRuneInString(s) }

// cursor is what we remember about the last item sent. It is encoded as
// URL-safe base64 JSON, which the browser treats as an opaque string.
type cursor struct {
	Dir      bool   `json:"d"`
	Name     string `json:"n"`
	Path     string `json:"p"`
	Size     int64  `json:"s"`
	Modified int64  `json:"m"` // Unix nanoseconds
}

func encodeCursor(e Entry) string {
	data, _ := json.Marshal(cursor{Dir: e.IsDir, Name: e.Name, Path: e.Path, Size: e.Size, Modified: e.Modified.UnixNano()})
	return base64.RawURLEncoding.EncodeToString(data)
}

// decodeCursor rebuilds a stand-in entry that sorts exactly where the last
// sent item did. It does not need to still exist on disk.
func decodeCursor(s string) (Entry, error) {
	data, err := base64.RawURLEncoding.DecodeString(s)
	var c cursor
	if err != nil || json.Unmarshal(data, &c) != nil {
		return Entry{}, ErrBadCursor
	}
	return Entry{IsDir: c.Dir, Name: c.Name, Path: c.Path, Size: c.Size, Modified: time.Unix(0, c.Modified)}, nil
}
