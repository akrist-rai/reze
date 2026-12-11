// Package ops performs the file changes a user can make one at a time
// (rename, new folder, delete) and remembers every change so it can be undone.
//
// Two ideas hold it together:
//
//  1. Delete never deletes. A "deleted" file is moved into a trash folder
//     inside the shared root, so it can always be restored.
//  2. Every change is written to an append-only journal as a list of moves.
//     Undoing a change means running those moves backwards.
//
// All of shin's own data lives under safepath.ReservedDir (".shin").
package ops

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"shin/internal/safepath"
)

// Rename gives the file or folder at rel a new name in the same folder.
// It refuses to overwrite anything.
func (s *Store) Rename(rel, newName string) (Record, error) {
	if err := validName(newName); err != nil {
		return Record{}, err
	}
	from, err := s.root.Resolve(rel)
	if err != nil {
		return Record{}, err
	}
	if _, err := os.Lstat(from); err != nil {
		return Record{}, err
	}
	to := filepath.Join(filepath.Dir(from), newName)

	// A name that differs only in letter case points at the same file on a
	// case-insensitive disk. That is a legitimate rename, not a clash.
	if existing, err := os.Lstat(to); err == nil {
		self, _ := os.Lstat(from)
		if !os.SameFile(existing, self) || from == to {
			return Record{}, ErrExists
		}
	}
	if err := os.Rename(from, to); err != nil {
		return Record{}, fmt.Errorf("rename: %w", err)
	}
	return s.record(KindRename, fmt.Sprintf("Renamed %s to %s", path.Base(rel), newName),
		[]Move{{From: s.root.Rel(from), To: s.root.Rel(to)}}, nil)
}

// Mkdir creates a new folder called name inside the folder parent.
func (s *Store) Mkdir(parent, name string) (Record, error) {
	if err := validName(name); err != nil {
		return Record{}, err
	}
	dir, err := s.root.Resolve(parent)
	if err != nil {
		return Record{}, err
	}
	target := filepath.Join(dir, name)
	// Mkdir (not MkdirAll) fails if the folder exists, which is what we want.
	if err := os.Mkdir(target, 0o755); err != nil {
		if os.IsExist(err) {
			return Record{}, ErrExists
		}
		return Record{}, fmt.Errorf("create folder: %w", err)
	}
	created := s.root.Rel(target)
	return s.record(KindMkdir, "Created folder "+name, nil, []string{created})
}

// Trash moves the file or folder at rel into the trash. Nothing is deleted.
func (s *Store) Trash(rel string) (Record, error) {
	from, err := s.root.Resolve(rel)
	if err != nil {
		return Record{}, err
	}
	if from == s.root.Dir() {
		return Record{}, fmt.Errorf("%w: the shared folder itself cannot be deleted", ErrInvalidName)
	}
	if _, err := os.Lstat(from); err != nil {
		return Record{}, err
	}

	// Each trashed item gets its own numbered folder, so two files with the
	// same name never collide in the trash.
	id := newID()
	trashed := filepath.Join(s.trashDir(), id, filepath.Base(from))
	if err := os.MkdirAll(filepath.Dir(trashed), 0o755); err != nil {
		return Record{}, fmt.Errorf("prepare trash: %w", err)
	}
	if err := os.Rename(from, trashed); err != nil {
		return Record{}, fmt.Errorf("move to trash: %w", err)
	}

	// The trash path is inside the reserved folder, so it is stored as
	// a plain relative path and only this package ever resolves it.
	toRel := path.Join(safepath.ReservedDir, "trash", id, filepath.Base(from))
	return s.recordWithID(id, KindTrash, "Moved "+filepath.Base(from)+" to trash",
		[]Move{{From: s.root.Rel(from), To: toRel}}, nil)
}

// validName rejects names that could escape the folder or confuse the OS.
func validName(name string) error {
	switch {
	case strings.TrimSpace(name) == "":
		return fmt.Errorf("%w: the name is empty", ErrInvalidName)
	case name == "." || name == "..":
		return fmt.Errorf("%w: %q is not allowed", ErrInvalidName, name)
	case strings.ContainsAny(name, "/\\\x00"):
		return fmt.Errorf("%w: names cannot contain slashes", ErrInvalidName)
	case len(name) > 255:
		return fmt.Errorf("%w: the name is too long", ErrInvalidName)
	case name == safepath.ReservedDir:
		return fmt.Errorf("%w: %q is reserved", ErrInvalidName, name)
	}
	return nil
}
