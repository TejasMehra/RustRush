package rustrush

import (
	"bytes"
	"encoding/json"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestHTTPReportIsDistinctAndOwnerOnly(t *testing.T) {
	report := HTTPReport{
		SchemaVersion: "http-1.0", GeneratedAt: time.Now().UTC(),
		Baseline: "Go baseline", Candidate: "Rust candidate", Correctness: "FAILED",
		Method: "POST", Comparison: "json",
	}

	jsonPath, markdownPath, err := WriteHTTPReport(t.TempDir(), report)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatal(err)
	}
	var decoded HTTPReport
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.SchemaVersion != report.SchemaVersion || decoded.Correctness != "FAILED" {
		t.Fatalf("unexpected report: %+v", decoded)
	}
	if _, err := ReadReport(jsonPath); err == nil || !strings.Contains(err.Error(), "HTTP reports cannot") {
		t.Fatalf("HTTP report must not be accepted as a process benchmark: %v", err)
	}
	unsupported := strings.Replace(string(data), `"http-1.0"`, `"http-2.0"`, 1)
	if err := os.WriteFile(jsonPath, []byte(unsupported), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadReport(jsonPath); err == nil || !strings.Contains(err.Error(), "unsupported HTTP report schema") {
		t.Fatalf("unsupported HTTP schema must fail clearly: %v", err)
	}
	markdown, err := os.ReadFile(markdownPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(markdown), "FAILED") || !strings.Contains(string(markdown), "unavailable") {
		t.Fatalf("missing correctness or resource warning: %s", markdown)
	}
	if info, err := os.Stat(jsonPath); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0) {
		t.Fatalf("report must be private: %v %v", info, err)
	}
}

func TestHTTPReportDoesNotInventMissingTrialMeasurements(t *testing.T) {
	report := HTTPReport{Baseline: "Go baseline", Candidate: "Rust candidate", Correctness: "NOT_RUN",
		Results: []HTTPConclusion{{Concurrency: 1, Verdict: httpInconclusive, Trials: []HTTPTrial{
			{Baseline: HTTPMeasurement{Attempts: 100, Successes: 100, DurationNS: 1e9, TotalRPS: 100, SuccessfulRPS: 100}},
		}}}}
	var output bytes.Buffer
	if err := PrintHTTPResult(&output, report); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(output.String(), "Rust candidate: no measured requests") ||
		strings.Contains(output.String(), "throughput change") {
		t.Fatalf("misleading incomplete result: %s", output.String())
	}
}

func TestHTTPReportExplainsObservedTailLatency(t *testing.T) {
	baseline := HTTPMeasurement{Attempts: 100, Successes: 100, DurationNS: 1e9, TotalRPS: 100, SuccessfulRPS: 100, P50NS: 500, P95NS: 1000, P99NS: 2000}
	cpu := 0.5
	baseline.GeneratorCPU = &cpu
	candidate := baseline
	candidate.P95NS, candidate.P99NS = 1400, 2800
	report := HTTPReport{Baseline: "Go", Candidate: "Rust", Correctness: "PASSED_FOR_REQUEST",
		Results: []HTTPConclusion{{Concurrency: 1, Verdict: httpInconclusive, Trials: []HTTPTrial{{Baseline: baseline, Candidate: candidate}, {Baseline: baseline, Candidate: candidate}, {Baseline: baseline, Candidate: candidate}}}}}
	var output bytes.Buffer
	if err := PrintHTTPResult(&output, report); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(output.String(), "tail latency is higher") || !strings.Contains(output.String(), "INCONCLUSIVE") {
		t.Fatalf("missing cautious tail-latency interpretation: %s", output.String())
	}
	if strings.Count(output.String(), "Generator CPU:") != 2 {
		t.Fatalf("generator CPU should be summarized once per service: %s", output.String())
	}
}

func TestHTTPReportComparesOnlyCompleteResources(t *testing.T) {
	baselineCPU, candidateCPU := 50.0, 25.0
	baselineMemory, candidateMemory := uint64(100), uint64(200)
	baseline := HTTPMeasurement{Attempts: 100, DurationNS: 1e9, Resources: &HTTPResources{
		Status: "available", AverageCPUPercent: &baselineCPU, SampledPeakBytes: &baselineMemory,
	}}
	candidate := HTTPMeasurement{Attempts: 100, DurationNS: 1e9, Resources: &HTTPResources{
		Status: "available", AverageCPUPercent: &candidateCPU, SampledPeakBytes: &candidateMemory,
	}}
	report := HTTPReport{Correctness: "PASSED_FOR_REQUEST", Results: []HTTPConclusion{{Trials: []HTTPTrial{{Baseline: baseline, Candidate: candidate}}}}}
	var output bytes.Buffer
	if err := PrintHTTPResult(&output, report); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "CPU utilization is lower and sampled peak memory is higher") {
		t.Fatalf("missing observed resource comparison: %s", output.String())
	}
	candidate.Resources.Status = "partial"
	output.Reset()
	if err := PrintHTTPResult(&output, report); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output.String(), "Observed Rust service CPU") {
		t.Fatalf("partial resources must not support a comparison: %s", output.String())
	}
	candidate.Resources.Status = "available"
	report.Correctness = "FAILED"
	output.Reset()
	if err := PrintHTTPResult(&output, report); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output.String(), "Observed Rust service CPU") {
		t.Fatalf("failed correctness must not support a comparison: %s", output.String())
	}
}
