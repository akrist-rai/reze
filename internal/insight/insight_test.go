package insight

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestTokenize(t *testing.T) {
	tests := []struct {
		in   string
		want map[string]int
	}{
		{"parseHTTPHeader", map[string]int{"parse": 1, "http": 1, "header": 1}},
		{"parse_http_header", map[string]int{"parse": 1, "http": 1, "header": 1}},
		{"ParseHTTPHeader ParseHTTPHeader", map[string]int{"parse": 2, "http": 2, "header": 2}},
		{"x1 ab func return Kalman42Filter", map[string]int{"kalman": 1, "filter": 1}}, // short, stop words and digits dropped
		{"", map[string]int{}},
		{"héllo wörld", map[string]int{"héllo": 1, "wörld": 1}},
	}
	for _, tc := range tests {
		if got := Tokenize(tc.in); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Tokenize(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestTransformIsUnitLengthAndIgnoresUnknownWords(t *testing.T) {
	docs := []map[string]int{{"alpha": 1, "beta": 2}, {"alpha": 1, "gamma": 1}, {"beta": 1, "gamma": 3}, {"delta": 1}}
	v := Fit(docs, 100)
	x := v.Transform(map[string]int{"alpha": 3, "beta": 1, "never_seen": 9})
	norm := 0.0
	for _, val := range x.Val {
		norm += val * val
	}
	if math.Abs(norm-1) > 1e-9 {
		t.Errorf("squared length = %v, want 1", norm)
	}
	if len(x.Idx) != 2 {
		t.Errorf("expected two known words, got %d", len(x.Idx))
	}
	if got := v.Transform(map[string]int{"never_seen": 1}); len(got.Idx) != 0 {
		t.Errorf("unknown-only document should be empty, got %v", got)
	}
	if v.Dim() != 3 { // "delta" appears in one file only, so it is dropped
		t.Errorf("Dim = %d, want 3", v.Dim())
	}
}

func TestCommonWordsWeighLessThanRareOnes(t *testing.T) {
	docs := []map[string]int{
		{"common": 1, "rare": 1}, {"common": 1, "rare": 1}, {"common": 1, "other": 1},
		{"other": 1, "zzz": 1}, {"zzz": 1, "yyy": 1},
	}
	v := Fit(docs, 100)
	// "common" is in 3 of 5 files, "rare" in 2: with equal counts, the rarer word weighs more.
	x := v.Transform(map[string]int{"common": 1, "rare": 1})
	weight := map[string]float64{}
	for k, idx := range x.Idx {
		weight[v.Term(idx)] = x.Val[k]
	}
	if !(weight["rare"] > weight["common"]) {
		t.Errorf("weights = %v: the rarer word should weigh more", weight)
	}
}

func TestDotMatchesDense(t *testing.T) {
	a := Vec{Idx: []int{0, 2, 5}, Val: []float64{1, 2, 3}}
	b := Vec{Idx: []int{2, 3, 5}, Val: []float64{4, 5, 6}}
	if got := a.Dot(b); got != 2*4+3*6 {
		t.Errorf("Dot = %v", got)
	}
	dense := []float64{0, 0, 4, 5, 0, 6}
	if got := a.DotDense(dense); got != 2*4+3*6 {
		t.Errorf("DotDense = %v", got)
	}
}

// The back-propagation code is the part most likely to hide a sign error, so
// check it against the definition of a gradient: nudge a weight a tiny bit
// and see how much the loss changes.
func TestMLPGradientMatchesNumericalGradient(t *testing.T) {
	x := Vec{Idx: []int{0, 3, 4}, Val: []float64{0.6, 0.64, 0.48}}
	const label = 1
	type weight struct {
		name string
		ptr  func(*MLP) *float64
	}
	weights := []weight{
		{"W1[3][2]", func(m *MLP) *float64 { return &m.W1[3][2] }},
		{"W1[0][0]", func(m *MLP) *float64 { return &m.W1[0][0] }},
		{"B1[1]", func(m *MLP) *float64 { return &m.B1[1] }},
		{"W2[1][label]", func(m *MLP) *float64 { return &m.W2[1][label] }},
		{"W2[2][0]", func(m *MLP) *float64 { return &m.W2[2][0] }},
		{"B2[2]", func(m *MLP) *float64 { return &m.B2[2] }},
	}
	for _, w := range weights {
		// Numerical: (loss(w+h) - loss(w-h)) / 2h
		const h = 1e-6
		probe := NewMLP(6, 5, 3, 7)
		p := w.ptr(probe)
		orig := *p
		*p = orig + h
		up := probe.Loss(x, label)
		*p = orig - h
		down := probe.Loss(x, label)
		numeric := (up - down) / (2 * h)

		// Analytic: one Step with learning rate 1 changes the weight by -gradient.
		stepped := NewMLP(6, 5, 3, 7)
		before := *w.ptr(stepped)
		stepped.Step(x, label, 1)
		analytic := before - *w.ptr(stepped)

		if math.Abs(numeric-analytic) > 1e-5 {
			t.Errorf("%s: numeric gradient %.8f, analytic %.8f", w.name, numeric, analytic)
		}
	}
}

func TestMLPLearnsASeparableProblem(t *testing.T) {
	// Class 0 uses words 0-4, class 1 uses words 5-9.
	rng := rand.New(rand.NewSource(1))
	var X []Vec
	var y []int
	for i := 0; i < 200; i++ {
		class := i % 2
		var idx []int
		var val []float64
		for k := 0; k < 3; k++ {
			idx = append(idx, class*5+rng.Intn(5))
		}
		sortInts(idx)
		idx = dedupe(idx)
		for range idx {
			val = append(val, 1/math.Sqrt(float64(len(idx))))
		}
		X, y = append(X, Vec{idx, val}), append(y, class)
	}
	m := NewMLP(10, 8, 2, 3)
	before := avgLoss(m, X, y)
	if err := m.Train(context.Background(), X, y, 20, 0.3, 4, nil); err != nil {
		t.Fatal(err)
	}
	after := avgLoss(m, X, y)
	if after >= before/4 {
		t.Errorf("loss only went from %.3f to %.3f", before, after)
	}
	right := 0
	for i, x := range X {
		if m.Predict(x) == y[i] {
			right++
		}
	}
	if right < 195 {
		t.Errorf("%d of 200 right", right)
	}
}

func sortInts(a []int) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j] < a[j-1]; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}

func dedupe(a []int) []int {
	out := a[:0]
	for i, v := range a {
		if i == 0 || v != a[i-1] {
			out = append(out, v)
		}
	}
	return out
}

func avgLoss(m *MLP, X []Vec, y []int) float64 {
	sum := 0.0
	for i, x := range X {
		sum += m.Loss(x, y[i])
	}
	return sum / float64(len(X))
}

func TestTrainStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	m := NewMLP(4, 3, 2, 1)
	X := make([]Vec, 1000)
	for i := range X {
		X[i] = Vec{Idx: []int{0}, Val: []float64{1}}
	}
	if err := m.Train(ctx, X, make([]int, 1000), 5, 0.1, 1, nil); err == nil {
		t.Error("expected context error")
	}
}

