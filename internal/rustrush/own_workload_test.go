package rustrush

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOwnWorkloadValidation(t *testing.T) {
	if _, err := RunOwnWorkload(context.Background(), OwnWorkloadOptions{}); err == nil || !strings.Contains(err.Error(), "--allow-execute") {
		t.Fatalf("execution consent was not required: %v", err)
	}
	for _, directory := range []string{"../outside", "/absolute", `..\outside`} {
		if _, err := workloadWorkdir(directory); err == nil {
			t.Errorf("unsafe workdir %q was accepted", directory)
		}
	}
	if dir, err := workloadWorkdir("src/subdir"); err != nil || dir != "/rr/src/src/subdir" {
		t.Fatalf("valid workdir: %q, %v", dir, err)
	}
	for _, command := range [][]string{nil, {""}, {"program", "invalid\x00argument"}} {
		if err := validateWorkloadCommand(command, "run", true); err == nil {
			t.Errorf("invalid command accepted: %q", command)
		}
	}
}

func TestOwnWorkloadDockerIntegration(t *testing.T) {
	if os.Getenv("RUSTRUSH_TEST_WORKLOAD_CONTAINER") != "1" {
		t.Skip("set RUSTRUSH_TEST_WORKLOAD_CONTAINER=1 to run Docker integration tests")
	}
	root := t.TempDir()
	candidate := filepath.Join(root, "rust")
	writeTestFile(t, filepath.Join(candidate, "Cargo.toml"), "[package]\nname = \"m5-test\"\nversion = \"0.1.0\"\nedition = \"2021\"\n")
	writeTestFile(t, filepath.Join(candidate, "src", "main.rs"), `use std::io::{self, Read, Write};
fn main() {
 let mut data = Vec::new();
 io::stdin().read_to_end(&mut data).unwrap();
 io::stdout().write_all(&data).unwrap();
}
`)
	input := filepath.Join(root, "input.json")
	writeTestFile(t, input, "{\"message\":\"same input\"}\n")
	tests := []struct {
		name, file, contents string
		build, run           []string
	}{
		{"go", "go/sub/main.go", `package main
import ("io"; "os")
func main() { _, err := io.Copy(os.Stdout, os.Stdin); if err != nil { panic(err) } }
`, []string{"go", "build", "-o", "/rr/out/baseline", "main.go"}, []string{"/rr/out/baseline"}},
		{"python", "python/main.py", "import sys\nsys.stdout.buffer.write(sys.stdin.buffer.read())\n", nil, []string{"python3", "main.py"}},
		{"nodejs", "nodejs/main.js", "process.stdin.pipe(process.stdout);\n", nil, []string{"node", "main.js"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			baseline := filepath.Join(root, test.name)
			writeTestFile(t, filepath.Join(root, test.file), test.contents)
			options := OwnWorkloadOptions{
				BaselineLanguage: test.name, Baseline: baseline, Candidate: candidate, Input: input,
				BaselineBuild: test.build, BaselineRun: test.run, CandidateWorkdir: "src",
				CandidateBuild: []string{"rustc", "-O", "main.rs", "-o", "/rr/out/candidate"},
				CandidateRun:   []string{"/rr/out/candidate"}, InputMode: "stdin",
				Comparison: "exact", Repetitions: 3, Timeout: 90 * time.Second, AllowExecute: true,
			}
			if test.name != "go" {
				options.Baseline = filepath.Join(root, test.file)
				options.Candidate = filepath.Join(candidate, "src", "main.rs")
				options.CandidateWorkdir = ""
			} else {
				options.BaselineWorkdir = "sub"
				options.CandidateWorkdir = "."
				options.CandidateBuild = []string{"cargo", "build", "--release", "--offline"}
				options.CandidateRun = []string{"/rr/out/release/m5-test"}
			}
			report, err := RunOwnWorkload(context.Background(), options)
			if err != nil {
				t.Fatal(err)
			}
			if test.name == "go" {
				if _, err := os.Stat(filepath.Join(candidate, "Cargo.lock")); !os.IsNotExist(err) {
					t.Fatalf("Cargo modified the original project: %v", err)
				}
			}
			if report.Correctness != "PASSED_FOR_CHECKSUM" || len(report.Measurements) != 2 {
				t.Fatalf("comparison did not pass correctness: %+v", report)
			}
			if report.Environment["container_platform"] == "" || report.Environment["container_baseline_image"] == "" {
				t.Fatalf("missing container metadata: %+v", report.Environment)
			}
			expectedHash := sha256.Sum256([]byte("{\"message\":\"same input\"}\n"))
			if report.Assumptions["input_sha256"] != hex.EncodeToString(expectedHash[:]) ||
				report.Assumptions["probe_0_exit_code"] != "0" || report.Assumptions["probe_1_exit_code"] != "0" {
				t.Fatalf("input hash or correctness probe metadata missing: %+v", report.Assumptions)
			}
			for _, measurement := range report.Measurements {
				if measurement.Status != "measured" || len(measurement.Samples) != 3 {
					t.Fatalf("missing actual samples: %+v", measurement)
				}
			}
			if err := WriteReport(filepath.Join(root, "report-"+test.name), report); err != nil {
				t.Fatal(err)
			}
			loaded, err := ReadReport(filepath.Join(root, "report-"+test.name, "latest.json"))
			if err != nil || loaded.Correctness != report.Correctness {
				t.Fatalf("report roundtrip failed: %+v %v", loaded, err)
			}
		})
	}
}
