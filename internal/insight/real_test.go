package insight

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// TestGoStandardLibraryAsProjects is a test on REAL code with REAL labels:
// each package of Go's own standard library plays the part of a project.
// It is skipped when Go's source is not installed or under -short.
func TestGoStandardLibraryAsProjects(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	goroot := os.Getenv("GOROOT")
	if goroot == "" {
		goroot = "/usr/local/go"
	}
	var sources []Source
	for _, pkg := range []string{"net/http", "image", "database/sql", "text/template", "encoding/json", "crypto/tls", "regexp", "os"} {
		dir := filepath.Join(goroot, "src", pkg)
		if _, err := os.Stat(dir); err != nil {
			t.Skip("Go source not found")
		}
		sources = append(sources, Source{Label: pkg, Dir: dir, Prefix: pkg})
	}
	docs, _, err := Load(context.Background(), sources, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, rep, err := Analyze(context.Background(), docs, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("files=%d train=%d test=%d baseline=%.2f", rep.Files, rep.Eval.Train, rep.Eval.Test, rep.Eval.Baseline)
	best := 0.0
	for _, m := range rep.Eval.Models {
		t.Logf("  %-22s %.3f", m.Name, m.Accuracy)
		if m.Accuracy > best {
			best = m.Accuracy
		}
	}
	for _, p := range rep.Projects {
		t.Logf("  %-16s %v", p.Name, p.TopTerms)
	}
	if best < rep.Eval.Baseline+0.3 {
		t.Errorf("best %.2f is not clearly above the baseline %.2f", best, rep.Eval.Baseline)
	}
}
