package rustrush

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAssessmentRequiresConsentBeforeAccess(t *testing.T) {
	_, err := RunAssessment(context.Background(), AssessmentOptions{Project: "/nonexistent"})
	if err == nil || !strings.Contains(err.Error(), "--allow-execute") {
		t.Fatalf("expected consent error, got %v", err)
	}
}

func TestAssessmentPaths(t *testing.T) {
	for _, path := range []string{"../outside.py", "/absolute.py", "path\\outside.py", "foo;echo.py", ".git/config.py"} {
		if _, err := assessmentRelativePath(path, "workload"); err == nil {
			t.Errorf("accepted unsafe path %q", path)
		}
	}
	if got, err := assessmentRelativePath("app/invoices.py", "workload"); err != nil || filepath.ToSlash(got) != "app/invoices.py" {
		t.Fatalf("valid path rejected: %q, %v", got, err)
	}
}

func TestAssessmentFixtureValidation(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		valid       bool
	}{
		{"empty", "[]", true},
		{"integers", "[-1000000,0,1000000]", true},
		{"boolean", "[true]", false},
		{"float", "[1.0]", false},
		{"string", `["1"]`, false},
		{"null", "null", false},
		{"out of range", "[1000001]", false},
		{"trailing data", "[] []", false},
		{"too many", "[" + strings.Repeat("0,", 1000) + "0]", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := filepath.Join(t.TempDir(), "input.json")
			if err := os.WriteFile(fixture, []byte(tc.input), 0o600); err != nil {
				t.Fatal(err)
			}
			experiment, err := (pythonAssessmentAdapter{}).prepare(AssessmentFunction{Path: "app.py", Function: "f", Line: 1}, "candidate", fixture)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v, error=%v", tc.valid, err)
			}
			if tc.valid && (experiment.cases != 5 || experiment.batch < 1000 || experiment.batch > 1_000_000) {
				t.Fatalf("unexpected experiment: %+v", experiment)
			}
		})
	}
}

func TestAssessmentShortProcessSamplesRemainInconclusive(t *testing.T) {
	for _, tc := range []struct {
		name                string
		baseline, candidate uint64
		want                Verdict
	}{
		{"candidate below threshold", 20_000_000, 9_999_999, VerdictInconclusive},
		{"baseline below threshold", 9_999_999, 20_000_000, VerdictInconclusive},
		{"both at threshold", 10_000_000, 10_000_000, VerdictOptimizeFirst},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := testMeasurement("baseline", []uint64{tc.baseline, tc.baseline, tc.baseline}, 1)
			candidate := testMeasurement("candidate", []uint64{tc.candidate, tc.candidate, tc.candidate}, 1)
			verdict, reason := assessmentMeasurementVerdict(base, candidate)
			if verdict != tc.want {
				t.Fatalf("got %s (%s), want %s", verdict, reason, tc.want)
			}
		})
	}
	t.Run("one short sample", func(t *testing.T) {
		base := testMeasurement("baseline", []uint64{10_000_000, 10_000_000, 10_000_000}, 1)
		candidate := testMeasurement("candidate", []uint64{9_999_999, 10_000_000, 10_000_000}, 1)
		if verdict, _ := assessmentMeasurementVerdict(base, candidate); verdict != VerdictInconclusive {
			t.Fatalf("short individual sample produced %s", verdict)
		}
	})
}

func TestAssessmentFutureAdaptersFailClearly(t *testing.T) {
	for _, workload := range []string{"main.go", "main.js", "main.ts"} {
		if _, err := assessmentAdapterFor(workload); err == nil || !strings.Contains(err.Error(), "not implemented") {
			t.Errorf("workload %s: %v", workload, err)
		}
	}
}

func TestAssessmentProfileImpactUsesExclusiveTime(t *testing.T) {
	share, bound := assessmentProfileImpact(6, 10)
	if share == nil || bound == nil || *share != 0.6 || *bound != 2.5 {
		t.Fatalf("unexpected impact: %v, %v", share, bound)
	}
	if share, bound = assessmentProfileImpact(11, 10); share != nil || bound != nil {
		t.Fatal("invalid profiling time produced an estimate")
	}
	if share, bound = assessmentProfileImpact(10, 10); share == nil || *share != 1 || bound != nil {
		t.Fatal("100% hotspot should not produce a finite upper bound")
	}
}
