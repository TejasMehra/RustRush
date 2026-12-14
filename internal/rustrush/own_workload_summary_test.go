package rustrush

import (
	"strings"
	"testing"
)

func TestOwnWorkloadSummaryDoesNotSuggestUnsupportedFlags(t *testing.T) {
	report := Report{Component: "user-supplied workload", Correctness: "PASSED_FOR_CHECKSUM"}
	report.Measurements = []Measurement{
		{Name: "Go baseline", Status: "measured", Samples: []Sample{{DurationNS: 1}, {DurationNS: 100}}},
		{Name: "Rust candidate", Status: "measured", Samples: []Sample{{DurationNS: 1}, {DurationNS: 100}}},
	}
	summary := SummarizeResult(report)
	if summary.Cause != CauseNoisyMeasurements || strings.Contains(summary.NextStep, "--iterations") {
		t.Fatalf("unexpected advice: %+v", summary)
	}
	report.Measurements[0].Warnings = []string{"baseline runtime version is unavailable"}
	summary = SummarizeResult(report)
	if summary.Cause != CauseComparisonIncomplete {
		t.Fatalf("missing runtime version misreported: %+v", summary)
	}
}
