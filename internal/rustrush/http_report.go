package rustrush

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// HTTPReport is deliberately distinct from the process benchmark report
// schema. Request paths, bodies and header names and values are not stored.
type HTTPReport struct {
	SchemaVersion string             `json:"schema_version"`
	GeneratedAt   time.Time          `json:"generated_at"`
	Baseline      string             `json:"baseline"`
	Candidate     string             `json:"candidate"`
	Correctness   string             `json:"correctness"`
	Method        string             `json:"method"`
	Comparison    string             `json:"comparison"`
	Settings      HTTPReportSettings `json:"settings"`
	Environment   map[string]string  `json:"environment"`
	Limits        map[string]string  `json:"limits"`
	Methodology   []string           `json:"methodology"`
	Results       []HTTPConclusion   `json:"results"`
	Limitations   []string           `json:"limitations"`
	CPUUsage      *float64           `json:"service_cpu_usage"`
	PeakMemory    *uint64            `json:"service_peak_memory_bytes"`
}

type HTTPReportSettings struct {
	Warmup          string `json:"warmup"`
	Duration        string `json:"duration"`
	Repetitions     int    `json:"repetitions"`
	StartupTimeout  string `json:"startup_timeout"`
	RequestTimeout  string `json:"request_timeout"`
	ExpectedStatus  int    `json:"expected_status"`
	RequiredHeaders int    `json:"required_header_count"`
	BodyPresent     bool   `json:"request_body_present"`
}

func renderHTTPResult(w io.Writer, report HTTPReport) error {
	var out bytes.Buffer
	destination := w
	w = &out
	fmt.Fprintf(w, "HTTP correctness: %s\n", report.Correctness)
	if len(report.Results) == 0 {
		fmt.Fprintln(w, "No performance conclusion is available.")
	}
	for _, result := range report.Results {
		fmt.Fprintf(w, "\nConcurrency %d: %s\n%s\n", result.Concurrency, result.Verdict, result.Reason)
		if len(result.Trials) == 0 {
			continue
		}
		for side, label := range []string{report.Baseline, report.Candidate} {
			rps, totalRPS, p50, p95, p99 := make([]float64, 0, len(result.Trials)), make([]float64, 0, len(result.Trials)), make([]float64, 0, len(result.Trials)), make([]float64, 0, len(result.Trials)), make([]float64, 0, len(result.Trials))
			var attempts, failures, timeouts, mismatches uint64
			for _, trial := range result.Trials {
				m := trial.Baseline
				if side == 1 {
					m = trial.Candidate
				}
				if m.Attempts == 0 || m.DurationNS <= 0 {
					continue
				}
				rps, totalRPS, p50, p95, p99 = append(rps, m.SuccessfulRPS), append(totalRPS, m.TotalRPS), append(p50, float64(m.P50NS)), append(p95, float64(m.P95NS)), append(p99, float64(m.P99NS))
				attempts, failures, timeouts, mismatches = attempts+m.Attempts, failures+m.Failures, timeouts+m.Timeouts, mismatches+m.Mismatches
			}
			if attempts == 0 {
				fmt.Fprintf(w, "  %s: no measured requests\n", label)
				continue
			}
			errorRate, timeoutRate := float64(failures)*100/float64(attempts), float64(timeouts)*100/float64(attempts)
			fmt.Fprintf(w, "  %s: %.1f successful / %.1f total req/s; p50/p95/p99 %.2f/%.2f/%.2f ms; errors %.2f%%, timeouts %.2f%%, %d mismatches (%d attempts)\n",
				label, httpMedian(rps), httpMedian(totalRPS), httpMedian(p50)/1e6, httpMedian(p95)/1e6, httpMedian(p99)/1e6, errorRate, timeoutRate, mismatches, attempts)
		}
		var ratios []float64
		for _, trial := range result.Trials {
			if report.Correctness == "PASSED_FOR_REQUEST" &&
				trial.Baseline.Failures == 0 && trial.Candidate.Failures == 0 &&
				trial.Baseline.SuccessfulRPS > 0 && trial.Candidate.SuccessfulRPS > 0 {
				ratios = append(ratios, trial.Candidate.SuccessfulRPS/trial.Baseline.SuccessfulRPS)
			}
		}
		if len(ratios) > 0 {
			fmt.Fprintf(w, "  Observed median paired throughput change (not a verdict): %+.1f%%\n", (httpMedian(ratios)-1)*100)
		}
	}
	fmt.Fprintln(w, "\nService CPU and peak memory: unavailable. This synthetic or configured endpoint is not a production-backend forecast.")
	fmt.Fprintln(w, "Next: validate representative requests and benchmark your actual service before considering a rewrite.")
	_, err := io.Copy(destination, &out)
	return err
}

// WriteHTTPReport creates unique, owner-only reports instead of overwriting
// unrelated files in a developer's chosen output directory.
func WriteHTTPReport(directory string, report HTTPReport) (string, string, error) {
	directory, err := ValidateProfileOutput(directory)
	if err != nil {
		return "", "", err
	}
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return "", "", fmt.Errorf("create HTTP report directory: %w", err)
	}
	name, err := newContainerName()
	if err != nil {
		return "", "", err
	}
	base := filepath.Join(directory, "http-"+name)
	jsonPath, markdownPath := base+".json", base+".md"
	write := func(name string, render func(io.Writer) error) error {
		file, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		writeErr := render(file)
		closeErr := file.Close()
		if writeErr != nil {
			return writeErr
		}
		return closeErr
	}
	if err := write(jsonPath, func(w io.Writer) error { return WriteJSON(w, report) }); err != nil {
		return "", "", fmt.Errorf("write HTTP JSON report: %w", err)
	}
	if err := write(markdownPath, func(w io.Writer) error {
		if _, err := fmt.Fprintln(w, "# RustRush HTTP benchmark"); err != nil {
			return err
		}
		if err := renderHTTPResult(w, report); err != nil {
			return err
		}
		for _, line := range report.Limitations {
			if _, err := fmt.Fprintf(w, "\n- %s\n", line); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return jsonPath, "", fmt.Errorf("write HTTP Markdown report: %w", err)
	}
	return jsonPath, markdownPath, nil
}

func PrintHTTPResult(w io.Writer, report HTTPReport) error {
	return renderHTTPResult(w, report)
}
