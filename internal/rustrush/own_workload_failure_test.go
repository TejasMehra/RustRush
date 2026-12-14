package rustrush

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOwnWorkloadDockerFailuresAndJSON(t *testing.T) {
	if os.Getenv("RUSTRUSH_TEST_WORKLOAD_CONTAINER") != "1" {
		t.Skip("set RUSTRUSH_TEST_WORKLOAD_CONTAINER=1 to run Docker integration tests")
	}
	root := t.TempDir()
	baseline, candidate := filepath.Join(root, "baseline"), filepath.Join(root, "candidate")
	writeTestFile(t, filepath.Join(baseline, "sub", "marker"), "baseline")
	writeTestFile(t, filepath.Join(candidate, "sub", "marker"), "candidate")
	input := filepath.Join(root, "input.json")
	writeTestFile(t, input, "{\"a\":1,\"b\":2}\n")
	options := OwnWorkloadOptions{
		BaselineLanguage: "go", Baseline: baseline, Candidate: candidate, Input: input,
		BaselineImage: DefaultContainerGoImage, CandidateImage: DefaultContainerGoImage,
		BaselineWorkdir: "sub", CandidateWorkdir: "sub",
		BaselineRun: []string{"/bin/cat"}, CandidateRun: []string{"/bin/cat"},
		InputMode: "stdin", Comparison: "exact", Repetitions: 3, Timeout: 20 * time.Second, AllowExecute: true,
	}
	t.Run("json and file input", func(t *testing.T) {
		settings := options
		settings.InputMode, settings.Comparison = "file", "json"
		settings.BaselineRun = []string{"/bin/cat", "/rr/input/input.json"}
		settings.CandidateRun = []string{"/usr/bin/printf", `{"b":2,"a":1}`}
		report, err := RunOwnWorkload(context.Background(), settings)
		if err != nil || report.Correctness != "PASSED_FOR_CHECKSUM" {
			t.Fatalf("JSON comparison failed: %+v, %v", report, err)
		}
	})
	for _, test := range []struct {
		name        string
		change      func(*OwnWorkloadOptions)
		wantStatus  string
		measurement int
	}{
		{"mismatch", func(o *OwnWorkloadOptions) { o.CandidateRun = []string{"/usr/bin/printf", "different"} }, "correctness_failed", 1},
		{"build failure", func(o *OwnWorkloadOptions) { o.CandidateBuild = []string{"/bin/false"} }, "build_failed", 1},
		{"runtime failure", func(o *OwnWorkloadOptions) { o.CandidateRun = []string{"/bin/false"} }, "failed", 1},
		{"missing executable", func(o *OwnWorkloadOptions) { o.CandidateRun = []string{"/does-not-exist"} }, "failed", 1},
		{"timeout", func(o *OwnWorkloadOptions) {
			o.CandidateRun = []string{"/bin/sleep", "30"}
			o.Timeout = 3 * time.Second
		}, "timed_out", 1},
		{"large stdout", func(o *OwnWorkloadOptions) {
			o.CandidateRun = []string{"/usr/bin/head", "-c", "100000", "/dev/zero"}
		}, "failed", 1},
		{"large stderr", func(o *OwnWorkloadOptions) {
			o.CandidateRun = []string{"/bin/sh", "-c", "/usr/bin/head -c 100000 /dev/zero >&2"}
		}, "failed", 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			settings := options
			test.change(&settings)
			report, err := RunOwnWorkload(context.Background(), settings)
			if err != nil || len(report.Measurements) != 2 || report.Measurements[test.measurement].Status != test.wantStatus {
				t.Fatalf("unexpected failure report: %+v, %v", report, err)
			}
			if report.Verdict != VerdictInconclusive || len(report.Measurements[0].Samples) != 0 || len(report.Measurements[1].Samples) != 0 {
				t.Fatalf("failed gate accepted performance evidence: %+v", report)
			}
		})
	}
}
