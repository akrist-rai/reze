// Package jobs runs long tasks in the background and lets the browser check
// on them. A scan for duplicates can take minutes, which is far too long to
// hold one HTTP request open, so the server starts a Job, hands back its id,
// and the browser asks "how is job 7 doing?" every so often.
package jobs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
)

// State is where a job is in its life.
type State string

const (
	Running   State = "running"
	Done      State = "done"
	Failed    State = "failed"
	Cancelled State = "cancelled"
)

// ErrNotFound is returned for an unknown job id.
var ErrNotFound = errors.New("no such job")

// Snapshot is a copy of a job's state that is safe to send to the browser.
type Snapshot struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	State  State  `json:"state"`
	Stage  string `json:"stage"`
	Done   int    `json:"done"`
	Total  int    `json:"total"`
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

// Reporter is what a running task calls to publish its progress.
type Reporter func(stage string, done, total int)

// Task is the work itself. It must stop soon after ctx is cancelled.
type Task func(ctx context.Context, report Reporter) (result any, err error)

type job struct {
	snap   Snapshot
	cancel context.CancelFunc
}

// Manager owns all jobs.
type Manager struct {
	mu   sync.Mutex
	jobs map[string]*job
}

// NewManager returns an empty Manager.
func NewManager() *Manager { return &Manager{jobs: map[string]*job{}} }

// Start runs task in a new goroutine and returns the job's id immediately.
func (m *Manager) Start(kind string, task Task) string {
	idBytes := make([]byte, 6)
	_, _ = rand.Read(idBytes)
	id := hex.EncodeToString(idBytes)

	ctx, cancel := context.WithCancel(context.Background())
	j := &job{snap: Snapshot{ID: id, Kind: kind, State: Running}, cancel: cancel}

	m.mu.Lock()
	m.jobs[id] = j
	m.mu.Unlock()

	go func() {
		defer cancel()
		result, err := task(ctx, func(stage string, done, total int) {
			m.update(j, func(s *Snapshot) { s.Stage, s.Done, s.Total = stage, done, total })
		})
		m.update(j, func(s *Snapshot) {
			switch {
			case errors.Is(err, context.Canceled):
				s.State = Cancelled
			case err != nil:
				s.State, s.Error = Failed, "the task failed"
			default:
				s.State, s.Result = Done, result
			}
		})
	}()
	return id
}

// update changes a job's snapshot while holding the lock.
func (m *Manager) update(j *job, change func(*Snapshot)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	change(&j.snap)
}

// Get returns the current state of a job.
func (m *Manager) Get(id string) (Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[id]
	if !ok {
		return Snapshot{}, ErrNotFound
	}
	return j.snap, nil
}

// Cancel asks a running job to stop. It is safe to call on a finished job.
func (m *Manager) Cancel(id string) error {
	m.mu.Lock()
	j, ok := m.jobs[id]
	m.mu.Unlock()
	if !ok {
		return ErrNotFound
	}
	j.cancel()
	return nil
}
