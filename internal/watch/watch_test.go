package watch

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func waitSignal(t *testing.T, ch <-chan struct{}, within time.Duration) bool {
	t.Helper()
	select {
	case <-ch:
		return true
	case <-time.After(within):
		return false
	}
}

func TestWatchSignalsWhenAFileAppears(t *testing.T) {
	dir := t.TempDir()
	hub := NewHub()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := hub.Watch(ctx, dir)

	if waitSignal(t, ch, 300*time.Millisecond) {
		t.Fatal("nothing changed, so there must be no signal")
	}
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !waitSignal(t, ch, 3*Interval) {
		t.Fatal("expected a signal after a file was created")
	}
}

func TestNotifyIsImmediateAndCoalesced(t *testing.T) {
	dir := t.TempDir()
	hub := NewHub()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := hub.Watch(ctx, dir)

	hub.Notify(dir)
	hub.Notify(dir)
	hub.Notify(dir)
	if !waitSignal(t, ch, 100*time.Millisecond) {
		t.Fatal("Notify should signal at once")
	}
	if waitSignal(t, ch, 100*time.Millisecond) {
		t.Error("three quick notifications should arrive as one signal")
	}
}

func TestLastUnsubscribeStopsThePoller(t *testing.T) {
	dir := t.TempDir()
	hub := NewHub()
	ctx, cancel := context.WithCancel(context.Background())
	hub.Watch(ctx, dir)
	cancel()

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		hub.mu.Lock()
		n := len(hub.folders)
		hub.mu.Unlock()
		if n == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Error("the folder should be dropped once its last subscriber leaves")
}

func TestHiddenEntriesDoNotChangeTheFingerprint(t *testing.T) {
	dir := t.TempDir()
	before := fingerprint(dir)
	if err := os.MkdirAll(filepath.Join(dir, ".shin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".shin", "index.gob"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if fingerprint(dir) != before {
		t.Error("shin's own hidden data must not look like a change")
	}
}
