package rustrush

import "testing"

func TestDecideHTTP(t *testing.T) {
	measurement := func(rps float64) HTTPMeasurement {
		cpu := 0.5
		return HTTPMeasurement{Attempts: uint64(rps), Successes: uint64(rps), LatencyCount: uint64(rps), DurationNS: 1e9, TotalRPS: rps,
			SuccessfulRPS: rps, P50NS: 100, P95NS: 200, P99NS: 300, GeneratorCPU: &cpu}
	}
	trials := func(base, candidate float64) []HTTPTrial {
		return []HTTPTrial{{measurement(base), measurement(candidate)}, {measurement(base), measurement(candidate)}, {measurement(base), measurement(candidate)}}
	}
	for _, tc := range []struct {
		name   string
		trials []HTTPTrial
		want   string
	}{
		{"rust faster", trials(1000, 1200), httpFaster},
		{"baseline faster", trials(1200, 1000), httpBaselineWins},
		{"negligible", trials(1000, 1020), httpNoChange},
		{"missing", trials(1000, 1200)[:2], httpInconclusive},
		{"incorrect faster rust", func() []HTTPTrial { t := trials(1000, 1200); t[0].Candidate.Mismatches = 1; return t }(), httpInconclusive},
		{"error", func() []HTTPTrial { t := trials(1000, 1200); t[0].Candidate.Failures = 1; return t }(), httpInconclusive},
		{"timeout", func() []HTTPTrial { t := trials(1000, 1200); t[0].Candidate.Timeouts = 1; return t }(), httpInconclusive},
		{"saturated", func() []HTTPTrial { t := trials(1000, 1200); t[0].Candidate.GeneratorLimited = true; return t }(), httpInconclusive},
		{"unknown headroom", func() []HTTPTrial { t := trials(1000, 1200); t[0].Candidate.GeneratorCPU = nil; return t }(), httpInconclusive},
		{"noisy", func() []HTTPTrial { t := trials(1000, 1200); t[0].Candidate = measurement(3000); return t }(), httpInconclusive},
		{"tail latency regression", func() []HTTPTrial {
			t := trials(1000, 1200)
			for i := range t {
				t[i].Candidate.P99NS = 400
			}
			return t
		}(), httpInconclusive},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := DecideHTTP(1, tc.trials); got.Verdict != tc.want {
				t.Fatalf("got %s (%s), want %s", got.Verdict, got.Reason, tc.want)
			}
		})
	}
}
