package rustrush

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDiscoverAssessmentProjectNestedServices(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "services", "api", "package.json"), `{"dependencies":{"express":"1"}}`)
	writeTestFile(t, filepath.Join(root, "services", "api", "total.ts"), `export function total(values: number[]): number { return 0 }`)
	writeTestFile(t, filepath.Join(root, "services", "api", "total.test.ts"), `throw new Error("must not execute")`)
	writeTestFile(t, filepath.Join(root, "services", "worker", "app.py"), `raise RuntimeError("must not execute")`)
	writeTestFile(t, filepath.Join(root, "services", "go", "calc.go"), `package calc
import "net/http"
var _ = http.MethodGet
func Total(values []int64) int64 { return 0 }
`)
	discovery, err := DiscoverAssessmentProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(discovery.Languages, []string{"Go", "Python", "TypeScript"}) {
		t.Fatalf("languages: %v", discovery.Languages)
	}
	if !reflect.DeepEqual(discovery.Frameworks, []string{"Go net/http (import)", "express"}) {
		t.Fatalf("frameworks: %v", discovery.Frameworks)
	}
	want := []AssessmentSourceHint{
		{Path: "services/api/total.ts", Function: "total", Language: "TypeScript"},
		{Path: "services/go/calc.go", Function: "Total", Language: "Go"},
		{Path: "services/worker/app.py", Language: "Python"},
	}
	if !reflect.DeepEqual(discovery.Sources, want) {
		t.Fatalf("sources: %#v", discovery.Sources)
	}
	if !reflect.DeepEqual(discovery.Tests, []string{"services/api/total.test.ts"}) {
		t.Fatalf("tests: %v", discovery.Tests)
	}
}

func TestDiscoverAssessmentProjectSkipsSymlinks(t *testing.T) {
	root, external := t.TempDir(), t.TempDir()
	writeTestFile(t, filepath.Join(external, "hidden.ts"), `export function hidden() {}`)
	if err := os.Symlink(external, filepath.Join(root, "linked")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	discovery, err := DiscoverAssessmentProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(discovery.Sources) != 0 || len(discovery.Languages) != 0 {
		t.Fatalf("followed symlink: %#v", discovery)
	}
}

func TestDiscoverAssessmentProjectReportsTruncatedHints(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "many.js"), strings.Repeat("function total(values) { return 0; }\n", 25))
	discovery, err := DiscoverAssessmentProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(discovery.Sources) != 24 || !discovery.Truncated {
		t.Fatalf("expected capped hints and truncation warning: %#v", discovery)
	}
}
