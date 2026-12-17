package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TejasMehra/RustRush/internal/rustrush"
)

func TestShareSafeAssessmentHTMLOmitsPrivateDataAndRejectsUnsafeNames(t *testing.T) {
	dir := t.TempDir()
	report := rustrush.AssessmentReport{
		Language: "python", Workload: "private-workload-path", Input: "private-input-path",
		Target:           &rustrush.AssessmentFunction{Path: "private-source-path", Function: `sum<script>alert(1)</script>`},
		GeneratedRust:    "private-generated-source",
		Skipped:          []string{"private-skipped-diagnostic"},
		Reason:           "private-failure-diagnostic",
		Limitations:      []string{"private-provider-configuration"},
		GenerationMethod: "ai-assisted",
		Correctness:      "PASSED", Cases: 6, RepresentativeCases: 2, GeneratedCases: 4,
		Verdict: rustrush.VerdictInconclusive,
		Measurements: []rustrush.Measurement{
			{Name: "Baseline", Status: "measured", MedianNS: 20_000_000, CoefficientOfVariation: 0.12},
			{Name: "Rust candidate", Status: "measured", MedianNS: 10_000_000, CoefficientOfVariation: 0.08},
		},
	}
	if err := writeShareSafeAssessmentHTML(dir, report); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "assessment.html"))
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	for _, private := range []string{"private-workload-path", "private-input-path", "private-source-path",
		"private-generated-source", "private-skipped-diagnostic", "private-failure-diagnostic", "private-provider-configuration", "<script>"} {
		if strings.Contains(content, private) {
			t.Errorf("share-safe HTML exposed %q", private)
		}
	}
	for _, want := range []string{"Not selected", "ai-assisted", "6 cases passed", "20.000 ms",
		"12.0%", "2.00x", "not a validated speedup", "rustrush assess ."} {
		if !strings.Contains(content, want) {
			t.Errorf("share-safe HTML missing %q", want)
		}
	}
	if err := writeShareSafeAssessmentHTML(dir, report); err == nil {
		t.Fatal("share-safe HTML overwrote an existing report")
	}
}

func TestShareSafeAssessmentHTMLDoesNotRecommendFailedCandidate(t *testing.T) {
	dir := t.TempDir()
	if err := writeShareSafeAssessmentHTML(dir, rustrush.AssessmentReport{
		Correctness: "FAILED", Verdict: rustrush.VerdictPort,
	}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "assessment.html"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "Worth investigating this function") {
		t.Fatal("failed correctness was presented as a recommendation")
	}
}

func TestRecordAssessmentReportsOmitUnequalRatio(t *testing.T) {
	for _, lang := range []string{"python", "javascript", "typescript"} {
		dir := t.TempDir()
		report := rustrush.AssessmentReport{Language: lang, PreExtractedFields: true, Correctness: "PASSED", Verdict: rustrush.VerdictInconclusive,
			Measurements: []rustrush.Measurement{{Name: "Baseline", Status: "measured", MedianNS: 40000000}, {Name: "Rust candidate", Status: "measured", MedianNS: 10000000}}}
		var out strings.Builder
		renderAssessment(&out, report)
		if err := writeShareSafeAssessmentHTML(dir, report); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(dir, "assessment.html"))
		if err != nil || strings.Contains(out.String()+string(data), "4.00x") || !strings.Contains(string(data), "pre-extracted") || !strings.Contains(string(data), "exclude startup") {
			t.Fatalf("%s: incorrect record timing disclosure: %v", lang, err)
		}
	}
}
