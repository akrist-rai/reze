package insight

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"shin/internal/projects"
)

// Source is one project to read.
type Source struct {
	Label  string // project name
	Dir    string // absolute folder
	Prefix string // slash path of the folder relative to the shared folder
}

// Limits keep one analysis from reading the whole disk.
const (
	maxFileBytes       = 256 << 10
	maxFilesPerProject = 3000
	maxFilesTotal      = 20000
	maxAvgLineLength   = 300 // longer on average means minified or generated
)

// readable lists the extensions worth learning from: source code and prose.
var readable = map[string]bool{
	".go": true, ".py": true, ".js": true, ".mjs": true, ".jsx": true, ".ts": true, ".tsx": true,
	".c": true, ".h": true, ".cpp": true, ".cc": true, ".hpp": true, ".rs": true, ".java": true,
	".kt": true, ".swift": true, ".rb": true, ".php": true, ".cs": true, ".sh": true, ".lua": true,
	".dart": true, ".scala": true, ".r": true, ".m": true, ".v": true, ".vhd": true, ".ino": true,
	".md": true, ".sql": true,
}

// Load reads the source files of each project and counts their words. It
// returns how many files it had to skip (too big, binary, generated).
func Load(ctx context.Context, sources []Source, report Progress) ([]Doc, int, error) {
	if report == nil {
		report = func(string, int, int) {}
	}
	var docs []Doc
	skipped := 0

	for _, src := range sources {
		perProject := 0
		err := filepath.WalkDir(src.Dir, func(path string, d fs.DirEntry, err error) error {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if path != src.Dir && projects.ShouldSkipDir(d.Name()) {
					return fs.SkipDir
				}
				return nil
			}
			if !readable[strings.ToLower(filepath.Ext(d.Name()))] || !d.Type().IsRegular() {
				return nil
			}
			if perProject >= maxFilesPerProject || len(docs) >= maxFilesTotal {
				return fs.SkipAll
			}
			counts, ok := readCounts(path)
			if !ok {
				skipped++
				return nil
			}
			rel, _ := filepath.Rel(src.Dir, path)
			docPath := filepath.ToSlash(rel)
			if src.Prefix != "" {
				docPath = src.Prefix + "/" + docPath
			}
			docs = append(docs, Doc{Path: docPath, Label: src.Label, Counts: counts})
			perProject++
			if len(docs)%50 == 0 {
				report("reading source files", len(docs), 0)
			}
			return nil
		})
		if err != nil {
			return nil, skipped, err
		}
	}
	report("reading source files", len(docs), len(docs))
	return docs, skipped, nil
}

// readCounts returns the word counts of one file, or false if it is not
// suitable: too big, binary, minified, or with almost no words.
func readCounts(path string) (map[string]int, bool) {
	info, err := os.Stat(path)
	if err != nil || info.Size() == 0 || info.Size() > maxFileBytes {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	head := data
	if len(head) > 4096 {
		head = head[:4096]
	}
	if bytes.IndexByte(head, 0) >= 0 { // a zero byte means binary
		return nil, false
	}
	if len(data)/(bytes.Count(data, []byte{'\n'})+1) > maxAvgLineLength {
		return nil, false
	}
	counts := Tokenize(string(data))
	if len(counts) < 5 {
		return nil, false
	}
	return counts, true
}
