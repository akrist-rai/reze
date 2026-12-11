package jobs

import (
	"context"
	"errors"
	"testing"
	"time"
)

func waitState(t *testing.T, m *Manager, id string, want State) Snapshot {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		snap, err := m.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if snap.State == want {
			return snap
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("job never reached %s", want)
	return Snapshot{}
}

func TestJobRunsAndReportsResult(t *testing.T) {
	m := NewManager()
	id := m.Start("test", func(ctx context.Context, report Reporter) (any, error) {
		report("working", 1, 2)
		return "answer", nil
	})
	snap := waitState(t, m, id, Done)
	if snap.Result != "answer" || snap.Stage != "working" || snap.Done != 1 || snap.Total != 2 {
		t.Errorf("snapshot = %+v", snap)
	}
}

func TestCancelStopsARunningJob(t *testing.T) {
	m := NewManager()
	id := m.Start("slow", func(ctx context.Context, report Reporter) (any, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})
	if err := m.Cancel(id); err != nil {
		t.Fatal(err)
	}
	waitState(t, m, id, Cancelled)
}

func TestFailedJobHidesInternalError(t *testing.T) {
	m := NewManager()
	id := m.Start("bad", func(ctx context.Context, report Reporter) (any, error) {
		return nil, errors.New("open /secret/path: denied")
	})
	if snap := waitState(t, m, id, Failed); snap.Error == "" || snap.Error == "open /secret/path: denied" {
		t.Errorf("error should be generic, got %q", snap.Error)
	}
}

func TestUnknownJob(t *testing.T) {
	if _, err := NewManager().Get("nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("got %v, want ErrNotFound", err)
	}
}
