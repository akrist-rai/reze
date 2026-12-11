package index

import (
	"fmt"
	"sync"
	"time"
)

// Hashes remembers the content hash of files we have already read, so a
// second duplicate scan only reads files that are new or have changed.
//
// A hash is trusted only while the file's path, size and modified time are
// unchanged. If any of them differ, the cached hash is ignored.
type Hashes struct {
	mu   sync.Mutex
	m    map[string]string
	file string
}

// NewHashes returns an empty cache that saves itself to file.
func NewHashes(file string) *Hashes { return &Hashes{m: map[string]string{}, file: file} }

func hashKey(path string, size int64, mod time.Time) string {
	return fmt.Sprintf("%s|%d|%d", path, size, mod.UnixNano())
}

// Lookup returns the cached hash for a file in its current state.
func (h *Hashes) Lookup(path string, size int64, mod time.Time) (string, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	v, ok := h.m[hashKey(path, size, mod)]
	return v, ok
}

// Store remembers a hash.
func (h *Hashes) Store(path string, size int64, mod time.Time, hash string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.m[hashKey(path, size, mod)] = hash
}

// Load reads the saved cache. A missing file is not an error.
func (h *Hashes) Load() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	var m map[string]string
	if err := readGob(h.file, &m); err != nil {
		return ignoreMissing(err)
	}
	h.m = m
	return nil
}

// Save writes the cache to disk.
func (h *Hashes) Save() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return writeGob(h.file, h.m)
}
