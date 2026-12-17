package rustrush

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTranslateJavaScriptAssessment(t *testing.T) {
	source := `function total(values) {
		let total = 0;
		for (const value of values) {
			if (value > 0) { total += value * 3; }
		}
		return total;
	}`
	rust, err := translateJavaScriptAssessment(source, "total")
	if err != nil || !strings.Contains(rust, "__rustrush_add(rr_total, __rustrush_mul(rr_value, 3_i64)?)?") {
		t.Fatalf("unexpected translation: %v\n%s", err, rust)
	}
	source = `function total(values) {
		let total = -1;
		for (const value of values) {
			if (value === 0) { total = total - value; }
			else { total *= value; }
		}
		return total;
	}`
	if _, err := translateJavaScriptAssessment(source, "total"); err != nil {
		t.Fatalf("supported conditional and arithmetic rejected: %v", err)
	}
}

func TestTranslateJavaScriptRecordFilter(t *testing.T) {
	for _, source := range []string{
		`function select(records) { return records.filter(r => r.status === "é"); }`,
		`function select(records) { return records.filter((r) => { return r.status === 'é'; }); }`,
	} {
		filter, err := translateJavaScriptRecordFilter(source, "select")
		if err != nil || filter.key != "status" || filter.value != "é" ||
			!strings.Contains(filter.rust, "195, 169") {
			t.Fatalf("unexpected record translation: %+v, %v", filter, err)
		}
	}
	for _, source := range []string{
		`function select(records) { return records.filter(r => r.status == "yes"); }`,
		`function select(records) { return records.filter(r => r.status === "\u0061"); }`,
		`function select(records) { return records.map(r => r.status === "yes"); }`,
		`function select(records) { return other.filter(r => r.status === "yes"); }`,
		`function select(records) { return records.filter(r => r.status === other); }`,
	} {
		if _, err := translateJavaScriptRecordFilter(source, "select"); err == nil {
			t.Errorf("accepted unsupported record filter %q", source)
		}
	}
}

func TestJavaScriptRecordInput(t *testing.T) {
	fixture := filepath.Join(t.TempDir(), "input.json")
	filter := javascriptRecordFilter{key: "status", value: "", notEqual: true}
	writeTestFile(t, fixture, `[{},{"status":null},{"status":""},{"status":false},{"status":"\ud83d\ude80","n":-9007199254740991}]`)
	input, err := filter.input(fixture)
	if err != nil || !input.varied || input.cases != 5 || !strings.Contains(string(input.data), "\nx\n1\n") || !strings.Contains(string(input.data), "\nxf09f9a80\n") {
		t.Fatalf("unexpected input: %s, %v", input.data, err)
	}
	for _, data := range []string{
		`[{"n":[9007199254740992]}]`, `[{"n":-9007199254740992}]`, `[{"n":1.5}]`,
		`[{"status":"\ud800"}]`, `[{"status":"a","\u0073tatus":"b"}]`, `[{},null]`,
	} {
		writeTestFile(t, fixture, data)
		if _, err := filter.input(fixture); err == nil {
			t.Errorf("accepted %s", data)
		}
	}
}

func TestJavaScriptRecordFilterDocker(t *testing.T) {
	if os.Getenv("RUSTRUSH_ASSESS_DOCKER_TESTS") != "1" {
		t.Skip("set RUSTRUSH_ASSESS_DOCKER_TESTS=1 to run real Docker assessment tests")
	}
	for _, extension := range []string{"js", "ts"} {
		t.Run(extension, func(t *testing.T) {
			project := t.TempDir()
			source := `function select(records) { return records.filter(r => r.status === "é"); }
module.exports = { select };`
			if extension == "ts" {
				source = `export function select(records: {status?: unknown}[]): {status?: unknown}[] {
return records.filter(r => r.status !== "é");
}`
			}
			workload := "records." + extension
			writeTestFile(t, filepath.Join(project, workload), source)
			writeTestFile(t, filepath.Join(project, "input.json"), `[[{"status":"é","nested":{"x":[null,9007199254740991]}},{},{"status":null},{"status":"e\u0301"},{"status":false},{"status":["é"]}],[],[{"status":"other"},{"status":"\u00e9"},{"status":"é"}]]`)
			report, err := RunAssessment(context.Background(), AssessmentOptions{
				Project: project, Workload: workload, Input: "input.json", Target: workload + ":select",
				AllowExecute: true, Timeout: 120 * time.Second, Repetitions: 3,
			})
			if err != nil || report.Correctness != "PASSED" || report.Cases != 7 ||
				report.GeneratedRust == "" || len(report.Measurements) != 2 ||
				report.Verdict != VerdictInconclusive || !strings.Contains(report.Reason, "pre-extracted") {
				t.Fatalf("record assessment failed: %v, %+v", err, report)
			}
			for _, m := range report.Measurements {
				if len(m.Samples) != 3 || m.MedianNS == 0 || m.ErrorCount != 0 {
					t.Fatalf("invalid measurement: %+v", m)
				}
				t.Logf("%s median %.3f ms", m.Name, float64(m.MedianNS)/1e6)
			}
		})
	}
}

