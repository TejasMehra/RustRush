package rustrush

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAssessmentTextFixtureBounds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "input.json")
	for _, tc := range []struct {
		fixture, want string
	}{
		{`[]`, "between one and ten"},
		{`["ok",null]`, "all be strings"},
		{`"\ud800"`, "paired Unicode"},
		{`"ok" true`, "one JSON value"},
		{`["` + strings.Repeat("x", 2049) + `"]`, "2048"},
	} {
		writeTestFile(t, path, tc.fixture)
		if _, err := assessmentTextInput(path, nil); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("fixture %q: expected %q, got %v", tc.fixture[:min(40, len(tc.fixture))], tc.want, err)
		}
	}
	writeTestFile(t, path, `["  café\u00a0","雪\u200b"]`)
	input, err := assessmentTextInput(path, nil)
	if err != nil || input.representatives != 2 || input.cases != 6 || !input.varied {
		t.Fatalf("valid text fixture rejected: %+v, %v", input, err)
	}
}

func TestAssessmentPythonTextDocker(t *testing.T) {
	if os.Getenv("RUSTRUSH_ASSESS_DOCKER_TESTS") != "1" {
		t.Skip("set RUSTRUSH_ASSESS_DOCKER_TESTS=1 to run real Docker assessment tests")
	}
	for _, tc := range []struct {
		name, expression string
		cases            int
	}{
		{"strip", "text.strip()", 6},
		{"left", "text.lstrip()", 6},
		{"right", "text.rstrip()", 6},
		{"custom Unicode", `text.strip("é雪")`, 7},
		{"empty character set", `text.strip("")`, 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project := t.TempDir()
			writeTestFile(t, filepath.Join(project, "app.py"), "def normalize(text):\n    return "+tc.expression+"\n")
			writeTestFile(t, filepath.Join(project, "workload.py"), "from app import normalize\nfor _ in range(1000):\n    normalize('  café  ')\n")
			writeTestFile(t, filepath.Join(project, "input.json"), `[" \u00a0café\u3000 ","é雪text雪é"]`)
			report, err := RunAssessment(context.Background(), AssessmentOptions{
				Project: project, Workload: "workload.py", Input: "input.json", Target: "app.py:normalize",
				AllowExecute: true, Timeout: 120 * time.Second, Repetitions: 3,
			})
			if err != nil || report.Correctness != "PASSED" || report.Cases != tc.cases ||
				report.RepresentativeCases != 2 || report.GenerationMethod != "deterministic" || len(report.Measurements) != 2 {
				t.Fatalf("text assessment failed: %v, %+v", err, report)
			}
		})
	}
	t.Run("incorrect candidate", func(t *testing.T) {
		project, temporary := t.TempDir(), t.TempDir()
		writeTestFile(t, filepath.Join(project, "app.py"), "def normalize(text):\n    return text.strip()\n")
		fixture := filepath.Join(project, "input.json")
		writeTestFile(t, fixture, `[" a "," b "]`)
		runtime, err := newAssessmentRuntime(context.Background(), temporary, project, "python:3", 120*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		adapter := &pythonAssessmentAdapter{}
		if err := adapter.setup(runtime.tools); err != nil {
			t.Fatal(err)
		}
		target := AssessmentFunction{Path: "app.py", Function: "normalize", Line: 1}
		source, reason, err := adapter.translate(context.Background(), runtime, target)
		if err != nil || reason != "" {
			t.Fatalf("translate: %q, %v", reason, err)
		}
		incorrect := strings.Replace(source, ".trim_matches(", ".trim_start_matches(", 1)
		if incorrect == source {
			t.Fatal("candidate mutation was not applied")
		}
		experiment, err := adapter.prepare(target, incorrect, fixture)
		if err != nil {
			t.Fatal(err)
		}
		report, err := runtime.compare(context.Background(), AssessmentReport{Verdict: VerdictInconclusive}, experiment, AssessmentOptions{Repetitions: 3, Timeout: 120 * time.Second})
		if err != nil || report.Correctness != "FAILED" || report.Verdict != VerdictInconclusive {
			t.Fatalf("incorrect text candidate passed: %v, %+v", err, report)
		}
	})
}
