package insight

import (
	"context"
	"math"
	"math/rand"
)

// MLP is a small neural network: one hidden layer of ReLU units and a softmax
// output, trained by stochastic gradient descent. It is here to show what
// "deep learning" does, written out so every step can be read:
//
//	input x (a TF-IDF vector)
//	  hidden = ReLU(x * W1 + b1)          "which patterns of words are present?"
//	  scores = hidden * W2 + b2
//	  probabilities = softmax(scores)     "how likely is each project?"
//
// Training nudges every weight a little in the direction that makes the
// correct project more likely (the gradient of the cross-entropy loss),
// repeating over the training files several times (epochs).
type MLP struct {
	hidden, classes int
	W1              [][]float64 // [input word][hidden unit]
	B1              []float64
	W2              [][]float64 // [hidden unit][class]
	B2              []float64
}

// NewMLP creates a network with small random weights. The seed makes runs
// repeatable. Weights start random, not zero, so the hidden units differ and
// can learn different things.
func NewMLP(dim, hidden, classes int, seed int64) *MLP {
	rng := rand.New(rand.NewSource(seed))
	m := &MLP{hidden: hidden, classes: classes, B1: make([]float64, hidden), B2: make([]float64, classes)}
	m.W1 = make([][]float64, dim)
	for i := range m.W1 {
		m.W1[i] = make([]float64, hidden)
		for j := range m.W1[i] {
			m.W1[i][j] = rng.NormFloat64() * 0.5
		}
	}
	m.W2 = make([][]float64, hidden)
	scale := math.Sqrt(2 / float64(hidden))
	for i := range m.W2 {
		m.W2[i] = make([]float64, classes)
		for j := range m.W2[i] {
			m.W2[i][j] = rng.NormFloat64() * scale
		}
	}
	return m
}

// forward runs the network. It returns the hidden activations and the class probabilities.
func (m *MLP) forward(x Vec) (hidden, probs []float64) {
	hidden = make([]float64, m.hidden)
	copy(hidden, m.B1)
	for k, idx := range x.Idx { // only the words present contribute
		row := m.W1[idx]
		for j := range hidden {
			hidden[j] += x.Val[k] * row[j]
		}
	}
	for j := range hidden {
		if hidden[j] < 0 {
			hidden[j] = 0 // ReLU
		}
	}

	probs = make([]float64, m.classes)
	copy(probs, m.B2)
	for j, h := range hidden {
		if h == 0 {
			continue
		}
		for c := range probs {
			probs[c] += h * m.W2[j][c]
		}
	}
	softmax(probs)
	return hidden, probs
}

// softmax turns scores into probabilities that add up to 1, in place.
// Subtracting the largest score first avoids overflow and changes nothing else.
func softmax(s []float64) {
	maxScore := s[0]
	for _, v := range s {
		maxScore = math.Max(maxScore, v)
	}
	sum := 0.0
	for i, v := range s {
		s[i] = math.Exp(v - maxScore)
		sum += s[i]
	}
	for i := range s {
		s[i] /= sum
	}
}

// Loss is the cross-entropy for one example: how surprised the network is by
// the right answer. 0 means certain and correct; larger is worse.
func (m *MLP) Loss(x Vec, label int) float64 {
	_, probs := m.forward(x)
	return -math.Log(math.Max(probs[label], 1e-12))
}

// Step learns from one example: it runs the network forward, works out how
// each weight contributed to the error (back-propagation), and moves each
// weight against its gradient by lr.
func (m *MLP) Step(x Vec, label int, lr float64) {
	hidden, probs := m.forward(x)

	// For softmax with cross-entropy, the gradient of the loss with respect to
	// the scores is simply (probability - 1 if correct else probability).
	dScores := probs
	dScores[label] -= 1

	// Back through the output layer. Compute the hidden gradient before
	// changing W2, because it needs the old weights.
	dHidden := make([]float64, m.hidden)
	for j := range dHidden {
		if hidden[j] > 0 { // ReLU passes the gradient only where it was active
			for c, d := range dScores {
				dHidden[j] += d * m.W2[j][c]
			}
		}
	}
	for j, h := range hidden {
		if h == 0 {
			continue
		}
		for c, d := range dScores {
			m.W2[j][c] -= lr * h * d
		}
	}
	for c, d := range dScores {
		m.B2[c] -= lr * d
	}

	// Back through the input layer. Only rows for words in x change.
	for k, idx := range x.Idx {
		row := m.W1[idx]
		for j, d := range dHidden {
			row[j] -= lr * x.Val[k] * d
		}
	}
	for j, d := range dHidden {
		m.B1[j] -= lr * d
	}
}

// Train runs several epochs over the data, visiting examples in a different
// order each time. It stops early if ctx is cancelled.
func (m *MLP) Train(ctx context.Context, X []Vec, y []int, epochs int, lr float64, seed int64, progress func(epoch int)) error {
	rng := rand.New(rand.NewSource(seed))
	order := make([]int, len(X))
	for i := range order {
		order[i] = i
	}
	for epoch := 1; epoch <= epochs; epoch++ {
		rng.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
		for n, i := range order {
			if n%256 == 0 {
				if err := ctx.Err(); err != nil {
					return err
				}
			}
			m.Step(X[i], y[i], lr)
		}
		if progress != nil {
			progress(epoch)
		}
	}
	return nil
}

// Predict returns the most probable class, or -1 for an empty vector.
func (m *MLP) Predict(x Vec) int {
	if len(x.Idx) == 0 {
		return -1
	}
	_, probs := m.forward(x)
	best := 0
	for c, p := range probs {
		if p > probs[best] {
			best = c
		}
	}
	return best
}
