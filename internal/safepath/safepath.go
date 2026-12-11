// Package safepath is the security boundary of the whole program.
//
// The browser sends us paths like "photos/2024/cat.jpg". We must never let
// such a path escape the folder the user chose to share (the "root"), for
// example with "../../etc/passwd" or through a symbolic link.
//
// Every other package takes a *Root and asks it to resolve paths, so this
// is the only place where that check has to be right.
package safepath

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// ErrOutsideRoot is returned when a path would leave the shared folder.
// Callers compare against it with errors.Is.
var ErrOutsideRoot = errors.New("path is outside the shared folder")

// ReservedDir is the folder inside the root where shin keeps its own
// data (the trash and the undo journal). Resolve refuses to hand it out, so
// the browser can never list, read, or overwrite it by path.
const ReservedDir = ".shin"

// ErrReserved is returned for paths that point into ReservedDir.
var ErrReserved = errors.New("that path is reserved for shin itself")

// Root is a directory that the program is allowed to touch.
type Root struct {
	abs string // absolute path with symlinks resolved
}

// NewRoot validates dir and returns a Root for it.
func NewRoot(dir string) (*Root, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("make %q absolute: %w", dir, err)
	}
	// Resolve symlinks once up front so later comparisons are apples to apples.
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, fmt.Errorf("resolve %q: %w", abs, err)
	}
	info, err := os.Stat(real)
	if err != nil {
		return nil, fmt.Errorf("stat %q: %w", real, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%q is not a directory", real)
	}
	return &Root{abs: real}, nil
}

// Dir returns the absolute path of the root folder.
func (r *Root) Dir() string { return r.abs }

// Resolve converts a browser path (slash separated, relative to the root)
// into an absolute operating-system path that is guaranteed to be inside
// the root. The empty string and "/" both mean the root itself.
func (r *Root) Resolve(rel string) (string, error) {
	// path.Clean works on URL-style paths. Prefixing "/" first means ".."
	// can never climb above the top: Clean("/../../x") is "/x".
	cleaned := strings.TrimPrefix(path.Clean("/"+rel), "/")
	if first, _, _ := strings.Cut(cleaned, "/"); first == ReservedDir {
		return "", fmt.Errorf("%w: %q", ErrReserved, rel)
	}
	full := filepath.Join(r.abs, filepath.FromSlash(cleaned))

	// Cleaning handles "..", but not symlinks. A link inside the root could
	// point anywhere, so resolve it and check where it really leads.
	target := full
	if resolved, err := filepath.EvalSymlinks(full); err == nil {
		target = resolved
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("resolve %q: %w", rel, err)
	}
	if !r.contains(target) {
		return "", fmt.Errorf("%w: %q", ErrOutsideRoot, rel)
	}
	return full, nil
}

// Rel is the reverse of Resolve: it turns an absolute path inside the root
// back into the slash-separated form the browser uses.
func (r *Root) Rel(abs string) string {
	rel, err := filepath.Rel(r.abs, abs)
	if err != nil || rel == "." {
		return ""
	}
	return filepath.ToSlash(rel)
}

// contains reports whether p is the root or lives somewhere beneath it.
func (r *Root) contains(p string) bool {
	rel, err := filepath.Rel(r.abs, p)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}
