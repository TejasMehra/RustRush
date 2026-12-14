package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TejasMehra/RustRush/internal/rustrush"
)

func TestHTTPDockerIntegration(t *testing.T) {
	if os.Getenv("RUSTRUSH_HTTP_DOCKER_TESTS") != "1" {
		t.Skip("set RUSTRUSH_HTTP_DOCKER_TESTS=1 to run real Docker HTTP integration")
	}
	root, err := filepath.Abs(filepath.Join("..", "..", "examples", "http-services"))
	if err != nil {
		t.Fatal(err)
	}
	for _, language := range []string{"go", "python", "node"} {
		t.Run(language, func(t *testing.T) {
			profile, err := rustrush.LoadHTTPProfile(filepath.Join(root, language+".json"))
			if err != nil {
				t.Fatal(err)
			}
			profile.Warmup, profile.Duration = 500*time.Millisecond, 3*time.Second
			profile.Concurrency, profile.Output = []int{1, 8, 32}, t.TempDir()
			profile.GeneratorCPUs = "2"
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
			defer cancel()
			report, err := rustrush.RunHTTPComparison(ctx, profile, true)
			if err != nil {
				t.Fatal(err)
			}
			if report.Correctness != "PASSED_FOR_REQUEST" || len(report.Results) != 3 {
				t.Fatalf("unexpected correctness/results: %+v", report)
			}
			for _, level := range report.Results {
				if len(level.Trials) != 3 {
					t.Fatalf("incomplete trials: %+v", level)
				}
				for _, trial := range level.Trials {
					for _, measurement := range []rustrush.HTTPMeasurement{trial.Baseline, trial.Candidate} {
						if measurement.Attempts == 0 || measurement.Successes != measurement.Attempts ||
							measurement.Failures != 0 || measurement.Timeouts != 0 || measurement.Mismatches != 0 {
							t.Fatalf("incorrect HTTP evidence: %+v", measurement)
						}
						if measurement.Resources == nil {
							t.Fatal("resource availability must be recorded")
						}
					}
				}
			}
			jsonPath, markdownPath, err := rustrush.WriteHTTPReport(profile.Output, report)
			if err != nil {
				t.Fatal(err)
			}
			for _, filename := range []string{jsonPath, markdownPath} {
				if _, err := os.Stat(filename); err != nil {
					t.Fatal(err)
				}
			}
			var summary bytes.Buffer
			if err := rustrush.PrintHTTPResult(&summary, report); err != nil {
				t.Fatal(err)
			}
			t.Logf("Real Docker HTTP result:\n%s", summary.String())
		})
	}
	t.Run("mismatched-rust-response", func(t *testing.T) {
		profile, err := rustrush.LoadHTTPProfile(filepath.Join(root, "go.json"))
		if err != nil {
			t.Fatal(err)
		}
		source, err := os.ReadFile(filepath.Join(root, "rust", "main.rs"))
		if err != nil {
			t.Fatal(err)
		}
		changed := strings.ReplaceAll(string(source), `\"count\"`, `\"incorrect\"`)
		if changed == string(source) {
			t.Fatal("could not construct mismatched test service")
		}
		candidate := t.TempDir()
		if err := os.WriteFile(filepath.Join(candidate, "main.rs"), []byte(changed), 0o600); err != nil {
			t.Fatal(err)
		}
		profile.Candidate.Path, profile.Output = candidate, t.TempDir()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		report, err := rustrush.RunHTTPComparison(ctx, profile, true)
		if err == nil || report.Correctness != "FAILED" || len(report.Results) != 0 {
			t.Fatalf("mismatch must stop before trials: correctness=%s results=%+v error=%v", report.Correctness, report.Results, err)
		}
		if _, _, err := rustrush.WriteHTTPReport(profile.Output, report); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("cli-default-discovery", func(t *testing.T) {
		data, err := os.ReadFile(filepath.Join(root, "go.json"))
		if err != nil {
			t.Fatal(err)
		}
		var config map[string]any
		if err := json.Unmarshal(data, &config); err != nil {
			t.Fatal(err)
		}
		config["baseline"].(map[string]any)["path"] = filepath.Join(root, "go")
		config["candidate"].(map[string]any)["path"] = filepath.Join(root, "rust")
		config["request"].(map[string]any)["body_file"] = filepath.Join(root, "fixtures", "valid.json")
		config["warmup"], config["duration"], config["concurrency"] = "100ms", "1s", []int{1}
		dir := t.TempDir()
		config["output"] = filepath.Join(dir, "reports")
		data, err = json.Marshal(config)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, rustrush.HTTPConfigFilename), data, 0o600); err != nil {
			t.Fatal(err)
		}
		old, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chdir(dir); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.Chdir(old); err != nil {
				t.Error(err)
			}
		})
		if err := httpCommand([]string{"compare", "--allow-execute"}); err != nil {
			t.Fatal(err)
		}
		reports, err := os.ReadDir(filepath.Join(dir, "reports"))
		if err != nil || len(reports) != 2 {
			t.Fatalf("expected JSON and Markdown reports, got %d: %v", len(reports), err)
		}
	})
}
