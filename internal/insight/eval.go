package insight

import (
	"context"
	"fmt"
	"sort"
)

// Eval is the honest scoreboard: how well each model guessed the project of
// files it had never seen.
type Eval struct {
	Train      int            `json:"train"`
	Test       int            `json:"test"`
	Baseline   float64        `json:"baseline"` // always guessing the project with most files
	Models     []ModelScore   `json:"models"`
	PerProject []ProjectScore `json:"perProject"` // for the best model
	Best       string         `json:"best"`
	Note       string         `json:"note"`
}

// ModelScore is one model's accuracy (0 to 1) on the held-out files.
type ModelScore struct {
	Name     string  `json:"name"`
	Accuracy float64 `json:"accuracy"`
}

// ProjectScore is how many of a project's held-out files were recognised.
type ProjectScore struct {
	Name   string  `json:"name"`
	Tested int     `json:"tested"`
	Recall float64 `json:"recall"`
}

const (
	mlpHidden    = 48
	mlpEpochs    = 8
	mlpLearnRate = 0.2
	mlpMaxTrain  = 6000 // the network is the slow model, so it sees at most this many files
	minTestFiles = 10
)

// predictor is anything that can name a project for a vector.
type predictor interface{ Predict(Vec) int }

func evaluate(ctx context.Context, docs []Doc, y []int, names []string, report Progress) (Eval, error) {
	ev := Eval{Models: []ModelScore{}, PerProject: []ProjectScore{}}

	var trainCounts []map[string]int
	var trainY []int
	var testCounts []map[string]int
	var testY []int
	for i, d := range docs {
		if isTest(d.Path) {
			testCounts, testY = append(testCounts, d.Counts), append(testY, y[i])
		} else {
			trainCounts, trainY = append(trainCounts, d.Counts), append(trainY, y[i])
		}
	}
	ev.Train, ev.Test = len(trainY), len(testY)
	if ev.Test < minTestFiles || ev.Train < minTestFiles {
		ev.Note = "Too few files to test fairly."
		return ev, nil
	}

	// The vocabulary and weights come from training files only.
	report("preparing the test", 0, 0)
	vec := Fit(trainCounts, maxVocabulary)
	trainX := make([]Vec, len(trainCounts))
	for i, c := range trainCounts {
		trainX[i] = vec.Transform(c)
	}
	testX := make([]Vec, len(testCounts))
	for i, c := range testCounts {
		testX[i] = vec.Transform(c)
	}

	// Baseline: always answer with the biggest project in the training files.
	size := make([]int, len(names))
	for _, c := range trainY {
		size[c]++
	}
	biggest := 0
	for c := range size {
		if size[c] > size[biggest] {
			biggest = c
		}
	}
	hits := 0
	for _, c := range testY {
		if c == biggest {
			hits++
		}
	}
	ev.Baseline = float64(hits) / float64(len(testY))

	type run struct {
		name  string
		model predictor
	}
	var runs []run

	report("training: nearest centroid", 0, 0)
	runs = append(runs, run{"Nearest centroid", TrainCentroids(trainX, trainY, len(names), vec.Dim())})
	report("training: nearest neighbours", 0, 0)
	runs = append(runs, run{"5 nearest neighbours", TrainKNN(trainX, trainY, 5)})

	netX, netY := every(trainX, trainY, mlpMaxTrain)
	net := NewMLP(vec.Dim(), mlpHidden, len(names), 1)
	err := net.Train(ctx, netX, netY, mlpEpochs, mlpLearnRate, 2, func(epoch int) {
		report("training: neural network", epoch, mlpEpochs)
	})
	if err != nil {
		return ev, err
	}
	runs = append(runs, run{"Small neural network", net})

	report("testing", 0, 0)
	var bestPreds []int
	bestAcc := -1.0
	for _, r := range runs {
		preds := make([]int, len(testX))
		right := 0
		for i, x := range testX {
			if i%256 == 0 {
				if err := ctx.Err(); err != nil {
					return ev, err
				}
			}
			preds[i] = r.model.Predict(x)
			if preds[i] == testY[i] {
				right++
			}
		}
		acc := float64(right) / float64(len(testY))
		ev.Models = append(ev.Models, ModelScore{r.name, acc})
		if acc > bestAcc {
			bestAcc, ev.Best, bestPreds = acc, r.name, preds
		}
	}

	tested := make([]int, len(names))
	correct := make([]int, len(names))
	for i, c := range testY {
		tested[c]++
		if bestPreds[i] == c {
			correct[c]++
		}
	}
	for c, n := range names {
		if tested[c] > 0 {
			ev.PerProject = append(ev.PerProject, ProjectScore{n, tested[c], float64(correct[c]) / float64(tested[c])})
		}
	}
	sort.Slice(ev.PerProject, func(i, j int) bool { return ev.PerProject[i].Name < ev.PerProject[j].Name })

	if bestAcc <= ev.Baseline+0.05 {
		ev.Note = fmt.Sprintf("The best model barely beats always guessing %q, so these projects' words do not clearly tell them apart.", names[biggest])
	}
	return ev, nil
}

// every keeps at most limit examples, evenly spread through the data.
func every(X []Vec, y []int, limit int) ([]Vec, []int) {
	if len(X) <= limit {
		return X, y
	}
	step := float64(len(X)) / float64(limit)
	outX, outY := make([]Vec, 0, limit), make([]int, 0, limit)
	for k := 0; k < limit; k++ {
		i := int(float64(k) * step)
		outX, outY = append(outX, X[i]), append(outY, y[i])
	}
	return outX, outY
}
