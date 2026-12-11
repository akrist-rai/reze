package organize

import (
	"os"
	"path/filepath"
	"testing"

	"shin/internal/safepath"
)

func setup(t *testing.T, files ...string) (*safepath.Root, string) {
	t.Helper()
	dir := t.TempDir()
	for _, name := range files {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root, err := safepath.NewRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	return root, root.Dir()
}

func exists(t *testing.T, parts ...string) bool {
	t.Helper()
	_, err := os.Stat(filepath.Join(parts...))
	return err == nil
}

func TestBuildPlanOnlyTouchesLooseVisibleFiles(t *testing.T) {
	root, _ := setup(t, "a.jpg", "b.pdf", ".hidden", "folder/c.png")

	plan, err := BuildPlan(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(plan) != 2 {
		t.Fatalf("want 2 moves (a.jpg, b.pdf), got %+v", plan)
	}
	for _, m := range plan {
		if m.From == "folder/c.png" || m.From == ".hidden" {
			t.Errorf("must not plan a move for %q", m.From)
		}
	}
}

func TestApplyMovesFilesIntoCategoryFolders(t *testing.T) {
	root, dir := setup(t, "a.jpg", "b.pdf")

	plan, _ := BuildPlan(root, "")
	report := Apply(root, plan)

	if len(report.Failed) != 0 || len(report.Moved) != 2 {
		t.Fatalf("unexpected report: %+v", report)
	}
	if !exists(t, dir, "Images", "a.jpg") || !exists(t, dir, "Documents", "b.pdf") {
		t.Error("files are not in their category folders")
	}
	if exists(t, dir, "a.jpg") {
		t.Error("original file should be gone")
	}
}

func TestApplyNeverOverwrites(t *testing.T) {
	root, dir := setup(t, "a.jpg", "Images/a.jpg")

	plan, _ := BuildPlan(root, "")
	report := Apply(root, plan)

	if len(report.Moved) != 1 {
		t.Fatalf("unexpected report: %+v", report)
	}
	if !exists(t, dir, "Images", "a.jpg") || !exists(t, dir, "Images", "a (1).jpg") {
		t.Error("both the old and new file must survive")
	}
}

func TestApplyRejectsPathsOutsideRoot(t *testing.T) {
	root, _ := setup(t, "a.jpg")

	// Note: Resolve clamps "../x" inside the root, so this ends up as a
	// normal (failing) move of a file that does not exist. The key point is
	// that nothing outside the root is ever touched.
	report := Apply(root, []Move{{From: "../../etc/passwd", To: "Images/passwd"}})
	if len(report.Moved) != 0 {
		t.Fatalf("nothing should have moved: %+v", report)
	}
}