func TestIndexNearestAndKNN(t *testing.T) {
	X := []Vec{
		{Idx: []int{0, 1}, Val: []float64{0.8, 0.6}},
		{Idx: []int{0, 1}, Val: []float64{0.6, 0.8}},
		{Idx: []int{5, 6}, Val: []float64{0.6, 0.8}},
	}
	ix := NewIndex(X)
	hits := ix.Nearest(X[0], 5, 0)
	if len(hits) != 1 || hits[0].Doc != 1 { // doc 2 shares no word, doc 0 is skipped
		t.Errorf("hits = %+v", hits)
	}
	knn := TrainKNN(X, []int{0, 0, 1}, 3)
	if got := knn.Predict(Vec{Idx: []int{5}, Val: []float64{1}}); got != 1 {
		t.Errorf("KNN predicted %d, want 1", got)
	}
	if got := knn.Predict(Vec{Idx: []int{9}, Val: []float64{1}}); got != -1 {
		t.Errorf("KNN with no shared word predicted %d, want -1", got)
	}
}

// themes builds fake "projects" from word lists: each project mostly uses its
// own vocabulary plus a little shared filler. This is SYNTHETIC data for
// checking the code; it says nothing about real accuracy.
func themes(filesPer int) []Doc {
	vocab := map[string][]string{
		"drone":  {"altitude", "rotor", "gyro", "throttle", "yaw", "pitch", "telemetry", "propeller", "kalman", "imu"},
		"shop":   {"cart", "invoice", "checkout", "coupon", "sku", "inventory", "shipping", "refund", "catalog", "order"},
		"anime":  {"episode", "manga", "studio", "season", "character", "genre", "subtitle", "opening", "voice", "arc"},
		"shared": {"config", "handler", "request", "buffer", "logger"},
	}
	rng := rand.New(rand.NewSource(5))
	var docs []Doc
	for _, project := range []string{"drone", "shop", "anime"} {
		for i := 0; i < filesPer; i++ {
			counts := map[string]int{}
			for k := 0; k < 12; k++ {
				counts[vocab[project][rng.Intn(10)]]++
			}
			for k := 0; k < 3; k++ {
				counts[vocab["shared"][rng.Intn(5)]]++
			}
			docs = append(docs, Doc{Path: fmt.Sprintf("%s/file%02d.go", project, i), Label: project, Counts: counts})
		}
	}
	return docs
}

