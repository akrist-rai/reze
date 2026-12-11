package insight

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"sort"
)

// Doc is one file reduced to what the models see: where it is, which project
// it belongs to (the label), and how often each word appears.
type Doc struct {
	Path   string
	Label  string
	Counts map[string]int
}

// Progress is called as the work advances. total is 0 when it is not known.
type Progress func(stage string, done, total int)

const (
	maxVocabulary     = 20000
	minFilesPerLabel  = 8 // a project with fewer files cannot be learned or tested fairly
	topTermsPerLabel  = 8
	maxSimilarPairs   = 8
	sharedTermsInPair = 5
)

// ErrTooFewProjects is returned when there is nothing to compare.
var ErrTooFewProjects = errors.New("need at least two projects with 8 or more source files each")

// Report is everything shown on the page. It is plain data, ready for JSON.
type Report struct {
	Files    int              `json:"files"`   // files analysed
	Skipped  int              `json:"skipped"` // files left out (unreadable, binary, generated)
	Dropped  []string         `json:"dropped"` // projects too small to use
	Projects []ProjectInsight `json:"projects"`
	Similar  []ProjectPair    `json:"similar"`
	Eval     Eval             `json:"eval"`
}

// ProjectInsight describes one project.
type ProjectInsight struct {
	Name     string   `json:"name"`
	Files    int      `json:"files"`
	TopTerms []string `json:"topTerms"` // words that set it apart from the others
}

// ProjectPair says two projects use similar words, and which ones they share.
type ProjectPair struct {
	A      string   `json:"a"`
	B      string   `json:"b"`
	Score  float64  `json:"score"` // cosine similarity, 0 to 1
	Shared []string `json:"shared"`
}

// Model is what stays in memory after an analysis, to answer "what is similar
// to this file?".
type Model struct {
	paths  []string
	labels []string // project name per file
	vecs   []Vec
	index  *Index
	byPath map[string]int
}

// Related is one similar file.
type Related struct {
	Path    string  `json:"path"`
	Project string  `json:"project"`
	Score   float64 `json:"score"`
}

// ErrUnknownFile is returned for a path the analysis did not read.
var ErrUnknownFile = errors.New("that file was not part of the analysis")

// Related returns the k files most similar to the one at path, from any project.
func (m *Model) Related(path string, k int) ([]Related, error) {
	i, ok := m.byPath[path]
	if !ok {
		return nil, ErrUnknownFile
	}
	var out []Related
	for _, h := range m.index.Nearest(m.vecs[i], k, i) {
		if h.Score <= 0 {
			continue
		}
		out = append(out, Related{Path: m.paths[h.Doc], Project: m.labels[h.Doc], Score: h.Score})
	}
	return out, nil
}

// Analyze runs the whole study over docs. The model is nil when the report
// explains that there was not enough to learn from.
func Analyze(ctx context.Context, docs []Doc, report Progress) (*Model, Report, error) {
	if report == nil {
		report = func(string, int, int) {}
	}
	var rep Report
	rep.Dropped = []string{}
	rep.Projects = []ProjectInsight{}
	rep.Similar = []ProjectPair{}

	docs, names, dropped := keepBigProjects(docs)
	rep.Dropped = dropped
	rep.Files = len(docs)
	if len(names) < 2 {
		return nil, rep, ErrTooFewProjects
	}
	classOf := map[string]int{}
	for i, n := range names {
		classOf[n] = i
	}
	y := make([]int, len(docs))
	counts := make([]map[string]int, len(docs))
	for i, d := range docs {
		y[i], counts[i] = classOf[d.Label], d.Counts
	}

	// 1. Learn from everything: what sets each project apart, which projects
	// resemble each other, and an index to find similar files.
	report("learning the words of your projects", 0, 0)
	vec := Fit(counts, maxVocabulary)
	X := make([]Vec, len(docs))
	for i, c := range counts {
		X[i] = vec.Transform(c)
	}
	cent := TrainCentroids(X, y, len(names), vec.Dim())
	perClass := make([]int, len(names))
	for _, c := range y {
		perClass[c]++
	}
	for i, n := range names {
		rep.Projects = append(rep.Projects, ProjectInsight{Name: n, Files: perClass[i], TopTerms: distinctTerms(cent, vec, i)})
	}
	rep.Similar = similarProjects(cent, vec, names)

	model := &Model{paths: make([]string, len(docs)), labels: make([]string, len(docs)), vecs: X, index: NewIndex(X), byPath: map[string]int{}}
	for i, d := range docs {
		model.paths[i], model.labels[i] = d.Path, d.Label
		model.byPath[d.Path] = i
	}

	// 2. Test honestly on files the models did not see.
	eval, err := evaluate(ctx, docs, y, names, report)
	if err != nil {
		return nil, rep, err
	}
	rep.Eval = eval
	return model, rep, nil
}

