package rustrush

import (
	"math"
	"sort"
)

// HTTPMeasurement is one fixed-duration closed-loop trial. Latencies include
// all completed attempts, including failed requests.
type HTTPMeasurement struct {
	Attempts         uint64         `json:"attempts"`
	Successes        uint64         `json:"successes"`
	Failures         uint64         `json:"failures"`
	Timeouts         uint64         `json:"timeouts"`
	Mismatches       uint64         `json:"mismatches"`
	StatusErrors     uint64         `json:"http_status_errors"`
	DurationNS       int64          `json:"duration_ns"`
	LatencyCount     uint64         `json:"latency_count"`
	TotalRPS         float64        `json:"total_rps"`
	SuccessfulRPS    float64        `json:"successful_rps"`
	P50NS            int64          `json:"p50_ns"`
	P95NS            int64          `json:"p95_ns"`
	P99NS            int64          `json:"p99_ns"`
	GeneratorCPU     *float64       `json:"generator_cpu_fraction"`
	GeneratorLimited bool           `json:"generator_saturated"`
	Resources        *HTTPResources `json:"service_resources"`
}

type HTTPTrial struct {
	Baseline  HTTPMeasurement `json:"baseline"`
	Candidate HTTPMeasurement `json:"candidate"`
}

type HTTPConclusion struct {
	Concurrency int         `json:"concurrency"`
	Verdict     string      `json:"verdict"`
	Reason      string      `json:"reason"`
	Trials      []HTTPTrial `json:"trials"`
}

const (
	httpFaster       = "RUST_FASTER"
	httpBaselineWins = "BASELINE_FASTER"
	httpNoChange     = "NO_MEANINGFUL_IMPROVEMENT"
	httpInconclusive = "INCONCLUSIVE"
)

func httpMedian(values []float64) float64 {
	ordered := append([]float64(nil), values...)
	sort.Float64s(ordered)
	middle := len(ordered) / 2
	if len(ordered)%2 == 0 {
		return (ordered[middle-1] + ordered[middle]) / 2
	}
	return ordered[middle]
}

func httpVariable(values []float64) bool {
	var sum float64
	for _, v := range values {
		sum += v
	}
	mean := sum / float64(len(values))
	if mean <= 0 {
		return true
	}
	var variance float64
	for _, v := range values {
		variance += (v - mean) * (v - mean)
	}
	return math.Sqrt(variance/float64(len(values)))/mean > 0.10
}

func validHTTPMeasurement(m HTTPMeasurement) bool {
	if m.DurationNS <= 0 {
		return false
	}
	expectedTotal := float64(m.Attempts) * 1e9 / float64(m.DurationNS)
	expectedSuccess := float64(m.Successes) * 1e9 / float64(m.DurationNS)
	return m.Attempts >= 100 && m.Successes == m.Attempts && m.LatencyCount == m.Attempts && m.Failures == 0 &&
		m.Timeouts == 0 && m.Mismatches == 0 && m.StatusErrors == 0 &&
		m.P50NS > 0 && m.P95NS >= m.P50NS && m.P99NS >= m.P95NS &&
		!math.IsNaN(m.SuccessfulRPS) && !math.IsInf(m.SuccessfulRPS, 0) && m.SuccessfulRPS > 0 &&
		!math.IsNaN(m.TotalRPS) && !math.IsInf(m.TotalRPS, 0) && m.TotalRPS > 0 &&
		math.Abs(m.SuccessfulRPS-expectedSuccess) <= expectedSuccess*1e-6 &&
		math.Abs(m.TotalRPS-expectedTotal) <= expectedTotal*1e-6 &&
		!m.GeneratorLimited
}

