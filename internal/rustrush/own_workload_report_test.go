package rustrush

import (
	"strings"
	"testing"
)

func TestOwnWorkloadSavedReportsFailClosed(t *testing.T) {
	report := Report{Project: "project", Component: "user-supplied workload"}
	if result := CompareReports(report, report); !strings.Contains(result, "sources are not fingerprinted") {
		t.Fatalf("unverified source comparison was accepted: %s", result)
	}
}
