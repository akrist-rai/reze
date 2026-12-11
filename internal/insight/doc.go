// Package insight learns from your own code, with nothing but the standard library.
//
// The idea: every file belongs to a project, and that is a free label. So
// without anybody tagging data by hand we can ask real machine-learning
// questions:
//
//   - Which words (identifiers) make each project distinctive?
//   - Which projects resemble each other, and why?
//   - Can a model tell, from a file's words alone, which project it came from?
//     That is a genuine test: we train on most files, hide the rest, and score
//     the predictions. Three models compete, and a "always guess the biggest
//     project" baseline keeps them honest.
//   - Which other files are most similar to this one?
//
// The steps, in the order the files are meant to be read:
//
//	tokens.go      text -> word counts
//	vectors.go     word counts -> TF-IDF vectors
//	classify.go    nearest centroid and k-nearest-neighbours
//	mlp.go         a small neural network, with back-propagation written out
//	eval.go        train/test split and scoring
//	analyze.go     reading the projects and tying it all together
package insight