// DecideHTTP never declares a winner when correctness, response reliability,
// sample count, variability, or load-generator evidence makes a result unsafe.
func DecideHTTP(concurrency int, trials []HTTPTrial) HTTPConclusion {
	result := HTTPConclusion{Concurrency: concurrency, Verdict: httpInconclusive, Trials: trials}
	if concurrency < 1 || len(trials) < 3 {
		result.Reason = "Not enough paired trials to assess this concurrency level."
		return result
	}
	baseRPS, rustRPS, ratios := make([]float64, 0, len(trials)), make([]float64, 0, len(trials)), make([]float64, 0, len(trials))
	baseP95, rustP95 := make([]float64, 0, len(trials)), make([]float64, 0, len(trials))
	baseP99, rustP99 := make([]float64, 0, len(trials)), make([]float64, 0, len(trials))
	for _, trial := range trials {
		if trial.Baseline.GeneratorCPU == nil || trial.Candidate.GeneratorCPU == nil {
			result.Reason = "Load-generator CPU headroom could not be verified; use a supported cgroup v2 Docker environment and repeat."
			return result
		}
		if math.IsNaN(*trial.Baseline.GeneratorCPU) || math.IsInf(*trial.Baseline.GeneratorCPU, 0) || *trial.Baseline.GeneratorCPU <= 0 ||
			math.IsNaN(*trial.Candidate.GeneratorCPU) || math.IsInf(*trial.Candidate.GeneratorCPU, 0) || *trial.Candidate.GeneratorCPU <= 0 {
			result.Reason = "Load-generator CPU evidence is invalid; no conclusion is available."
			return result
		}
		if trial.Baseline.GeneratorLimited || trial.Candidate.GeneratorLimited || *trial.Baseline.GeneratorCPU >= 0.85 || *trial.Candidate.GeneratorCPU >= 0.85 {
			result.Reason = "The load generator reached its CPU limit. Increase generator_cpus in the HTTP profile and repeat; throughput may reflect the client rather than the service."
			return result
		}
		if trial.Baseline.Failures > 0 || trial.Candidate.Failures > 0 ||
			trial.Baseline.Mismatches > 0 || trial.Candidate.Mismatches > 0 ||
			trial.Baseline.Timeouts > 0 || trial.Candidate.Timeouts > 0 ||
			trial.Baseline.StatusErrors > 0 || trial.Candidate.StatusErrors > 0 {
			result.Reason = "Incorrect responses, HTTP errors or timeouts prevent a reliable conclusion."
			return result
		}
		if trial.Baseline.Attempts < 100 || trial.Candidate.Attempts < 100 {
			result.Reason = "A trial completed fewer than 100 requests; increase the measurement duration."
			return result
		}
		if !validHTTPMeasurement(trial.Baseline) || !validHTTPMeasurement(trial.Candidate) {
			result.Reason = "A trial contains missing or invalid measurement evidence."
			return result
		}
		baseRPS = append(baseRPS, trial.Baseline.SuccessfulRPS)
		rustRPS = append(rustRPS, trial.Candidate.SuccessfulRPS)
		ratios = append(ratios, trial.Candidate.SuccessfulRPS/trial.Baseline.SuccessfulRPS)
		baseP95 = append(baseP95, float64(trial.Baseline.P95NS))
		rustP95 = append(rustP95, float64(trial.Candidate.P95NS))
		baseP99 = append(baseP99, float64(trial.Baseline.P99NS))
		rustP99 = append(rustP99, float64(trial.Candidate.P99NS))
	}
	if httpVariable(baseRPS) || httpVariable(rustRPS) || httpVariable(ratios) {
		result.Reason = "Throughput varied too much across trials. Reduce host contention or increase duration and repeat."
		return result
	}
	ratio := httpMedian(ratios)
	base95, rust95 := httpMedian(baseP95), httpMedian(rustP95)
	base99, rust99 := httpMedian(baseP99), httpMedian(rustP99)
	// Percentiles are histogram upper bounds. Allow for the maximum bucket
	// width before claiming that a 10% latency regression is absent.
	tailLimit := 1.10 / (17.0 / 16.0)
	switch {
	case ratio > 1.05 && rust95 <= base95*tailLimit && rust99 <= base99*tailLimit:
		result.Verdict, result.Reason = httpFaster, "Rust appears faster for this HTTP workload without a material tail-latency regression."
	case ratio < 0.95 && base95 <= rust95*tailLimit && base99 <= rust99*tailLimit:
		result.Verdict, result.Reason = httpBaselineWins, "The baseline appears faster for this HTTP workload without a material tail-latency regression."
	case ratio >= 0.95 && ratio <= 1.05 && rust95 <= base95*tailLimit && rust99 <= base99*tailLimit:
		result.Verdict, result.Reason = httpNoChange, "No meaningful throughput improvement was demonstrated."
	case ratio > 1.05:
		result.Reason = "Rust throughput was higher, but tail-latency evidence does not rule out a material regression; repeat with representative traffic."
	case ratio < 0.95:
		result.Reason = "Baseline throughput was higher, but tail-latency evidence does not rule out a material regression; repeat with representative traffic."
	default:
		result.Reason = "Throughput and tail-latency evidence conflict; no winner can be selected."
	}
	return result
}
