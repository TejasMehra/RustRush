package rustrush

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPythonIndexAssessmentRealDocker(t *testing.T) {
	if os.Getenv("RUSTRUSH_ASSESS_DOCKER_TESTS") != "1" {
		t.Skip("set RUSTRUSH_ASSESS_DOCKER_TESTS=1 to run real Docker assessment tests")
	}
	for _, test := range []struct {
		name, prefix, body, fixture, correctness string
		inconclusive                             bool
	}{
		{
			"guarded negative index", "",
			"    index = 0\n    if len(values) > 0:\n        index = values[-1]\n    return index\n",
			"[1,2,3]", "PASSED", false,
		},
		{
			"trivial representative input", "",
			"    result = 0\n    if len(values) > 0:\n        result = values[-1]\n    return result\n",
			"[1]", "PASSED", true,
		},
		{
			"out of range", "",
			"    return values[0]\n",
			"[1,2,3]", "INCOMPLETE", true,
		},
		{
			"shadowed builtin", "len = lambda values: 1\n",
			"    return len(values)\n",
			"[1,2,3]", "INCOMPLETE", true,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			project := t.TempDir()
			writeTestFile(t, filepath.Join(project, "app.py"), test.prefix+"def f(values: list[int]) -> int:\n"+test.body)
			writeTestFile(t, filepath.Join(project, "workload.py"), "from app import f\nfor _ in range(5000):\n    f([1, 2, 3])\n")
			writeTestFile(t, filepath.Join(project, "input.json"), test.fixture)
			report, err := RunAssessment(context.Background(), AssessmentOptions{
				Project: project, Workload: "workload.py", Input: "input.json", Target: "app.py:f",
				AllowExecute: true, Timeout: 120 * time.Second, Repetitions: 3,
			})
			if err != nil {
				t.Fatal(err)
			}
			if report.Correctness != test.correctness || test.inconclusive && report.Verdict != VerdictInconclusive {
				t.Fatalf("unexpected assessment: %+v", report)
			}
		})
	}
}
