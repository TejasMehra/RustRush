package rustrush

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAssessmentDockerCorrectnessFailuresAreInconclusive(t *testing.T) {
	if os.Getenv("RUSTRUSH_ASSESS_DOCKER_TESTS") != "1" {
		t.Skip("set RUSTRUSH_ASSESS_DOCKER_TESTS=1 to run real Docker assessment tests")
	}

	for _, tc := range []struct {
		name, baseline, candidate, correctness string
	}{
		{
			"mismatch",
			"def f(values: list[int]) -> int:\n    return 0\n",
			"fn candidate(_: &[i64]) -> Result<i64, &'static str> { Ok(92731) }\n",
			"FAILED",
		},
		{
			"overflow",
			"def f(values: list[int]) -> int:\n    return 0\n",
			"fn candidate(_: &[i64]) -> Result<i64, &'static str> { std::hint::black_box(i64::MAX).checked_add(1).ok_or(\"overflow\") }\n",
			"INCOMPLETE",
		},
		{
			"nondeterministic baseline",
			"counter = 0\ndef f(values: list[int]) -> int:\n    global counter\n    counter += 1\n    return counter\n",
			"fn candidate(_: &[i64]) -> Result<i64, &'static str> { Ok(0) }\n",
			"INCOMPLETE",
		},
		{
			"compilation failure",
			"def f(values: list[int]) -> int:\n    return 0\n",
			"not valid Rust\n",
			"NOT_RUN",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			workspace, project := t.TempDir(), t.TempDir()
			writeTestFile(t, filepath.Join(project, "app.py"), tc.baseline)
			fixture := filepath.Join(project, "input.json")
			writeTestFile(t, fixture, "[92731]")
			line := 1
			if tc.name == "nondeterministic baseline" {
				line = 2
			}
			adapter := pythonAssessmentAdapter{}
			runtime, err := newAssessmentRuntime(context.Background(), workspace, project, adapter.image(), 60*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			if err := adapter.setup(runtime.tools); err != nil {
				t.Fatal(err)
			}
			experiment, err := adapter.prepare(AssessmentFunction{Path: "app.py", Function: "f", Line: line}, tc.candidate, fixture)
			if err != nil {
				t.Fatal(err)
			}
			report, err := runtime.compare(context.Background(), AssessmentReport{
				Verdict: VerdictInconclusive, Correctness: "NOT_RUN",
			}, experiment, AssessmentOptions{Repetitions: 3, Timeout: 60 * time.Second})
			if err != nil {
				t.Fatal(err)
			}
			if report.Verdict != VerdictInconclusive || report.Correctness != tc.correctness {
				t.Fatalf("unexpected result: verdict=%s correctness=%s reason=%s", report.Verdict, report.Correctness, report.Reason)
			}
			data, err := json.Marshal(report)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(data), "92731") {
				t.Fatal("assessment report exposed fixture or captured output")
			}
		})
	}
}

func TestAssessmentDockerPythonRangeDefaults(t *testing.T) {
	if os.Getenv("RUSTRUSH_ASSESS_DOCKER_TESTS") != "1" {
		t.Skip("set RUSTRUSH_ASSESS_DOCKER_TESTS=1 to run real Docker assessment tests")
	}
	const source = `from typing import List
def f(values: List[int], gap: int = 1) -> int:
    count = 0
    for i in range(len(values) - gap):
        if values[i] < values[i + gap]:
            count += 1
    return count
`
	for _, tc := range []struct {
		name, suffix, correctness string
	}{
		{"default argument", "", "PASSED"},
		{"changed default", "\nf.__defaults__ = (3,)\n", "INCOMPLETE"},
		{"shadowed range", "\nrange = lambda n: []\n", "INCOMPLETE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			workspace, project := t.TempDir(), t.TempDir()
			writeTestFile(t, filepath.Join(project, "app.py"), source+tc.suffix)
			fixture := filepath.Join(project, "input.json")
			writeTestFile(t, fixture, "[[1,2,3],[],[3,2,1]]")
			adapter := &pythonAssessmentAdapter{}
			runtime, err := newAssessmentRuntime(context.Background(), workspace, project, adapter.image(), 60*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			if err := adapter.setup(runtime.tools); err != nil {
				t.Fatal(err)
			}
			target := AssessmentFunction{Path: "app.py", Function: "f", Line: 2}
			candidate, unsupported, err := adapter.translate(context.Background(), runtime, target)
			if err != nil || unsupported != "" {
				t.Fatalf("translate: %v, unsupported: %s", err, unsupported)
			}
			experiment, err := adapter.prepare(target, candidate, fixture)
			if err != nil {
				t.Fatal(err)
			}
			report, err := runtime.compare(context.Background(), AssessmentReport{
				Verdict: VerdictInconclusive, Correctness: "NOT_RUN",
			}, experiment, AssessmentOptions{Repetitions: 3, Timeout: 60 * time.Second})
			if err != nil {
				t.Fatal(err)
			}
			if report.Correctness != tc.correctness {
				t.Fatalf("correctness=%s, want %s; reason=%s", report.Correctness, tc.correctness, report.Reason)
			}
		})
	}
}
