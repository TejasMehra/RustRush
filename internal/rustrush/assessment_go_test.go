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

func TestTranslateGoAssessmentNamedResult(t *testing.T) {
	for _, body := range []string{"sum += 3; return", "sum += 3; return sum"} {
		source := []byte("package calc\nfunc Total(values []int64) (sum int64) { " + body + " }")
		rust, _, err := translateGoAssessment(source, "Total")
		if err != nil || !strings.Contains(rust, "let mut rr_sum: i64 = 0") || !strings.Contains(rust, "Ok(rr_sum)") {
			t.Fatalf("body %q: rust=%s err=%v", body, rust, err)
		}
	}
	for _, result := range []string{"(_ int64)", "(values int64)", "(int64 int64)"} {
		source := []byte("package calc\nfunc Total(values []int64) " + result + " { return }")
		if _, _, err := translateGoAssessment(source, "Total"); err == nil {
			t.Errorf("accepted invalid result variable %s", result)
		}
	}
}

func TestTranslateGoAssessmentIndexedLoop(t *testing.T) {
	source := []byte(`package calc
func Total(values []int64) (total int64) {
	for i := 0; i < len(values); i++ { total += values[i] }
	return
}`)
	rust, _, err := translateGoAssessment(source, "Total")
	if err != nil || !strings.Contains(rust, "for &rr_i in values") || !strings.Contains(rust, "wrapping_add(rr_i)") {
		t.Fatalf("indexed loop translation: %s (%v)", rust, err)
	}
	for _, body := range []string{
		"for i := 1; i < len(values); i++ { total += values[i] }",
		"for i := 0; i <= len(values); i++ { total += values[i] }",
		"for i := 0; i < len(values); i++ { total += int64(i) }",
		"for i := 0; i < len(values); i++ { values[i] = 0 }",
		"var len int64; for i := 0; i < len(values); i++ { total += values[i] }",
	} {
		source := []byte("package calc\nfunc Total(values []int64) (total int64) { " + body + "; return }")
		if _, _, err := translateGoAssessment(source, "Total"); err == nil {
			t.Errorf("accepted unsafe indexed loop %q", body)
		}
	}
}

func TestGoAssessmentRejectsShadowedLenForIndexedLoop(t *testing.T) {
	dir := t.TempDir()
	selected := filepath.Join(dir, "calc.go")
	writeTestFile(t, selected, `package calc
func Total(values []int64) (total int64) {
	for i := 0; i < len(values); i++ { total += values[i] }
	return
}`)
	writeTestFile(t, filepath.Join(dir, "shadow.go"), "package calc\nfunc len([]int64) int { return 1 }\n")
	if _, err := validateGoAssessmentPackage(dir, selected, "Total"); err == nil {
		t.Fatal("package shadowing len was accepted")
	}
}

