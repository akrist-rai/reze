package ops

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"shin/internal/safepath"
)

// Errors callers can test with errors.Is. The server turns each into a
// suitable HTTP status.
var (
	ErrExists      = errors.New("something with that name already exists")
	ErrInvalidName = errors.New("invalid name")
	ErrNotFound    = errors.New("no such action")
	ErrConflict    = errors.New("cannot undo: the files have changed since")
)

// Kind says what a Record did.
type Kind string

const (
	KindRename   Kind = "rename"
	KindMkdir    Kind = "mkdir"
	KindTrash    Kind = "trash"
	KindOrganize Kind = "organize"
	kindUndo     Kind = "undo" // internal: marks another record as undone
)

// Move is one file going from one place to another (paths relative to the root).
type Move struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Record is one line of the journal: enough to show the change and reverse it.
type Record struct {
	ID      string    `json:"id"`
	Time    time.Time `json:"time"`
	Kind    Kind      `json:"kind"`
	Summary string    `json:"summary"`
	Moves   []Move    `json:"moves,omitempty"`   // undone by moving each file back
	Created []string  `json:"created,omitempty"` // folders to remove when undone
	UndoOf  string    `json:"undoOf,omitempty"`  // set only on kindUndo records
	Undone  bool      `json:"undone"`            // computed when reading, never stored
}

// Store owns the trash folder and the journal for one shared root.
type Store struct {
	mu   sync.Mutex // one change at a time keeps the journal consistent
	root *safepath.Root
}

// New returns a Store for root.
func New(root *safepath.Root) *Store { return &Store{root: root} }

func (s *Store) dataDir() string     { return filepath.Join(s.root.Dir(), safepath.ReservedDir) }
func (s *Store) trashDir() string    { return filepath.Join(s.dataDir(), "trash") }
func (s *Store) journalPath() string { return filepath.Join(s.dataDir(), "journal.jsonl") }

// abs turns a root-relative path into a real one. Unlike Root.Resolve it
// may point into the reserved folder, because only this package calls it
// and every path it receives was written by this package.
func (s *Store) abs(rel string) string { return filepath.Join(s.root.Dir(), filepath.FromSlash(rel)) }

func newID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// RecordMoves journals moves made elsewhere (organize), so they can be undone too.
func (s *Store) RecordMoves(kind Kind, summary string, moves []Move) (Record, error) {
	return s.record(kind, summary, moves, nil)
}

func (s *Store) record(kind Kind, summary string, moves []Move, created []string) (Record, error) {
	return s.recordWithID(newID(), kind, summary, moves, created)
}

func (s *Store) recordWithID(id string, kind Kind, summary string, moves []Move, created []string) (Record, error) {
	rec := Record{ID: id, Time: time.Now().UTC(), Kind: kind, Summary: summary, Moves: moves, Created: created}
	if err := s.append(rec); err != nil {
		return Record{}, err
	}
	return rec, nil
}

// append adds one JSON line to the end of the journal.
func (s *Store) append(rec Record) error {
	if err := os.MkdirAll(s.dataDir(), 0o755); err != nil {
		return fmt.Errorf("prepare journal: %w", err)
	}
	file, err := os.OpenFile(s.journalPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("open journal: %w", err)
	}
	defer file.Close()
	line, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	_, err = file.Write(append(line, '\n'))
	return err
}

// load reads the whole journal, oldest first, and works out which records
// have been undone by replaying the "undo" markers.
func (s *Store) load() ([]Record, error) {
	file, err := os.Open(s.journalPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil // no history yet
	}
	if err != nil {
		return nil, fmt.Errorf("open journal: %w", err)
	}
	defer file.Close()

	var records []Record
	undone := map[string]bool{}
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024) // organize can journal many moves on one line
	for scanner.Scan() {
		var rec Record
		if json.Unmarshal(scanner.Bytes(), &rec) != nil {
			continue // a torn last line must not break the whole history
		}
		if rec.Kind == kindUndo {
			undone[rec.UndoOf] = true
			continue
		}
		records = append(records, rec)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read journal: %w", err)
	}
	for i := range records {
		records[i].Undone = undone[records[i].ID]
	}
	return records, nil
}

// History returns up to limit records, newest first.
func (s *Store) History(limit int) ([]Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	records, err := s.load()
	if err != nil {
		return nil, err
	}
	out := make([]Record, 0, len(records))
	for i := len(records) - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, records[i])
	}
	return out, nil
}

// Undo reverses the record with the given id, or the newest one that has not
// been undone when id is empty. It checks every step first and changes
// nothing if any step would clobber a file that is there now.
func (s *Store) Undo(id string) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	records, err := s.load()
	if err != nil {
		return Record{}, err
	}
	target, ok := pick(records, id)
	if !ok {
		return Record{}, ErrNotFound
	}

	// Moves are undone in reverse order of how they were made.
	for _, m := range target.Moves {
		if _, err := os.Lstat(s.abs(m.To)); err != nil {
			return Record{}, fmt.Errorf("%w: %s is no longer there", ErrConflict, m.To)
		}
		if _, err := os.Lstat(s.abs(m.From)); err == nil {
			return Record{}, fmt.Errorf("%w: %s is occupied", ErrConflict, m.From)
		}
	}
	for _, dir := range target.Created {
		if entries, err := os.ReadDir(s.abs(dir)); err != nil || len(entries) > 0 {
			return Record{}, fmt.Errorf("%w: folder %s is not empty", ErrConflict, dir)
		}
	}

	for i := len(target.Moves) - 1; i >= 0; i-- {
		m := target.Moves[i]
		if err := os.MkdirAll(filepath.Dir(s.abs(m.From)), 0o755); err != nil {
			return Record{}, fmt.Errorf("restore folder: %w", err)
		}
		if err := os.Rename(s.abs(m.To), s.abs(m.From)); err != nil {
			return Record{}, fmt.Errorf("restore: %w", err)
		}
	}
	for _, dir := range target.Created {
		if err := os.Remove(s.abs(dir)); err != nil {
			return Record{}, fmt.Errorf("remove folder: %w", err)
		}
	}
	if target.Kind == KindTrash && len(target.Moves) == 1 {
		_ = os.Remove(filepath.Dir(s.abs(target.Moves[0].To))) // drop the now-empty trash slot
	}

	marker := Record{ID: newID(), Time: time.Now().UTC(), Kind: kindUndo, UndoOf: target.ID}
	if err := s.append(marker); err != nil {
		return Record{}, err
	}
	target.Undone = true
	return target, nil
}

// pick finds the record to undo: the one named by id, or the newest not yet undone.
func pick(records []Record, id string) (Record, bool) {
	for i := len(records) - 1; i >= 0; i-- {
		r := records[i]
		if r.Undone {
			continue
		}
		if id == "" || r.ID == id {
			return r, true
		}
	}
	return Record{}, false
}