// keepBigProjects removes projects with too few files and returns the
// remaining docs, the project names in a fixed order, and the dropped names.
func keepBigProjects(docs []Doc) ([]Doc, []string, []string) {
	size := map[string]int{}
	for _, d := range docs {
		size[d.Label]++
	}
	names, dropped := []string{}, []string{}
	for n, c := range size {
		if c >= minFilesPerLabel {
			names = append(names, n)
		} else {
			dropped = append(dropped, fmt.Sprintf("%s (%d files)", n, c))
		}
	}
	sort.Strings(names)
	sort.Strings(dropped)
	kept := docs[:0:0]
	for _, d := range docs {
		if size[d.Label] >= minFilesPerLabel {
			kept = append(kept, d)
		}
	}
	return kept, names, dropped
}

// distinctTerms returns the words where this project's centroid stands above
// the average centroid: what makes it different, not merely what is common.
func distinctTerms(c *Centroids, vec *Vectorizer, class int) []string {
	type scored struct {
		idx   int
		score float64
	}
	dim := vec.Dim()
	var best []scored
	for t := 0; t < dim; t++ {
		mean := 0.0
		for _, w := range c.W {
			mean += w[t]
		}
		mean /= float64(len(c.W))
		if d := c.W[class][t] - mean; d > 0 {
			best = append(best, scored{t, d})
		}
	}
	sort.Slice(best, func(i, j int) bool {
		if best[i].score != best[j].score {
			return best[i].score > best[j].score
		}
		return best[i].idx < best[j].idx
	})
	out := []string{}
	for i := 0; i < len(best) && i < topTermsPerLabel; i++ {
		out = append(out, vec.Term(best[i].idx))
	}
	return out
}

func similarProjects(c *Centroids, vec *Vectorizer, names []string) []ProjectPair {
	pairs := []ProjectPair{}
	for i := range names {
		for j := i + 1; j < len(names); j++ {
			score := 0.0
			for t := range c.W[i] {
				score += c.W[i][t] * c.W[j][t]
			}
			pairs = append(pairs, ProjectPair{A: names[i], B: names[j], Score: score, Shared: sharedTerms(c.W[i], c.W[j], vec)})
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].Score != pairs[j].Score {
			return pairs[i].Score > pairs[j].Score
		}
		return pairs[i].A+pairs[i].B < pairs[j].A+pairs[j].B
	})
	if len(pairs) > maxSimilarPairs {
		pairs = pairs[:maxSimilarPairs]
	}
	return pairs
}

// sharedTerms lists the words that contribute most to the similarity of a and b.
func sharedTerms(a, b []float64, vec *Vectorizer) []string {
	type scored struct {
		idx   int
		score float64
	}
	var all []scored
	for t := range a {
		if p := a[t] * b[t]; p > 0 {
			all = append(all, scored{t, p})
		}
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].score != all[j].score {
			return all[i].score > all[j].score
		}
		return all[i].idx < all[j].idx
	})
	out := []string{}
	for i := 0; i < len(all) && i < sharedTermsInPair; i++ {
		out = append(out, vec.Term(all[i].idx))
	}
	return out
}

// isTest decides, from the path alone, whether a file is held out for testing.
// Hashing the path (instead of drawing random numbers) makes the split
// identical on every run, and a file never switches sides between runs.
func isTest(path string) bool {
	h := fnv.New32a()
	h.Write([]byte(path))
	return h.Sum32()%5 == 0 // about one file in five
}