func TestJavaScriptRecordInheritedFieldDocker(t *testing.T) {
	if os.Getenv("RUSTRUSH_ASSESS_DOCKER_TESTS") != "1" {
		t.Skip("set RUSTRUSH_ASSESS_DOCKER_TESTS=1 to run real Docker assessment tests")
	}
	project := t.TempDir()
	writeTestFile(t, filepath.Join(project, "records.js"), `Object.prototype.status = "yes";
function select(records) { return records.filter(r => r.status === "yes"); }
module.exports = {select};`)
	writeTestFile(t, filepath.Join(project, "input.json"), `[{},{"status":"no"}]`)
	report, err := RunAssessment(context.Background(), AssessmentOptions{
		Project: project, Workload: "records.js", Target: "records.js:select", Input: "input.json",
		AllowExecute: true, Timeout: 120 * time.Second, Repetitions: 3,
	})
	if err == nil || !strings.Contains(err.Error(), "profile selected javascript function") || len(report.Measurements) != 0 {
		t.Fatalf("expected inherited field rejection during profiling, got %v, %+v", err, report)
	}
}

func TestTranslateJavaScriptAssessmentRejectsUnsupportedSemantics(t *testing.T) {
	for _, body := range []string{
		"return values[0]",
		"return values.length",
		"return 1 / 2",
		"return 010",
		"return 9007199254740992",
		"return external(values)",
		"for (const value of values) { values[0] = value; } return 0",
		"let total = 0; for (let value of values) { total += value; } return total",
	} {
		if _, err := translateJavaScriptAssessment("function total(values) { "+body+" }", "total"); err == nil {
			t.Errorf("accepted unsupported body %q", body)
		}
	}
}

func TestTranslateJavaScriptAssessmentIndexedLoop(t *testing.T) {
	source := `function total(values) {
		let total = 0;
		for (let i = 0, n = values.length; i < n; ++i) {
			const value = +values[i];
			if (value) total += value;
		}
		return total;
	}`
	rust, err := translateJavaScriptAssessment(source, "total")
	if err != nil || !strings.Contains(rust, "for &rr_i in values") ||
		!strings.Contains(rust, "let rr_value: i64 = rr_i") || !strings.Contains(rust, "(rr_value != 0)") {
		t.Fatalf("indexed loop translation: %s (%v)", rust, err)
	}
	for _, body := range []string{
		"for (let i = 1, n = values.length; i < n; ++i) { total += values[i]; }",
		"for (let i = 0, n = values.length; i <= n; ++i) { total += values[i]; }",
		"for (let i = 0, n = values.length; i < n; ++i) { total += i; }",
		"for (let i = 0, n = values.length; i < n; ++i) { values[i] = 0; }",
		"for (let i = 0, n = values.length; i < n; ++i) { const value = values[i]; value = 2; total += value; }",
	} {
		source := "function total(values) { let total = 0; " + body + " return total; }"
		if _, err := translateJavaScriptAssessment(source, "total"); err == nil {
			t.Errorf("accepted unsafe indexed loop %q", body)
		}
	}
}

