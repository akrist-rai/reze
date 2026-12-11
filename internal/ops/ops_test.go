package ops

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"shin/internal/safepath"
)

// setup returns a Store over a temp folder containing a.txt and b.txt.
func setup(t *testing.T) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root, err := safepath.NewRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	return New(root), root.Dir()
}

func exists(dir, name string) bool {
	_, err := os.Lstat(filepath.Join(dir, name))
	return err == nil
}

func TestRenameAndUndo(t *testing.T) {
	s, dir := setup(t)

	if _, err := s.Rename("a.txt", "z.txt"); err != nil {
		t.Fatal(err)
	}
	if exists(dir, "a.txt") || !exists(dir, "z.txt") {
		t.Fatal("rename did not happen")
	}
	if _, err := s.Undo(""); err != nil {
		t.Fatal(err)
	}
	if !exists(dir, "a.txt") || exists(dir, "z.txt") {
		t.Fatal("undo did not restore the name")
	}
}

func TestRenameNeverOverwrites(t *testing.T) {
	s, _ := setup(t)
	if _, err := s.Rename("a.txt", "b.txt"); !errors.Is(err, ErrExists) {
		t.Errorf("got %v, want ErrExists", err)
	}
}

func TestRenameRejectsBadNames(t *testing.T) {
	s, _ := setup(t)
	for _, name := range []string{"", "  ", ".", "..", "x/y", `x\y`, ".shin"} {
		if _, err := s.Rename("a.txt", name); !errors.Is(err, ErrInvalidName) {
			t.Errorf("name %q: got %v, want ErrInvalidName", name, err)
		}
	}
}

func TestTrashAndRestore(t *testing.T) {
	s, dir := setup(t)

	rec, err := s.Trash("a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if exists(dir, "a.txt") {
		t.Fatal("file should be gone from its folder")
	}
	if !exists(dir, rec.Moves[0].To) {
		t.Fatal("file should be in the trash, not deleted")
	}

	if _, err := s.Undo(rec.ID); err != nil {
		t.Fatal(err)
	}
	if !exists(dir, "a.txt") {
		t.Fatal("restore did not bring the file back")
	}
}

func TestUndoRefusesToOverwrite(t *testing.T) {
	s, dir := setup(t)
	if _, err := s.Trash("a.txt"); err != nil {
		t.Fatal(err)
	}
	// Someone creates a new a.txt meanwhile.
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Undo(""); !errors.Is(err, ErrConflict) {
		t.Fatalf("got %v, want ErrConflict", err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(data) != "new" {
		t.Error("the newer file was overwritten")
	}
}

func TestMkdirUndoOnlyWhenEmpty(t *testing.T) {
	s, dir := setup(t)
	if _, err := s.Mkdir("", "docs"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Mkdir("", "docs"); !errors.Is(err, ErrExists) {
		t.Errorf("duplicate folder: got %v, want ErrExists", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docs", "x"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Undo(""); !errors.Is(err, ErrConflict) {
		t.Errorf("non-empty folder: got %v, want ErrConflict", err)
	}
}

func TestUndoWalksBackThroughHistory(t *testing.T) {
	s, dir := setup(t)
	s.Rename("a.txt", "one.txt")
	s.Rename("one.txt", "two.txt")

	s.Undo("")
	if !exists(dir, "one.txt") {
		t.Fatal("first undo should revert the latest rename")
	}
	s.Undo("")
	if !exists(dir, "a.txt") {
		t.Fatal("second undo should revert the earlier rename")
	}
	if _, err := s.Undo(""); !errors.Is(err, ErrNotFound) {
		t.Errorf("nothing left to undo: got %v, want ErrNotFound", err)
	}

	history, _ := s.History(10)
	if len(history) != 2 || !history[0].Undone || !history[1].Undone {
		t.Errorf("history should list two undone records, got %+v", history)
	}
}

func TestCannotTrashTheRootOrReservedFolder(t *testing.T) {
	s, _ := setup(t)
	if _, err := s.Trash(""); err == nil {
		t.Error("trashing the root must fail")
	}
	if _, err := s.Trash(".shin/journal.jsonl"); !errors.Is(err, safepath.ErrReserved) {
		t.Errorf("got %v, want ErrReserved", err)
	}
}
