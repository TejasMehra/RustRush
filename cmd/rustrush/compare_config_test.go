package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TejasMehra/RustRush/internal/rustrush"
)

func TestCompareConfigRejectsInvalidBeforeDocker(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "profile.json")
	if err := os.WriteFile(path, []byte(`{"version":99}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root)
	if err := compareWorkload([]string{"--config", path, "--allow-execute"}); err == nil || !strings.Contains(err.Error(), "unsupported config version") {
		t.Fatalf("invalid config did not fail before Docker: %v", err)
	}
	if err := compareWorkload([]string{"--config", path, "--baseline-language", "go", "--allow-execute"}); err == nil || !strings.Contains(err.Error(), "cannot be combined") {
		t.Fatalf("ambiguous flags accepted: %v", err)
	}
}

func TestCompareConfigDockerIntegration(t *testing.T) {
	if os.Getenv("RUSTRUSH_TEST_WORKLOAD_CONTAINER") != "1" {
		t.Skip("set RUSTRUSH_TEST_WORKLOAD_CONTAINER=1 to run Docker integration tests")
	}
	root, err := filepath.Abs(filepath.Join("..", "..", "examples", "backend-workloads"))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		language, baseline string
		build, run         []string
	}{
		{"go", filepath.Join(root, "go"), []string{"go", "build", "-o", "/rr/out/baseline", "."}, []string{"/rr/out/baseline", "--input", "/rr/input/input.json", "--iterations", "2"}},
		{"python", filepath.Join(root, "baseline.py"), nil, []string{"python3", "baseline.py", "--input", "/rr/input/input.json", "--iterations", "2"}},
		{"nodejs", filepath.Join(root, "baseline.js"), nil, []string{"node", "baseline.js", "--input", "/rr/input/input.json", "--iterations", "2"}},
	}
	for _, test := range tests {
		t.Run(test.language, func(t *testing.T) {
			dir := t.TempDir()
			baseline := map[string]any{"path": test.baseline, "run": test.run}
			if test.build != nil {
				baseline["build"] = test.build
			}
			config := map[string]any{
				"version": 1, "baseline_language": test.language, "baseline": baseline,
				"candidate": map[string]any{
					"path":  filepath.Join(root, "candidate.rs"),
					"build": []string{"rustc", "--edition=2021", "-C", "opt-level=3", "candidate.rs", "-o", "/rr/out/candidate"},
					"run":   []string{"/rr/out/candidate", "--input", "/rr/input/input.json", "--iterations", "2"},
				},
				"input": filepath.Join(root, "cpu-records.json"), "input_mode": "file",
				"repetitions": 3, "timeout": "90s", "output": "default-output",
			}
			data, err := json.Marshal(config)
			if err != nil {
				t.Fatal(err)
			}
			configPath := filepath.Join(dir, "profile.json")
			if err := os.WriteFile(configPath, data, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := compareWorkload([]string{"--config", configPath}); err == nil || !strings.Contains(err.Error(), "--allow-execute") {
				t.Fatalf("profile bypassed execution consent: %v", err)
			}
			out := filepath.Join(dir, "override")
			if err := compareWorkload([]string{"--config", configPath, "--out", out, "--allow-execute"}); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"latest.json", "latest.md", "latest.svg"} {
				info, err := os.Stat(filepath.Join(out, name))
				if err != nil || info.Size() == 0 {
					t.Fatalf("report %s missing or empty: %v", name, err)
				}
			}
			report, err := rustrush.ReadReport(filepath.Join(out, "latest.json"))
			if err != nil {
				t.Fatal(err)
			}
			if report.Correctness != "PASSED_FOR_CHECKSUM" || report.Assumptions["profile_version"] != "1" ||
				report.Assumptions["baseline_path"] != test.baseline || report.Assumptions["input_path"] != filepath.Join(root, "cpu-records.json") ||
				report.Assumptions["report_output_path"] != out || report.Assumptions["requested_repetitions"] != "3" {
				t.Fatalf("incorrect report metadata: %+v", report.Assumptions)
			}
			if len(report.Measurements) != 2 || len(report.Measurements[0].Samples) != 3 || len(report.Measurements[1].Samples) != 3 {
				t.Fatalf("missing samples: %+v", report.Measurements)
			}
			if test.language == "python" {
				baseline["run"] = []string{"python3", "-c", "print('different')"}
				mismatched, err := json.Marshal(config)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(configPath, mismatched, 0o600); err != nil {
					t.Fatal(err)
				}
				failOut := filepath.Join(dir, "mismatch")
				if err := compareWorkload([]string{"--config", configPath, "--out", failOut, "--allow-execute"}); err == nil {
					t.Fatal("mismatched outputs accepted")
				}
				failed, err := rustrush.ReadReport(filepath.Join(failOut, "latest.json"))
				if err != nil {
					t.Fatal(err)
				}
				if failed.Verdict != rustrush.VerdictInconclusive || failed.Correctness == "PASSED_FOR_CHECKSUM" ||
					len(failed.Measurements[0].Samples) != 0 || len(failed.Measurements[1].Samples) != 0 {
					t.Fatalf("failed correctness gate accepted measurements: %+v", failed)
				}
			}
		})
	}
}
