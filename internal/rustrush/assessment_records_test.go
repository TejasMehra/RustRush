package rustrush

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAssessmentRecordFixtureBounds(t *testing.T) {
	for _, tc := range []struct {
		name, fixture, want string
	}{
		{"missing key", `[{"other":"x"}]`, "must contain"},
		{"float payload", `[{"status":"yes","amount":1.5}]`, "floating-point"},
		{"duplicate nested keys", `[{"status":"yes","info":{"a":1,"a":2}}]`, "duplicate"},
		{"unpaired surrogate", `[{"status":"\ud800"}]`, "paired Unicode"},
		{"trailing data", `[{"status":"yes"}] true`, "one JSON array"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "input.json")
			writeTestFile(t, path, tc.fixture)
			if _, err := assessmentRecordInput(path, "status", "yes", false, nil, false, "filter"); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
		})
	}
	path := filepath.Join(t.TempDir(), "input.json")
	writeTestFile(t, path, `[[{"status":"yes","amount":900719925474099312345,"active":true,"nested":[null,"\ud83d\ude00"]},{"status":"no"}],[]]`)
	input, err := assessmentRecordInput(path, "status", "yes", false, nil, false, "filter")
	if err != nil || input.cases != 6 || input.representatives != 2 || !input.varied {
		t.Fatalf("valid structured fixture rejected: %+v, %v", input, err)
	}
	writeTestFile(t, path, `[{"event":0,"status":"yes"},{"status":"other"}]`)
	guard := "event"
	input, err = assessmentRecordInput(path, "status", "yes", true, &guard, true, "filter")
	if err != nil || input.varied {
		t.Fatalf("fixture with no selected records was treated as varied: %+v, %v", input, err)
	}
	writeTestFile(t, path, `[[{"status":"yes"},{"status":"no"}],[{"status":"no"}]]`)
	for _, mode := range []string{"any", "all"} {
		input, err = assessmentRecordInput(path, "status", "yes", false, nil, false, mode)
		if err != nil || input.varied != (mode == "any") {
			t.Fatalf("%s fixture variability: %+v, %v", mode, input, err)
		}
	}
	input, err = assessmentRecordInput(path, "status", "yes", false, nil, false, "sum")
	if err != nil || !input.varied || input.cases != 7 {
		t.Fatalf("count fixture variability: %+v, %v", input, err)
	}
	for _, fixture := range []string{
		`[{"amount":9223372036854775808}]`, `[{"amount":true}]`, `[{"amount":null}]`,
	} {
		writeTestFile(t, path, fixture)
		if _, err := assessmentRecordInput(path, "amount", "", false, nil, false, "sum_amount"); err == nil || !strings.Contains(err.Error(), "signed 64-bit") {
			t.Fatalf("invalid amount %s: %v", fixture, err)
		}
	}
	writeTestFile(t, path, `[[{"amount":9223372036854775807},{"amount":-9223372036854775808}],[{"amount":0}]]`)
	input, err = assessmentRecordInput(path, "amount", "", false, nil, false, "sum_amount")
	if err != nil || !input.varied || input.cases != 7 {
		t.Fatalf("valid amount fixture: %+v, %v", input, err)
	}
}

