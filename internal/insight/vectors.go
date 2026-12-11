package insight

import (
	"math"
	"sort"
)

// Vec is a sparse vector: only the non-zero positions are stored. A file uses
// a few hundred of the tens of thousands of known words, so this is far
// smaller than a full array. Idx is sorted ascending.
type Vec struct {
	Idx []int
	Val []float64
}

// Dot returns the dot product of two sparse vectors. Both are walked in step,
// like merging two sorted lists. When both have length 1 (see Transform), the
// dot product is their cosine similarity: 1 means identical direction, 0 means
// nothing in common.
func (a Vec) Dot(b Vec) float64 {
	sum := 0.0
	i, j := 0, 0
	for i < len(a.Idx) && j < len(b.Idx) {
		switch {
		case a.Idx[i] == b.Idx[j]:
			sum += a.Val[i] * b.Val[j]
			i++
			j++
		case a.Idx[i] < b.Idx[j]:
			i++
		default:
			j++
		}
	}
	return sum
}

// DotDense multiplies by a full-length array.
func (a Vec) DotDense(d []float64) float64 {
	sum := 0.0
	for k, idx := range a.Idx {
		sum += a.Val[k] * d[idx]
	}
	return sum
}

// Vectorizer turns word counts into TF-IDF vectors.
//
// TF-IDF scores a word highly when it is frequent in this file (term
// frequency) but rare across files (inverse document frequency). "parse"
// appearing in every file says nothing; "kalman" appearing in three files says
// a lot. It is learned from training files only (Fit), then applied to any
// file (Transform). Fitting on test files too would leak information about
// them into the model and make its score look better than it is.
type Vectorizer struct {
	index map[string]int // word -> position
	terms []string       // position -> word
	idf   []float64
}

const (
	minDocFreq    = 2   // words seen in fewer files are noise or typos
	maxDocFreqPct = 0.7 // words in more than this share of files are filler
)

// Fit learns the vocabulary and the IDF weights from documents (word counts).
// At most maxTerms words are kept, the ones used by the most files.
func Fit(docs []map[string]int, maxTerms int) *Vectorizer {
	df := map[string]int{}
	for _, d := range docs {
		for term := range d {
			df[term]++
		}
	}

	type candidate struct {
		term string
		df   int
	}
	var kept []candidate
	limit := maxDocFreqPct * float64(len(docs))
	for term, n := range df {
		if n >= minDocFreq && float64(n) <= limit {
			kept = append(kept, candidate{term, n})
		}
	}
	// Map iteration order is random in Go, so sort to make results repeatable.
	sort.Slice(kept, func(i, j int) bool {
		if kept[i].df != kept[j].df {
			return kept[i].df > kept[j].df
		}
		return kept[i].term < kept[j].term
	})
	if len(kept) > maxTerms {
		kept = kept[:maxTerms]
	}
	sort.Slice(kept, func(i, j int) bool { return kept[i].term < kept[j].term })

	v := &Vectorizer{index: make(map[string]int, len(kept)), terms: make([]string, len(kept)), idf: make([]float64, len(kept))}
	n := float64(len(docs))
	for i, c := range kept {
		v.index[c.term] = i
		v.terms[i] = c.term
		v.idf[i] = math.Log((1+n)/(1+float64(c.df))) + 1 // smoothed, always positive
	}
	return v
}

// Dim is the number of words the vectorizer knows.
func (v *Vectorizer) Dim() int { return len(v.terms) }

// Term returns the word at a position.
func (v *Vectorizer) Term(i int) string { return v.terms[i] }

// Transform converts one file's word counts into a length-1 vector. Words the
// vectorizer has never seen are ignored. A file with no known words gives an
// empty vector, which is similar to nothing.
func (v *Vectorizer) Transform(counts map[string]int) Vec {
	type entry struct {
		idx int
		val float64
	}
	var entries []entry
	for term, n := range counts {
		if i, ok := v.index[term]; ok {
			// Sub-linear term frequency: 100 uses is not 100 times as telling as 1.
			entries = append(entries, entry{i, (1 + math.Log(float64(n))) * v.idf[i]})
		}
	}
	sort.Slice(entries, func(a, b int) bool { return entries[a].idx < entries[b].idx })

	out := Vec{Idx: make([]int, len(entries)), Val: make([]float64, len(entries))}
	norm := 0.0
	for k, e := range entries {
		out.Idx[k], out.Val[k] = e.idx, e.val
		norm += e.val * e.val
	}
	if norm > 0 {
		scale := 1 / math.Sqrt(norm)
		for k := range out.Val {
			out.Val[k] *= scale
		}
	}
	return out
}
