package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TejasMehra/RustRush/internal/rustrush"
)

func TestAssessDemoValidationAndConsent(t *testing.T) {
	if err := assess([]string{"demo", "--language", "ruby"}); err == nil || !strings.Contains(err.Error(), "choose python, python-records, python-record-count, python-record-total, go, javascript, or typescript") {
		t.Fatalf("expected unsupported-language error, got %v", err)
	}
	for _, language := range []string{"python", "python-records", "python-record-count", "python-record-total", "go", "javascript", "typescript"} {
		err := assess([]string{"demo", "--language", language})
		if err == nil || !strings.Contains(err.Error(), "--allow-execute") {
			t.Fatalf("%s: expected consent guidance, got %v", language, err)
		}
	}
}

func TestNextAssessmentDemoOutputPreservesExistingPaths(t *testing.T) {
	base := filepath.Join(t.TempDir(), "rustrush-assessment")
	path, err := nextAssessmentDemoOutput(base)
	if err != nil || path != base {
		t.Fatalf("first output = %q, %v", path, err)
	}
	if err := os.Mkdir(base, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(base+"-2", []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	path, err = nextAssessmentDemoOutput(base)
	if err != nil || path != base+"-3" {
		t.Fatalf("next output = %q, %v", path, err)
	}
	data, err := os.ReadFile(base + "-2")
	if err != nil || string(data) != "existing" {
		t.Fatalf("existing file changed: %q, %v", data, err)
	}
}

func TestAssessmentOutputLabelsInconclusiveRatio(t *testing.T) {
	var out bytes.Buffer
	renderAssessment(&out, rustrush.AssessmentReport{
		Correctness: "PASSED", Verdict: rustrush.VerdictInconclusive, GeneratedRust: "fn candidate() {}",
		Measurements: []rustrush.Measurement{
			{Name: "Baseline", Status: "measured", MedianNS: 200},
			{Name: "Rust candidate", Status: "measured", MedianNS: 100},
		},
	})
	for _, want := range []string{"automatically generated", "2.00x (inconclusive; not a validated speedup)", "Next:"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("output missing %q:\n%s", want, out.String())
		}
	}
}

func TestDemoReportReproducesDemo(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "report")
	if err := writeAssessment(dir, rustrush.AssessmentReport{}, "go"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "assessment.md"))
	if err != nil || !strings.Contains(string(data), "rustrush assess demo --language go --out NEW_REPORT_DIRECTORY --allow-execute") {
		t.Fatalf("invalid reproduction: %s %v", data, err)
	}
}

func TestAssessRequiresExplicitExecutionConsent(t *testing.T) {
	err := assess([]string{"--workload", "main.py", "--input", "input.json"})
	if err == nil || !strings.Contains(err.Error(), "--allow-execute") {
		t.Fatalf("expected consent guidance, got %v", err)
	}
}

func TestAssessDetectsUnambiguousPythonEntrypoint(t *testing.T) {
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "main.py"), []byte("pass\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := assess([]string{project, "--input", "input.json"})
	if err == nil || !strings.Contains(err.Error(), "--allow-execute") {
		t.Fatalf("expected detected workload and consent guidance, got %v", err)
	}
	if err := os.WriteFile(filepath.Join(project, "app.py"), []byte("pass\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err = assess([]string{project, "--input", "input.json"})
	if err == nil || !strings.Contains(err.Error(), "--workload") {
		t.Fatalf("expected explicit workload for ambiguous project, got %v", err)
	}
}

func TestAssessUsesExplicitFunctionSource(t *testing.T) {
	for _, target := range []string{"invoice/total.go:Total", "invoice/total.js:total", "invoice/total.ts:total"} {
		err := assess([]string{t.TempDir(), "--function", target, "--input", "input.json"})
		if err == nil || !strings.Contains(err.Error(), "--allow-execute") {
			t.Fatalf("target %s: expected consent guidance, got %v", target, err)
		}
	}
}

func TestAssessDoesNotAutoSelectPythonInMixedProject(t *testing.T) {
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "main.py"), []byte("pass\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "service.ts"), []byte("export function total(values: number[]) { return 0 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := assess([]string{project, "--input", "input.json"})
	if err == nil || !strings.Contains(err.Error(), "--workload") {
		t.Fatalf("expected an explicit workload for a mixed project, got %v", err)
	}
}

func TestAssessmentFixtureSuggestions(t *testing.T) {
	project := t.TempDir()
	if err := os.Mkdir(filepath.Join(project, "data"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"input.json", "data/inputs.json", "data/unrelated.json"} {
		if err := os.WriteFile(filepath.Join(project, path), []byte("[]"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	paths, err := assessmentFixtureSuggestions(project)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(paths, ",") != "input.json,data/inputs.json" {
		t.Fatalf("unexpected suggestions: %v", paths)
	}
}

func TestAssessmentFixtureSuggestionsIgnoreSymlinkDirectory(t *testing.T) {
	project, outside := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "input.json"), []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(project, "fixtures")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	paths, err := assessmentFixtureSuggestions(project)
	if err != nil || len(paths) != 0 {
		t.Fatalf("unexpected suggestions %v: %v", paths, err)
	}
}

func TestAssessmentReproductionIncludesSelectedPythonFunction(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "report")
	report := rustrush.AssessmentReport{
		Language: "python", Workload: "workload.py", Input: "data/input.json",
		Target: &rustrush.AssessmentFunction{Path: "app/logic.py", Function: "calculate"},
	}

	if err := writeAssessment(dir, report, ""); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "assessment.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--function app/logic.py:calculate", "--out NEW_REPORT_DIRECTORY", "--allow-execute"} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("report missing %q:\n%s", want, data)
		}
	}
}

func TestWriteAssessmentDoesNotOverwrite(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "report")
	report := rustrush.AssessmentReport{Workload: "main.py", Input: "input.json"}
	if err := writeAssessment(dir, report, ""); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(dir, "assessment.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := writeAssessment(dir, report, ""); err == nil {
		t.Fatal("existing output directory was overwritten")
	}
	after, err := os.ReadFile(filepath.Join(dir, "assessment.json"))
	if err != nil || string(before) != string(after) {
		t.Fatalf("existing report changed: %v", err)
	}
}

func TestAssessmentReproductionIncludesGoVendor(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "report")
	report := rustrush.AssessmentReport{
		Language: "go", Workload: "calc.go", Input: "input.json", GoVendor: true,
		Target: &rustrush.AssessmentFunction{Path: "calc.go", Function: "Total"},
	}
	if err := writeAssessment(dir, report, ""); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "assessment.md"))
	if err != nil || !strings.Contains(string(data), "--include-go-vendor") {
		t.Fatalf("report missing vendor option: %s, %v", data, err)
	}
}
