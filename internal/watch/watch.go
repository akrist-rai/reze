// Package watch tells interested parties when a folder's contents change.
//
// It works by polling: while at least one browser tab is looking at a folder,
// one goroutine checks that folder once a second and compares a fingerprint
// of its contents with the last one. When nobody is watching a folder, no
// goroutine runs and nothing is read.
//
// Polling is less elegant than operating-system notifications (inotify and
// friends), but it needs no dependency, behaves the same on every OS, and
// is easy to follow. The Hub's interface would stay the same if the polling
// were replaced by fsnotify one day.
package watch

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

// Interval is how often a watched folder is checked.
const Interval = time.Second

// fullScanLimit: folders with more entries than this are fingerprinted by
// their own modified time and entry count only. That still catches files
// being added, removed or renamed, but not a file edited in place, and it
// keeps the check cheap on folders with tens of thousands of entries.
const fullScanLimit = 2000

// Hub shares one poller between all subscribers of the same folder.
type Hub struct {
	mu      sync.Mutex
	folders map[string]*folder // keyed by absolute folder path
	onNote  func(dir string)   // optional: called whenever any folder is notified
}

// folder is the state for one watched directory.
type folder struct {
	subscribers map[chan struct{}]struct{}
	stop        context.CancelFunc // stops the polling goroutine
}

// NewHub returns an empty Hub.
func NewHub() *Hub { return &Hub{folders: map[string]*folder{}} }

// Watch subscribes to changes in dir. Each value received on the returned
// channel means "something changed since you last looked". The channel holds
// at most one pending signal, so a burst of changes is delivered as one.
// When ctx ends, the subscription is removed (and the poller stops if it
// was the last one).
func (h *Hub) Watch(ctx context.Context, dir string) <-chan struct{} {
	ch := make(chan struct{}, 1)

	h.mu.Lock()
	f, ok := h.folders[dir]
	if !ok {
		pollCtx, cancel := context.WithCancel(context.Background())
		f = &folder{subscribers: map[chan struct{}]struct{}{}, stop: cancel}
		h.folders[dir] = f
		go h.poll(pollCtx, dir)
	}
	f.subscribers[ch] = struct{}{}
	h.mu.Unlock()

	// When the caller is done, unsubscribe. A goroutine waiting on ctx.Done()
	// is the usual way to attach cleanup to a context.
	go func() {
		<-ctx.Done()
		h.unsubscribe(dir, ch)
	}()
	return ch
}

func (h *Hub) unsubscribe(dir string, ch chan struct{}) {
	h.mu.Lock()
	defer h.mu.Unlock()
	f, ok := h.folders[dir]
	if !ok {
		return
	}
	delete(f.subscribers, ch)
	if len(f.subscribers) == 0 {
		f.stop()
		delete(h.folders, dir)
	}
}

// OnChange registers a function called with the folder's path whenever a
// notification is sent (by a poll or by Notify), even if no browser is
// currently listening to that folder. The server uses it to keep the search
// index fresh.
func (h *Hub) OnChange(fn func(dir string)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.onNote = fn
}

// Notify tells the subscribers of dir that it changed, without waiting for
// the next poll. The server calls it right after its own changes (rename,
// delete, ...) so the page updates instantly.
func (h *Hub) Notify(dir string) {
	h.mu.Lock()
	if f, ok := h.folders[dir]; ok {
		f.broadcast()
	}
	callback := h.onNote
	h.mu.Unlock()

	// Call outside the lock: the callback may take its own locks or time.
	if callback != nil {
		callback(dir)
	}
}

// broadcast must be called with the Hub's lock held.
func (f *folder) broadcast() {
	for ch := range f.subscribers {
		select {
		case ch <- struct{}{}:
		default: // a signal is already pending; one is enough
		}
	}
}

// poll runs until ctx is cancelled, comparing fingerprints once per Interval.
func (h *Hub) poll(ctx context.Context, dir string) {
	last := fingerprint(dir)
	ticker := time.NewTicker(Interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if now := fingerprint(dir); now != last {
				last = now
				h.Notify(dir)
			}
		}
	}
}

// fingerprint summarises a folder's contents as a short string. Two calls
// return the same string if and only if nothing we care about changed.
func fingerprint(dir string) string {
	info, err := os.Stat(dir)
	if err != nil {
		return "gone" // a missing folder is itself a state worth reporting once
	}
	all, err := os.ReadDir(dir)
	if err != nil {
		return "unreadable"
	}
	// Hidden entries are invisible in the dashboard, and shin itself
	// writes inside ".shin" (index, thumbnails). Counting them would make
	// every rebuild look like a change and trigger the next rebuild.
	entries := all[:0:0]
	for _, e := range all {
		if !strings.HasPrefix(e.Name(), ".") {
			entries = append(entries, e)
		}
	}
	if len(entries) > fullScanLimit {
		return fmt.Sprintf("big|%d|%d", len(entries), info.ModTime().UnixNano())
	}

	sum := sha256.New()
	for _, e := range entries { // ReadDir returns entries sorted by name
		fi, err := e.Info()
		if err != nil {
			continue
		}
		fmt.Fprintf(sum, "%s|%d|%d\n", e.Name(), fi.Size(), fi.ModTime().UnixNano())
	}
	return fmt.Sprintf("%x", sum.Sum(nil))
}