func TestAnalyzeOnSyntheticProjects(t *testing.T) {
	model, rep, err := Analyze(context.Background(), themes(40), nil)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Files != 120 || len(rep.Projects) != 3 {
		t.Fatalf("files = %d, projects = %d", rep.Files, len(rep.Projects))
	}
	if rep.Eval.Test < 10 || rep.Eval.Baseline > 0.5 {
		t.Errorf("eval = %+v", rep.Eval)
	}
	for _, m := range rep.Eval.Models {
		if m.Accuracy < 0.9 {
			t.Errorf("%s accuracy %.2f on an easy problem", m.Name, m.Accuracy)
		}
	}
	for _, p := range rep.Projects {
		if p.Name == "drone" && !contains(p.TopTerms, "altitude", "rotor", "gyro", "throttle", "yaw", "pitch", "telemetry", "propeller", "kalman", "imu") {
			t.Errorf("drone terms = %v", p.TopTerms)
		}
		for _, term := range p.TopTerms {
			if strings.Contains("config handler request buffer logger", term) {
				t.Errorf("%s: shared filler word %q listed as distinctive", p.Name, term)
			}
		}
	}

	related, err := model.Related("shop/file00.go", 3)
	if err != nil || len(related) != 3 {
		t.Fatalf("related = %v, err = %v", related, err)
	}
	for _, r := range related {
		if r.Project != "shop" {
			t.Errorf("related file from %s, want shop", r.Project)
		}
	}
	if _, err := model.Related("nope.go", 3); err != ErrUnknownFile {
		t.Errorf("err = %v", err)
	}
}

func contains(list []string, options ...string) bool {
	for _, item := range list {
		for _, o := range options {
			if item == o {
				return true
			}
		}
	}
	return false
}

func TestAnalyzeIsRepeatable(t *testing.T) {
	_, a, _ := Analyze(context.Background(), themes(30), nil)
	_, b, _ := Analyze(context.Background(), themes(30), nil)
	if !reflect.DeepEqual(a, b) {
		t.Error("two runs on the same data gave different reports")
	}
}

func TestAnalyzeNeedsTwoProjects(t *testing.T) {
	docs := themes(20)
	var one []Doc
	for _, d := range docs {
		if d.Label == "shop" {
			one = append(one, d)
		}
	}
	one = append(one, Doc{Path: "tiny/a.go", Label: "tiny", Counts: map[string]int{"alpha": 1}})
	_, rep, err := Analyze(context.Background(), one, nil)
	if err != ErrTooFewProjects {
		t.Errorf("err = %v", err)
	}
	if len(rep.Dropped) != 1 || !strings.HasPrefix(rep.Dropped[0], "tiny") {
		t.Errorf("dropped = %v", rep.Dropped)
	}
}

func TestHoldOutSplitIsStable(t *testing.T) {
	test := 0
	for i := 0; i < 1000; i++ {
		p := fmt.Sprintf("dir/file%d.go", i)
		if isTest(p) != isTest(p) {
			t.Fatal("split changed between calls")
		}
		if isTest(p) {
			test++
		}
	}
	if test < 150 || test > 250 {
		t.Errorf("%d of 1000 held out; expected about 200", test)
	}
}

func TestLoadSkipsBinaryAndHugeFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("good.go", "package x\nfunc parseHeader() { buffer := readRequest(); logger.Print(buffer) }\n")
	write("bin.go", "package x\x00\x00 parseHeader readRequest logger buffer handler")
	write("min.js", strings.Repeat("var abcdef=function(){return longname};", 100)) // one very long line
	write("node_modules/dep/index.js", "function parseHeader() { buffer logger request handler }")
	write("notes.txt", "parse header buffer logger request handler") // not a readable extension

	docs, skipped, err := Load(context.Background(), []Source{{Label: "p", Dir: dir, Prefix: "code/p"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(docs) != 1 || docs[0].Path != "code/p/good.go" || skipped != 2 {
		t.Errorf("docs = %+v, skipped = %d", docs, skipped)
	}
}

// The browser reads these lists directly, so an empty list must be [] and never null.
func TestReportJSONHasNoNullLists(t *testing.T) {
	_, rep, _ := Analyze(context.Background(), themes(30), nil)
	data, _ := json.Marshal(rep)
	if strings.Contains(string(data), "null") {
		t.Errorf("report JSON contains null: %s", data)
	}
}
