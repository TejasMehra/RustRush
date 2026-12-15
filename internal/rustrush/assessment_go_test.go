package rustrush

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTranslateGoAssessment(t *testing.T) {
	source := []byte(`package calc
func Total(values []int64) int64 {
    var total int64
    for _, value := range values {
        if value > 0 { total += value * 3 }
    }
    return total
}`)
	rust, line, err := translateGoAssessment(source, "Total")
	if err != nil || line != 2 || !strings.Contains(rust, ".wrapping_mul(3_i64)") || !strings.Contains(rust, ".wrapping_add(") {
		t.Fatalf("unexpected translation line=%d err=%v rust=%s", line, err, rust)
	}
}

func TestTranslateGoAssessmentRejectsUnsupportedSemantics(t *testing.T) {
	for _, body := range []string{
		"return values[0]",
		"return int64(len(values))",
		"var x int64; x = 1 / 2; return x",
		"for _, value := range values { values[0] = value }; return 0",
		"var x int64; go f(); return x",
	} {
		source := []byte("package calc\nfunc Total(values []int64) int64 { " + body + " }")
		if _, _, err := translateGoAssessment(source, "Total"); err == nil {
			t.Errorf("accepted unsupported body %q", body)
		}
	}
}

func TestSampledGoFunctionTime(t *testing.T) {
	text := "      30ms 60% 60% 30ms 60% example.com/invoice.Total /tmp/rrwork/invoice/total.go:5\n" +
		"      20ms 40% 100% 20ms 40% example.com/other.Total /tmp/rrwork/other/total.go:5\n"
	if got := sampledGoFunctionTime(text, "Total", "invoice/total.go"); got != 0.03 {
		t.Fatalf("got %f seconds", got)
	}
}

func TestGoAssessmentRejectsShadowedIntegerType(t *testing.T) {
	dir := t.TempDir()
	selected := filepath.Join(dir, "calc.go")
	writeTestFile(t, selected, "package calc\nfunc Total(values []int64) int64 { return 0 }\n")
	writeTestFile(t, filepath.Join(dir, "shadow.go"), "package calc\ntype int64 = uint64\n")
	if _, err := validateGoAssessmentPackage(dir, selected); err == nil {
		t.Fatal("package shadowing the built-in int64 was accepted")
	}
}

func TestGoAssessmentRealDocker(t *testing.T) {
	if os.Getenv("RUSTRUSH_ASSESS_DOCKER_TESTS") != "1" {
		t.Skip("set RUSTRUSH_ASSESS_DOCKER_TESTS=1 to run real Docker assessment tests")
	}
	project := t.TempDir()
	writeTestFile(t, filepath.Join(project, "go.mod"), "module example.com/assessment-test\n\ngo 1.22\n")
	writeTestFile(t, filepath.Join(project, "calc", "total.go"), `package calc
	func Total(values []int64) int64 {
	    var total int64
	    for _, value := range values { total += value * 9223372036854775807 }
	    return total
	}
	`)
	writeTestFile(t, filepath.Join(project, "input.json"), "[[2,-3],[4,1]]")
	report, err := RunAssessment(context.Background(), AssessmentOptions{
		Project: project, Workload: "calc/total.go", Input: "input.json",
		Target: "calc/total.go:Total", AllowExecute: true, Timeout: 120 * time.Second, Repetitions: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.Correctness != "PASSED" || report.Cases != 6 || report.RepresentativeCases != 2 || report.GeneratedCases != 4 || report.Target == nil ||
		report.Profile.Method != "sampled_cpu" || report.HotspotShare != nil || report.UpperBound != nil {
		t.Fatalf("unexpected assessment: %+v", report)
	}
}