func TestJavaScriptAssessmentRealDocker(t *testing.T) {
	if os.Getenv("RUSTRUSH_ASSESS_DOCKER_TESTS") != "1" {
		t.Skip("set RUSTRUSH_ASSESS_DOCKER_TESTS=1 to run real Docker assessment tests")
	}

	project := t.TempDir()
	writeTestFile(t, filepath.Join(project, "invoice", "total.js"), `"use strict";
	function total(values) {
	    let add = 0;
	    for (const value of values) { if (value > 0) { add += value * 3; } }
	    return add;
	}
	module.exports = { total };
	`)
	writeTestFile(t, filepath.Join(project, "input.json"), "[[2,3],[-1,4]]")
	report, err := RunAssessment(context.Background(), AssessmentOptions{
		Project: project, Workload: "invoice/total.js", Input: "input.json",
		Target: "invoice/total.js:total", AllowExecute: true, Timeout: 120 * time.Second, Repetitions: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.Correctness != "PASSED" || report.Cases != 6 || report.RepresentativeCases != 2 || report.GeneratedCases != 4 || report.Target == nil ||
		report.Profile.Method != "sampled_cpu" || report.HotspotShare != nil || report.UpperBound != nil {
		t.Fatalf("unexpected assessment: %+v", report)
	}
}

func TestJavaScriptDefaultExportRealDocker(t *testing.T) {
	if os.Getenv("RUSTRUSH_ASSESS_DOCKER_TESTS") != "1" {
		t.Skip("set RUSTRUSH_ASSESS_DOCKER_TESTS=1 to run real Docker assessment tests")
	}
	project := t.TempDir()
	writeTestFile(t, filepath.Join(project, "package.json"), `{"type":"module"}`)
	writeTestFile(t, filepath.Join(project, "total.js"), `
	export default function total(values) {
	    let result = 0;
	    for (let i = 0, n = values.length; i < n; ++i) {
	        const value = +values[i];
	        if (value) result += value;
	    }
	    return result;
	}
	`)
	writeTestFile(t, filepath.Join(project, "input.json"), "[[2,3],[-1,4]]")
	report, err := RunAssessment(context.Background(), AssessmentOptions{
		Project: project, Workload: "total.js", Input: "input.json",
		Target: "total.js:total", AllowExecute: true, Timeout: 120 * time.Second, Repetitions: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.Correctness != "PASSED" || report.Cases != 6 || report.Language != "javascript" {
		t.Fatalf("unexpected assessment: %+v", report)
	}
}

func TestTypeScriptAssessmentRealDocker(t *testing.T) {
	if os.Getenv("RUSTRUSH_ASSESS_DOCKER_TESTS") != "1" {
		t.Skip("set RUSTRUSH_ASSESS_DOCKER_TESTS=1 to run real Docker assessment tests")
	}
	for _, extension := range []string{"ts", "cts"} {
		t.Run(extension, func(t *testing.T) {
			project := t.TempDir()
			source := `
	function total(values: number[]): number {
	    let result: number = 0;
	    for (const value of values) { if (value > 0) { result += value * 3; } }
	    return result;
	}
	`
			if extension == "ts" {
				source = "export " + strings.TrimSpace(source)
			} else {
				source += "\nmodule.exports = { total };\n"
			}
			workload := "invoice/total." + extension
			writeTestFile(t, filepath.Join(project, workload), source)
			writeTestFile(t, filepath.Join(project, "input.json"), "[[2,3],[-1,4]]")
			report, err := RunAssessment(context.Background(), AssessmentOptions{
				Project: project, Workload: workload, Input: "input.json",
				Target: workload + ":total", AllowExecute: true, Timeout: 120 * time.Second, Repetitions: 3,
			})
			if err != nil {
				t.Fatal(err)
			}
			if report.Language != "typescript" || report.Correctness != "PASSED" || report.Cases != 6 ||
				report.RepresentativeCases != 2 || report.GeneratedCases != 4 || report.Target == nil ||
				report.Profile.Method != "sampled_cpu" || report.HotspotShare != nil || report.UpperBound != nil {
				t.Fatalf("unexpected assessment: %+v", report)
			}
		})
	}
}

func TestTypeScriptAssessmentRejectsUnsupportedSyntax(t *testing.T) {
	if os.Getenv("RUSTRUSH_ASSESS_DOCKER_TESTS") != "1" {
		t.Skip("set RUSTRUSH_ASSESS_DOCKER_TESTS=1 to run real Docker assessment tests")
	}
	project := t.TempDir()
	writeTestFile(t, filepath.Join(project, "total.ts"), `enum Factor { Three = 3 }
	export function total(values: number[]): number { return Factor.Three; }`)
	writeTestFile(t, filepath.Join(project, "input.json"), "[2,3]")
	_, err := RunAssessment(context.Background(), AssessmentOptions{
		Project: project, Workload: "total.ts", Input: "input.json",
		Target: "total.ts:total", AllowExecute: true, Timeout: 120 * time.Second, Repetitions: 3,
	})
	if err == nil || !strings.Contains(err.Error(), "profile selected typescript function") {
		t.Fatalf("unsupported TypeScript enum was not rejected: %v", err)
	}
}

func TestTypeScriptAssessmentDockerMismatchIsInconclusive(t *testing.T) {
	if os.Getenv("RUSTRUSH_ASSESS_DOCKER_TESTS") != "1" {
		t.Skip("set RUSTRUSH_ASSESS_DOCKER_TESTS=1 to run real Docker assessment tests")
	}
	project := t.TempDir()
	writeTestFile(t, filepath.Join(project, "total.ts"), `
	Array.prototype[Symbol.iterator] = function* () {
	    for (let i = 0; i < this.length; i++) {
	        yield typeof this[i] === "number" ? this[i] * 2 : this[i];
	    }
	};
	export function total(values: number[]): number {
	    let result = 0;
	    for (const value of values) { result += value; }
	    return result;
	}
	`)
	writeTestFile(t, filepath.Join(project, "input.json"), "[2,3,1]")
	report, err := RunAssessment(context.Background(), AssessmentOptions{
		Project: project, Workload: "total.ts", Input: "input.json",
		Target: "total.ts:total", AllowExecute: true, Timeout: 120 * time.Second, Repetitions: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.Correctness != "FAILED" || report.Verdict != VerdictInconclusive {
		t.Fatalf("mismatch produced an unsafe conclusion: %+v", report)
	}
}

func TestJavaScriptAssessmentDockerMismatchIsInconclusive(t *testing.T) {
	if os.Getenv("RUSTRUSH_ASSESS_DOCKER_TESTS") != "1" {
		t.Skip("set RUSTRUSH_ASSESS_DOCKER_TESTS=1 to run real Docker assessment tests")
	}

	project := t.TempDir()
	writeTestFile(t, filepath.Join(project, "total.js"), `
	Array.prototype[Symbol.iterator] = function* () {
	    for (let i = 0; i < this.length; i++) {
	        yield typeof this[i] === "number" ? this[i] * 2 : this[i];
	    }
	};
	function total(values) {
	    let result = 0;
	    for (const value of values) { result += value; }
	    return result;
	}
	module.exports = { total };
	`)
	writeTestFile(t, filepath.Join(project, "input.json"), "[2,3,1]")
	report, err := RunAssessment(context.Background(), AssessmentOptions{
		Project: project, Workload: "total.js", Input: "input.json",
		Target: "total.js:total", AllowExecute: true, Timeout: 120 * time.Second, Repetitions: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.Correctness != "FAILED" || report.Verdict != VerdictInconclusive {
		t.Fatalf("mismatch produced an unsafe conclusion: %+v", report)
	}
}

func TestJavaScriptAssessmentDockerUnsafeIntermediateIsInconclusive(t *testing.T) {
	if os.Getenv("RUSTRUSH_ASSESS_DOCKER_TESTS") != "1" {
		t.Skip("set RUSTRUSH_ASSESS_DOCKER_TESTS=1 to run real Docker assessment tests")
	}
	project := t.TempDir()
	writeTestFile(t, filepath.Join(project, "total.js"), `
	function total(values) {
	    let result = 0;
	    for (const value of values) {
	        result += value * 9007199254740991 - value * 9007199254740991;
	    }
	    return result;
	}
	module.exports = { total };
	`)
	writeTestFile(t, filepath.Join(project, "input.json"), "[2]")
	report, err := RunAssessment(context.Background(), AssessmentOptions{
		Project: project, Workload: "total.js", Input: "input.json",
		Target: "total.js:total", AllowExecute: true, Timeout: 120 * time.Second, Repetitions: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.Correctness != "INCOMPLETE" || report.Verdict != VerdictInconclusive {
		t.Fatalf("unsafe intermediate produced an unsafe conclusion: %+v", report)
	}
}