func TestGoAssessmentIndexedLoopImportAliases(t *testing.T) {
	dir := t.TempDir()
	selected := filepath.Join(dir, "calc.go")
	for _, test := range []struct {
		importSpec string
		valid      bool
	}{
		{`m "math"`, true},
		{`"math"`, false},
		{`len "math"`, false},
	} {
		source := "package calc\nimport " + test.importSpec + "\nfunc Total(values []int64) (total int64) { for i := 0; i < len(values); i++ { total += values[i] }; return }\n"
		writeTestFile(t, selected, source)
		_, err := validateGoAssessmentPackage(dir, selected, "Total")
		if (err == nil) != test.valid {
			t.Errorf("import %s: %v", test.importSpec, err)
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

func TestGoAssessmentBuildDiagnosticSkipsPackageHeader(t *testing.T) {
	stderr := "# example.com/project/calc\ncalc.go:2: missing go.sum entry\n"
	if got := goAssessmentBuildDiagnostic(stderr); got != "calc.go:2: missing go.sum entry" {
		t.Fatalf("diagnostic = %q", got)
	}
}

func TestGoAssessmentRejectsShadowedIntegerType(t *testing.T) {
	dir := t.TempDir()
	selected := filepath.Join(dir, "calc.go")
	writeTestFile(t, selected, "package calc\nfunc Total(values []int64) int64 { return 0 }\n")
	writeTestFile(t, filepath.Join(dir, "shadow.go"), "package calc\ntype int64 = uint64\n")
	if _, err := validateGoAssessmentPackage(dir, selected, "Total"); err == nil {
		t.Fatal("package shadowing the built-in int64 was accepted")
	}
}

func TestGoAssessmentAllowsUnrelatedImports(t *testing.T) {
	dir := t.TempDir()
	selected := filepath.Join(dir, "calc.go")
	writeTestFile(t, selected, "package calc\nimport \"math\"\nvar _ = math.MaxInt64\nfunc Total(values []int64) int64 { return 0 }\n")
	if _, err := validateGoAssessmentPackage(dir, selected, "Total"); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, selected, "package calc\nimport int64 \"math\"\nfunc Total(values []int64) int64 { return 0 }\n")
	if _, err := validateGoAssessmentPackage(dir, selected, "Total"); err == nil {
		t.Fatal("import shadowing the built-in int64 was accepted")
	}
}

func TestGoAssessmentRealDocker(t *testing.T) {
	if os.Getenv("RUSTRUSH_ASSESS_DOCKER_TESTS") != "1" {
		t.Skip("set RUSTRUSH_ASSESS_DOCKER_TESTS=1 to run real Docker assessment tests")
	}

	project := t.TempDir()
	writeTestFile(t, filepath.Join(project, "go.mod"), "module example.com/assessment-test\n\ngo 1.22\n")
	writeTestFile(t, filepath.Join(project, "calc", "total.go"), `package calc
	import m "math"
	var _ = m.MaxInt64
	func Total(values []int64) (total int64) {
	    for i := 0; i < len(values); i++ { total += values[i] * 9223372036854775807 }
	    return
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

func TestGoAssessmentDockerBuildReportsDiagnostic(t *testing.T) {
	if os.Getenv("RUSTRUSH_ASSESS_DOCKER_TESTS") != "1" {
		t.Skip("set RUSTRUSH_ASSESS_DOCKER_TESTS=1 to run real Docker assessment tests")
	}

	project := t.TempDir()
	writeTestFile(t, filepath.Join(project, "go.mod"), "module example.com/assessment-test\n\ngo 1.99\n")
	writeTestFile(t, filepath.Join(project, "calc.go"), "package calc\nfunc Total(values []int64) int64 { return 0 }\n")
	writeTestFile(t, filepath.Join(project, "input.json"), "[1,2]")
	_, err := RunAssessment(context.Background(), AssessmentOptions{
		Project: project, Workload: "calc.go", Input: "input.json",
		Target: "calc.go:Total", AllowExecute: true, Timeout: 120 * time.Second, Repetitions: 3,
	})
	if err == nil || !strings.Contains(err.Error(), "go.mod requires go >= 1.99") {
		t.Fatalf("missing actionable Go build diagnostic: %v", err)
	}
}

func TestGoAssessmentVendoredDependencyDocker(t *testing.T) {
	if os.Getenv("RUSTRUSH_ASSESS_DOCKER_TESTS") != "1" {
		t.Skip("set RUSTRUSH_ASSESS_DOCKER_TESTS=1 to run real Docker assessment tests")
	}
	project := t.TempDir()
	writeTestFile(t, filepath.Join(project, "go.mod"), "module example.com/project\n\ngo 1.22\n\nrequire example.com/dep v1.0.0\n")
	writeTestFile(t, filepath.Join(project, "vendor", "modules.txt"), "# example.com/dep v1.0.0\n## explicit; go 1.22\nexample.com/dep\n")
	writeTestFile(t, filepath.Join(project, "vendor", "example.com", "dep", "dep.go"), "package dep\nfunc Identity(n int) int { return n }\n")
	writeTestFile(t, filepath.Join(project, "calc", "total.go"), `package calc
import "example.com/dep"
var marker = dep.Identity(4)
func Total(values []int64) (total int64) {
	for _, value := range values { if value > 0 { total += value * 3 } }
	return
}
`)
	writeTestFile(t, filepath.Join(project, "input.json"), "[[1,2],[-1,4]]")
	options := AssessmentOptions{
		Project: project, Workload: "calc/total.go", Input: "input.json",
		Target: "calc/total.go:Total", AllowExecute: true, Timeout: 120 * time.Second, Repetitions: 3,
	}
	if _, err := RunAssessment(context.Background(), options); err == nil ||
		!(strings.Contains(err.Error(), "go.sum") || strings.Contains(err.Error(), "module lookup disabled")) {
		t.Fatalf("expected offline dependency failure without vendor opt-in: %v", err)
	}
	options.IncludeGoVendor = true
	report, err := RunAssessment(context.Background(), options)
	if err != nil || report.Correctness != "PASSED" || report.Cases != 6 || !report.GoVendor {
		t.Fatalf("vendored assessment: report=%+v err=%v", report, err)
	}
}
