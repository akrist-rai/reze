// Package organize tidies a folder by moving its loose files into
// sub-folders named after their category (Images, Documents, ...).
//
// It works in two steps so the user is never surprised:
//
//  1. BuildPlan looks at the folder and returns the moves it WOULD make.
//  2. Apply carries a plan out.
//
// Nothing is ever overwritten or deleted. If a name is already taken, the
// file gets a numbered suffix instead.
package organize

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"shin/internal/category"
	"shin/internal/safepath"
)

// Move is one planned rename. Both paths are relative to the root and
// slash separated, which is what the browser understands.
type Move struct {
	From     string            `json:"from"`
	To       string            `json:"to"`
	Category category.Category `json:"category"`
}

// BuildPlan lists the moves needed to organize the files directly inside
// folder. Sub-folders and hidden files are left alone, and the plan does not
// touch the disk.
func BuildPlan(root *safepath.Root, folder string) ([]Move, error) {
	dir, err := root.Resolve(folder)
	if err != nil {
		return nil, err
	}
	dirEntries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read folder: %w", err)
	}

	moves := []Move{}
	for _, de := range dirEntries {
		name := de.Name()
		if de.IsDir() || strings.HasPrefix(name, ".") || !de.Type().IsRegular() {
			continue
		}
		cat := category.Of(name)
		moves = append(moves, Move{
			From:     path.Join(root.Rel(dir), name),
			To:       path.Join(root.Rel(dir), string(cat), name),
			Category: cat,
		})
	}
	return moves, nil
}

// Failure records a move that did not happen and why.
type Failure struct {
	Move  Move   `json:"move"`
	Error string `json:"error"`
}

// Report summarises what Apply did.
type Report struct {
	Moved  []Move    `json:"moved"`
	Failed []Failure `json:"failed"`
}

// Apply performs the moves in plan. One failed move does not stop the rest;
// it is recorded in the report so the user can see exactly what happened.
func Apply(root *safepath.Root, plan []Move) Report {
	report := Report{Moved: []Move{}, Failed: []Failure{}}

	for _, m := range plan {
		done, err := applyOne(root, m)
		if err != nil {
			report.Failed = append(report.Failed, Failure{Move: m, Error: err.Error()})
			continue
		}
		report.Moved = append(report.Moved, done)
	}
	return report
}

// applyOne moves a single file and returns the move as it really happened
// (the destination may differ from the plan if the name was taken).
func applyOne(root *safepath.Root, m Move) (Move, error) {
	from, err := root.Resolve(m.From)
	if err != nil {
		return m, err
	}
	to, err := root.Resolve(m.To)
	if err != nil {
		return m, err
	}

	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return m, fmt.Errorf("create folder: %w", err)
	}
	to = freeName(to)
	if err := os.Rename(from, to); err != nil {
		return m, fmt.Errorf("move: %w", err)
	}

	m.To = root.Rel(to)
	return m, nil
}

// freeName returns p unchanged if nothing exists there, otherwise
// "name (1).ext", "name (2).ext", ... until it finds a free one.
func freeName(p string) string {
	if _, err := os.Lstat(p); os.IsNotExist(err) {
		return p
	}
	ext := filepath.Ext(p)
	base := strings.TrimSuffix(p, ext)
	for i := 1; ; i++ {
		candidate := fmt.Sprintf("%s (%d)%s", base, i, ext)
		if _, err := os.Lstat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
}
