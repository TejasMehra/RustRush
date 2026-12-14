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
			var cpu, cpuTime, memory, peak, throttle []float64
			var generator []float64
			partial := false
			for _, trial := range result.Trials {
				m := trial.Baseline
				if side == 1 {
					m = trial.Candidate
				}
				if m.GeneratorCPU != nil {
					generator = append(generator, *m.GeneratorCPU*100)
				}
				if m.Resources == nil {
					partial = true
					continue
				}
				r := m.Resources
				if r.Status != "available" {
					partial = true
				}
				if r.AverageCPUPercent != nil && r.CPUTimeNS != nil {
					cpu = append(cpu, *r.AverageCPUPercent)
					cpuTime = append(cpuTime, float64(*r.CPUTimeNS))
				}
				if r.MemoryBytes != nil && r.SampledPeakBytes != nil {
					memory = append(memory, float64(*r.MemoryBytes))
					peak = append(peak, float64(*r.SampledPeakBytes))
				}
				if r.ThrottledNS != nil {
					throttle = append(throttle, float64(*r.ThrottledNS))
				}
			}
			if len(generator) > 0 {
				fmt.Fprintf(w, "    Generator CPU: %.1f%% of its allocation (%d/%d trials).\n", httpMedian(generator), len(generator), len(result.Trials))
			} else {
				fmt.Fprintln(w, "    Generator CPU: unavailable; no verdict can be established.")
			}
			if len(cpu) == 0 && len(memory) == 0 {
				fmt.Fprintf(w, "    Service resources: unavailable (Docker sampling unsupported or insufficient samples).\n")
			} else {
				fmt.Fprintf(w, "    Service resources (Docker samples within measured window):")
				if len(cpu) > 0 {
					fmt.Fprintf(w, " CPU %.1f%% of one core, %.1f ms per sampled interval (%d/%d trials);", httpMedian(cpu), httpMedian(cpuTime)/1e6, len(cpu), len(result.Trials))
				} else {
					fmt.Fprint(w, " CPU unavailable;")
				}
				if len(memory) > 0 {
					fmt.Fprintf(w, " median memory %.1f MiB, median sampled peak %.1f MiB (%d/%d trials);", httpMedian(memory)/(1<<20), httpMedian(peak)/(1<<20), len(memory), len(result.Trials))
				} else {
					fmt.Fprint(w, " memory unavailable;")
				}
				if len(throttle) > 0 {
					fmt.Fprintf(w, " throttled %.1f ms per sampled interval (%d/%d trials)", httpMedian(throttle)/1e6, len(throttle), len(result.Trials))
				} else {
					fmt.Fprint(w, " throttling unavailable")
				}
				if partial {
					fmt.Fprint(w, "; partial resource evidence")
				}
				fmt.Fprintln(w)
			}
		}
		var baselineCPU, candidateCPU, baselineMemory, candidateMemory []float64
		for _, trial := range result.Trials {
			b, c := trial.Baseline.Resources, trial.Candidate.Resources
			if b == nil || c == nil || b.Status != "available" || c.Status != "available" ||
				b.AverageCPUPercent == nil || c.AverageCPUPercent == nil || b.SampledPeakBytes == nil || c.SampledPeakBytes == nil {
				continue
			}
			baselineCPU, candidateCPU = append(baselineCPU, *b.AverageCPUPercent), append(candidateCPU, *c.AverageCPUPercent)
			baselineMemory, candidateMemory = append(baselineMemory, float64(*b.SampledPeakBytes)), append(candidateMemory, float64(*c.SampledPeakBytes))
		}
		if report.Correctness == "PASSED_FOR_REQUEST" && len(baselineCPU) == len(result.Trials) && len(baselineCPU) > 0 {
			direction := func(baseline, candidate float64) string {
				switch {
				case candidate < baseline:
					return "lower"
				case candidate > baseline:
					return "higher"
				default:
					return "the same"
				}
			}
			fmt.Fprintf(w, "  Observed Rust service CPU utilization is %s and sampled peak memory is %s (not a verdict; CPU is not per request).\n",
				direction(httpMedian(baselineCPU), httpMedian(candidateCPU)), direction(httpMedian(baselineMemory), httpMedian(candidateMemory)))
		}
		var ratios, base95, candidate95, base99, candidate99 []float64
		for _, trial := range result.Trials {
			if report.Correctness == "PASSED_FOR_REQUEST" &&
				trial.Baseline.Failures == 0 && trial.Candidate.Failures == 0 &&
				trial.Baseline.SuccessfulRPS > 0 && trial.Candidate.SuccessfulRPS > 0 {
				ratios = append(ratios, trial.Candidate.SuccessfulRPS/trial.Baseline.SuccessfulRPS)
				if trial.Baseline.P95NS > 0 && trial.Baseline.P99NS > 0 && trial.Candidate.P95NS > 0 && trial.Candidate.P99NS > 0 {
					base95, candidate95 = append(base95, float64(trial.Baseline.P95NS)), append(candidate95, float64(trial.Candidate.P95NS))
					base99, candidate99 = append(base99, float64(trial.Baseline.P99NS)), append(candidate99, float64(trial.Candidate.P99NS))
				}
			}
		}
		if len(ratios) > 0 {
			fmt.Fprintf(w, "  Observed median paired throughput change (not a verdict): %+.1f%%\n", (httpMedian(ratios)-1)*100)
		}
		if len(base95) > 0 {
			b95, c95, b99, c99 := httpMedian(base95), httpMedian(candidate95), httpMedian(base99), httpMedian(candidate99)
			switch {
			case c95 > b95*1.10*(17.0/16.0) || c99 > b99*1.10*(17.0/16.0):
				fmt.Fprintln(w, "  Observed Rust tail latency is higher; consider application latency requirements.")
			case c95*(17.0/16.0) < b95*0.90 && c99*(17.0/16.0) < b99*0.90:
				fmt.Fprintln(w, "  Observed Rust p95 and p99 latency are lower.")
			default:
				fmt.Fprintln(w, "  Tail-latency direction is not clear at this histogram precision.")
			}
		}
	}
	fmt.Fprintln(w, "\nService CPU per request is unavailable; sampled memory peaks may miss spikes. This endpoint is not a production-backend forecast.")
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
