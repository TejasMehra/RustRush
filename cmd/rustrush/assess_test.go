package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TejasMehra/RustRush/internal/rustrush"
)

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
	for _, target := range []string{"invoice/total.go:Total", "invoice/total.js:total"} {
		err := assess([]string{t.TempDir(), "--function", target, "--input", "input.json"})
		if err == nil || !strings.Contains(err.Error(), "--allow-execute") {
			t.Fatalf("target %s: expected consent guidance, got %v", target, err)
		}
	}
}

func TestWriteAssessmentDoesNotOverwrite(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "report")
	report := rustrush.AssessmentReport{Workload: "main.py", Input: "input.json"}
	if err := writeAssessment(dir, report); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(dir, "assessment.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := writeAssessment(dir, report); err == nil {
		t.Fatal("existing output directory was overwritten")
	}
	after, err := os.ReadFile(filepath.Join(dir, "assessment.json"))
	if err != nil || string(before) != string(after) {
		t.Fatalf("existing report changed: %v", err)
	}
}