func TestAssessmentPythonRecordAmountDocker(t *testing.T) {
	if os.Getenv("RUSTRUSH_ASSESS_DOCKER_TESTS") != "1" {
		t.Skip("set RUSTRUSH_ASSESS_DOCKER_TESTS=1 to run real Docker assessment tests")
	}
	project := t.TempDir()
	writeTestFile(t, filepath.Join(project, "app.py"), "def total(records):\n    return sum(r['amount'] for r in records)\n")
	writeTestFile(t, filepath.Join(project, "workload.py"), "from app import total\nfor _ in range(1000):\n    total([{'amount': 10}, {'amount': -4}])\n")
	writeTestFile(t, filepath.Join(project, "input.json"), `[[{"amount":9223372036854775807},{"amount":9223372036854775807}],[],[{"amount":-9223372036854775808},{"amount":0}]]`)
	report, err := RunAssessment(context.Background(), AssessmentOptions{
		Project: project, Workload: "workload.py", Input: "input.json", Target: "app.py:total",
		AllowExecute: true, Timeout: 120 * time.Second, Repetitions: 3,
	})
	if err != nil || report.Correctness != "PASSED" || report.Cases != 8 || report.RepresentativeCases != 3 ||
		report.Verdict != VerdictInconclusive || !strings.Contains(report.Reason, "pre-extracted") {
		t.Fatalf("record amount sum failed: %v, %+v", err, report)
	}
	t.Run("incorrect candidate", func(t *testing.T) {
		runtime, err := newAssessmentRuntime(context.Background(), t.TempDir(), project, "python:3", 120*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		adapter := &pythonAssessmentAdapter{}
		if err := adapter.setup(runtime.tools); err != nil {
			t.Fatal(err)
		}
		target := AssessmentFunction{Path: "app.py", Function: "total", Line: 1}
		source, reason, err := adapter.translate(context.Background(), runtime, target)
		if err != nil || reason != "" {
			t.Fatalf("translate: %q, %v", reason, err)
		}
		incorrect := strings.Replace(source, "record.amount as i128", "0_i128", 1)
		if incorrect == source {
			t.Fatal("candidate mutation was not applied")
		}
		experiment, err := adapter.prepare(target, incorrect, filepath.Join(project, "input.json"))
		if err != nil {
			t.Fatal(err)
		}
		report, err := runtime.compare(context.Background(), AssessmentReport{Verdict: VerdictInconclusive}, experiment, AssessmentOptions{Repetitions: 3, Timeout: 120 * time.Second})
		if err != nil || report.Correctness != "FAILED" || report.Verdict != VerdictInconclusive {
			t.Fatalf("incorrect amount candidate passed: %v, %+v", err, report)
		}
	})
}

func TestAssessmentPythonRecordCountDocker(t *testing.T) {
	if os.Getenv("RUSTRUSH_ASSESS_DOCKER_TESTS") != "1" {
		t.Skip("set RUSTRUSH_ASSESS_DOCKER_TESTS=1 to run real Docker assessment tests")
	}
	for _, expression := range []string{
		`sum(r.get('status') == 'é' for r in records)`,
		`sum(1 for r in records if 'event' in r and r.get('status') != 'é')`,
	} {
		t.Run(expression, func(t *testing.T) {
			project := t.TempDir()
			writeTestFile(t, filepath.Join(project, "app.py"), "def count(records):\n    return "+expression+"\n")
			writeTestFile(t, filepath.Join(project, "workload.py"), "from app import count\nfor _ in range(1000):\n    count([{'event': 1, 'status': 'é'}, {'event': 2, 'status': 'other'}])\n")
			writeTestFile(t, filepath.Join(project, "input.json"), `[[{"event":1,"status":"é"},{"event":2,"status":null},{"event":3,"status":"é"}],[],[{"event":3,"status":"other"},{}]]`)
			report, err := RunAssessment(context.Background(), AssessmentOptions{
				Project: project, Workload: "workload.py", Input: "input.json", Target: "app.py:count",
				AllowExecute: true, Timeout: 120 * time.Second, Repetitions: 3,
			})
			if err != nil || report.Correctness != "PASSED" || report.Cases != 8 || report.RepresentativeCases != 3 ||
				report.Verdict != VerdictInconclusive || !strings.Contains(report.Reason, "pre-extracted") ||
				report.GenerationMethod != "deterministic" || len(report.Measurements) != 2 {
				t.Fatalf("record count failed: %v, %+v", err, report)
			}
		})
	}
	t.Run("shadowed sum is rejected", func(t *testing.T) {
		project := t.TempDir()
		writeTestFile(t, filepath.Join(project, "app.py"), "sum = lambda values: 1\ndef count(records):\n    return sum(r.get('status') == 'é' for r in records)\n")
		writeTestFile(t, filepath.Join(project, "workload.py"), "from app import count\nfor _ in range(1000):\n    count([{'status': 'é'}])\n")
		writeTestFile(t, filepath.Join(project, "input.json"), `[[{"status":"é"}],[{"status":"other"}]]`)
		report, err := RunAssessment(context.Background(), AssessmentOptions{
			Project: project, Workload: "workload.py", Input: "input.json", Target: "app.py:count",
			AllowExecute: true, Timeout: 120 * time.Second, Repetitions: 3,
		})
		if err == nil && (report.Correctness == "PASSED" || report.Verdict != VerdictInconclusive) {
			t.Fatalf("shadowed sum was assessed as correct: %+v", report)
		}
	})
}

func TestAssessmentPythonRecordValidationDocker(t *testing.T) {
	if os.Getenv("RUSTRUSH_ASSESS_DOCKER_TESTS") != "1" {
		t.Skip("set RUSTRUSH_ASSESS_DOCKER_TESTS=1 to run real Docker assessment tests")
	}
	for _, tc := range []struct {
		name, expression string
	}{
		{"any equality", `any(r.get('status') == 'é' for r in records)`},
		{"all inequality with guard", `all('event' in r and r.get('status') != 'é' for r in records)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project := t.TempDir()
			writeTestFile(t, filepath.Join(project, "app.py"), "def validate(records):\n    return "+tc.expression+"\n")
			writeTestFile(t, filepath.Join(project, "workload.py"), "from app import validate\nfor _ in range(1000):\n    validate([{'event': 1, 'status': 'é'}, {'event': 2, 'status': 'other'}])\n")
			writeTestFile(t, filepath.Join(project, "input.json"), `[[{"event":1,"status":"é"},{"event":2,"status":null}],[],[{"event":3,"status":"other"},{}]]`)
			report, err := RunAssessment(context.Background(), AssessmentOptions{
				Project: project, Workload: "workload.py", Input: "input.json", Target: "app.py:validate",
				AllowExecute: true, Timeout: 120 * time.Second, Repetitions: 3,
			})
			if err != nil || report.Correctness != "PASSED" || report.Cases != 7 || report.RepresentativeCases != 3 ||
				report.GenerationMethod != "deterministic" || len(report.Measurements) != 2 {
				t.Fatalf("record validation failed: %v, %+v", err, report)
			}
		})
	}
	t.Run("shadowed builtin is rejected", func(t *testing.T) {
		project := t.TempDir()
		writeTestFile(t, filepath.Join(project, "app.py"), "any = lambda values: True\ndef validate(records):\n    return any(r.get('status') == 'é' for r in records)\n")
		writeTestFile(t, filepath.Join(project, "workload.py"), "from app import validate\nfor _ in range(1000):\n    validate([{'status': 'é'}])\n")
		writeTestFile(t, filepath.Join(project, "input.json"), `[[{"status":"é"}],[{"status":"other"}]]`)
		report, err := RunAssessment(context.Background(), AssessmentOptions{
			Project: project, Workload: "workload.py", Input: "input.json", Target: "app.py:validate",
			AllowExecute: true, Timeout: 120 * time.Second, Repetitions: 3,
		})
		if err == nil && (report.Correctness == "PASSED" || report.Verdict != VerdictInconclusive) {
			t.Fatalf("shadowed builtin was assessed as correct: %+v", report)
		}
	})
}

func TestAssessmentPythonRecordFilterDocker(t *testing.T) {
	if os.Getenv("RUSTRUSH_ASSESS_DOCKER_TESTS") != "1" {
		t.Skip("set RUSTRUSH_ASSESS_DOCKER_TESTS=1 to run real Docker assessment tests")
	}
	for _, tc := range []struct {
		name, expression, fixture string
	}{
		{"equal", `r['status'] == 'é'`, `[[{"status":"\u00e9","id":900719925474099312345,"nested":{"ok":true,"x":null}},{"status":"other","id":-5}],[{"status":"","value":["雪"]},{"status":null},{"status":7}]]`},
		{"not equal", `r['status'] != 'é'`, `[[{"status":"\u00e9","id":900719925474099312345},{"status":"other"}],[{"status":null},{"status":7}]]`},
		{"empty string", `r['status'] == ''`, `[[{"status":""},{"status":"other"}],[{"status":null}]]`},
		{"guard and get", `'event' in r and r.get('status') == 'é'`, `[[{"event":0,"status":"\u00e9"},{"event":1,"status":null},{"status":"é"},{"event":2}],[{"event":3,"status":"other"}]]`},
		{"guard and subscript", `'event' in r and r['status'] == 'é'`, `[[{"event":0,"status":"é"},{"status":"é"},{"other":true}],[{"event":3,"status":null}]]`},
		{"missing get inequality", `r.get('status') != 'é'`, `[[{"status":"é"},{"status":null},{},{"status":1}]]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project := t.TempDir()
			writeTestFile(t, filepath.Join(project, "app.py"), "def select(records: list[dict]) -> list[dict]:\n    return [r for r in records if "+tc.expression+"]\n")
			writeTestFile(t, filepath.Join(project, "workload.py"), "from app import select\nfor _ in range(1000):\n    select([{'status': 'é'}, {'status': 'other'}])\n")
			writeTestFile(t, filepath.Join(project, "input.json"), tc.fixture)
			report, err := RunAssessment(context.Background(), AssessmentOptions{
				Project: project, Workload: "workload.py", Input: "input.json", Target: "app.py:select",
				AllowExecute: true, Timeout: 120 * time.Second, Repetitions: 3,
			})
			wantRepresentatives := 2
			if tc.name == "missing get inequality" {
				wantRepresentatives = 1
			}
			if err != nil || report.Correctness != "PASSED" || report.Cases != wantRepresentatives+4 || report.RepresentativeCases != wantRepresentatives ||
				report.GenerationMethod != "deterministic" || len(report.Measurements) != 2 {
				t.Fatalf("record assessment failed: %v, %+v", err, report)
			}
		})
	}
	for _, tc := range []struct {
		name, expression string
	}{
		{"incorrect filter candidate", "[r for r in records if r['status'] == 'yes']"},
		{"incorrect boolean candidate", "any(r['status'] == 'yes' for r in records)"},
		{"incorrect count candidate", "sum(r['status'] == 'yes' for r in records)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project, temporary := t.TempDir(), t.TempDir()
			writeTestFile(t, filepath.Join(project, "app.py"), "def select(records):\n    return "+tc.expression+"\n")
			fixture := filepath.Join(project, "input.json")
			writeTestFile(t, fixture, `[{"status":"yes"},{"status":"no"}]`)
			runtime, err := newAssessmentRuntime(context.Background(), temporary, project, "python:3", 120*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			adapter := &pythonAssessmentAdapter{}
			if err := adapter.setup(runtime.tools); err != nil {
				t.Fatal(err)
			}
			target := AssessmentFunction{Path: "app.py", Function: "select", Line: 1}
			source, reason, err := adapter.translate(context.Background(), runtime, target)
			if err != nil || reason != "" {
				t.Fatalf("translate: %q, %v", reason, err)
			}
			incorrect := strings.Replace(source, " == Some", " != Some", 1)
			if incorrect == source {
				t.Fatal("candidate mutation was not applied")
			}
			experiment, err := adapter.prepare(target, incorrect, fixture)
			if err != nil {
				t.Fatal(err)
			}
			report, err := runtime.compare(context.Background(), AssessmentReport{Verdict: VerdictInconclusive}, experiment, AssessmentOptions{Repetitions: 3, Timeout: 120 * time.Second})
			if err != nil || report.Correctness != "FAILED" || report.Verdict != VerdictInconclusive {
				t.Fatalf("incorrect record candidate passed: %v, %+v", err, report)
			}
		})
	}
}
