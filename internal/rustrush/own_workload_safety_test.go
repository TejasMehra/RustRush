package rustrush

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestOwnWorkloadReadOnlyAndCleanup(t *testing.T) {
	if os.Getenv("RUSTRUSH_TEST_WORKLOAD_CONTAINER") != "1" {
		t.Skip("set RUSTRUSH_TEST_WORKLOAD_CONTAINER=1 to run Docker integration tests")
	}
	root := t.TempDir()
	temp := filepath.Join(root, "private-temp")
	if err := os.Mkdir(temp, 0o700); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		t.Setenv("TMP", temp)
		t.Setenv("TEMP", temp)
	} else {
		t.Setenv("TMPDIR", temp)
	}
	baseline, candidate := filepath.Join(root, "baseline"), filepath.Join(root, "candidate")
	writeTestFile(t, filepath.Join(baseline, "marker"), "original")
	writeTestFile(t, filepath.Join(candidate, "marker"), "candidate")
	input := filepath.Join(root, "input.json")
	writeTestFile(t, input, "{}")
	options := OwnWorkloadOptions{
		BaselineLanguage: "go", Baseline: baseline, Candidate: candidate, Input: input,
		BaselineImage: DefaultContainerGoImage, CandidateImage: DefaultContainerGoImage,
		BaselineRun:  []string{"/bin/sh", "-c", "echo changed > /rr/src/marker"},
		CandidateRun: []string{"/bin/cat"}, InputMode: "stdin", Comparison: "exact",
		Repetitions: 3, Timeout: 20 * time.Second, AllowExecute: true,
	}
	report, err := RunOwnWorkload(context.Background(), options)
	if err != nil || len(report.Measurements) != 2 || report.Measurements[0].Status != "failed" {
		t.Fatalf("read-only source write did not fail: %+v, %v", report, err)
	}
	data, err := os.ReadFile(filepath.Join(baseline, "marker"))
	if err != nil || string(data) != "original" {
		t.Fatalf("source changed: %q, %v", data, err)
	}
	entries, err := os.ReadDir(temp)
	if err != nil || len(entries) != 0 {
		t.Fatalf("private artifacts not removed: %v, %v", entries, err)
	}
}
