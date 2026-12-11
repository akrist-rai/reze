package insight

import (
	"math"
	"sort"
)

// Centroids is the simplest useful classifier. Each class (project) is summed
// up as one average vector, its centroid; a new file is assigned to the class
// whose centroid it points most nearly towards.
type Centroids struct {
	W [][]float64 // W[class] is a full-length vector of length 1
}

// TrainCentroids averages the training vectors of each class.
func TrainCentroids(X []Vec, y []int, classes, dim int) *Centroids {
	c := &Centroids{W: make([][]float64, classes)}
	for k := range c.W {
		c.W[k] = make([]float64, dim)
	}
	for i, x := range X {
		for k, idx := range x.Idx {
			c.W[y[i]][idx] += x.Val[k]
		}
	}
	for _, w := range c.W {
		normalize(w)
	}
	return c
}

func normalize(w []float64) {
	sum := 0.0
	for _, x := range w {
		sum += x * x
	}
	if sum > 0 {
		scale := 1 / math.Sqrt(sum)
		for i := range w {
			w[i] *= scale
		}
	}
}

// Predict returns the class whose centroid is most similar to x, or -1 when x
// is similar to none of them (an empty vector).
func (c *Centroids) Predict(x Vec) int {
	best, bestScore := -1, 0.0
	for class, w := range c.W {
		if s := x.DotDense(w); s > bestScore {
			best, bestScore = class, s
		}
	}
	return best
}

// Hit is one search result: a document position and its similarity.
type Hit struct {
	Doc   int
	Score float64
}

// Index finds the documents most similar to a query. It is an inverted index,
// the same trick search engines use: for every word, a list of the documents
// that contain it. A query then only touches documents sharing at least one
// word with it, instead of comparing against every document.
type Index struct {
	postings map[int][]posting // word position -> documents containing it
	n        int
}

type posting struct {
	doc int
	val float64
}

// NewIndex builds an index over vectors.
func NewIndex(X []Vec) *Index {
	ix := &Index{postings: map[int][]posting{}, n: len(X)}
	for doc, x := range X {
		for k, idx := range x.Idx {
			ix.postings[idx] = append(ix.postings[idx], posting{doc, x.Val[k]})
		}
	}
	return ix
}

// Nearest returns up to k documents most similar to q, best first. A document
// equal to skip is left out, so a file does not find itself (pass -1 to keep all).
func (ix *Index) Nearest(q Vec, k, skip int) []Hit {
	scores := map[int]float64{}
	for i, idx := range q.Idx {
		for _, p := range ix.postings[idx] {
			scores[p.doc] += q.Val[i] * p.val
		}
	}
	hits := make([]Hit, 0, len(scores))
	for doc, s := range scores {
		if doc != skip {
			hits = append(hits, Hit{doc, s})
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].Doc < hits[j].Doc
	})
	if len(hits) > k {
		hits = hits[:k]
	}
	return hits
}

// KNN classifies by asking the k most similar training files and letting
// them vote, each weighted by how similar it is.
type KNN struct {
	index  *Index
	labels []int
	k      int
}

// TrainKNN remembers the training set. There is nothing to learn: all the
// work happens at prediction time.
func TrainKNN(X []Vec, y []int, k int) *KNN { return &KNN{index: NewIndex(X), labels: y, k: k} }

// Predict returns the winning class, or -1 when no training file shares a word.
func (m *KNN) Predict(x Vec) int {
	votes := map[int]float64{}
	for _, h := range m.index.Nearest(x, m.k, -1) {
		votes[m.labels[h.Doc]] += h.Score
	}
	best, bestVotes := -1, 0.0
	for class, v := range votes {
		if v > bestVotes || (v == bestVotes && class < best) {
			best, bestVotes = class, v
		}
	}
	return best
}
