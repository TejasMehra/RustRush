package rustrush

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAssessmentAIDevelopmentCasesAreHeldOut(t *testing.T) {
	input := []byte("2\n3\n2\n-3\n5\n3\n3\n-4\n7\n")
	development, err := assessmentAIDevelopmentInput(input)
	if err != nil {
		t.Fatal(err)
	}
	reader := bytes.NewReader(development)
	var count, size int
	if _, err := fmt.Fscan(reader, &count); err != nil || count != 2 {
		t.Fatalf("invalid development case count: %d %v", count, err)
	}
	for i := 0; i < count; i++ {
		var first, second, third int
		if _, err := fmt.Fscan(reader, &size, &first, &second, &third); err != nil || size != 3 ||
			first == 2 || first == 3 {
			t.Fatalf("development case overlaps held-out input: %d %d %d %v", first, second, third, err)
		}
	}
	if _, err := assessmentAIDevelopmentInput([]byte("1\n2\n1")); err == nil {
		t.Fatal("accepted malformed held-out input")
	}
}

func TestAssessmentAITextDevelopmentCasesAreHeldOut(t *testing.T) {
	fixture := filepath.Join(t.TempDir(), "input.json")
	writeTestFile(t, fixture, `[" \u2003rr-dev-0\t","secret fixture"]`)
	input, err := assessmentTextInput(fixture, nil)
	if err != nil {
		t.Fatal(err)
	}
	development, err := assessmentAITextDevelopmentInput(input.data)
	if err != nil {
		t.Fatal(err)
	}
	reader := bytes.NewReader(development)
	var count int
	if _, err := fmt.Fscan(reader, &count); err != nil || count != 2 {
		t.Fatalf("invalid text development count: %d %v", count, err)
	}
	for i := 0; i < count; i++ {
		var token string
		if _, err := fmt.Fscan(reader, &token); err != nil || bytes.Contains(input.data, []byte(token+"\n")) {
			t.Fatalf("text development case overlaps held-out input: %q, %v", token, err)
		}
	}
	if _, err := assessmentAITextDevelopmentInput([]byte("1\nxGG\n")); err == nil {
		t.Fatal("accepted malformed text development input")
	}
}

func TestAssessmentAICompilerFeedbackIsSanitized(t *testing.T) {
	stderr := []byte("error[E0308]: incompatible values\n --> /private/secret.rs:9:1\n secret=123\n")
	if got := assessmentAICompilerFeedback(stderr); got != "The previous candidate did not compile (Rust E0308)." {
		t.Fatalf("unexpected compiler feedback: %s", got)
	}
}

func TestAssessmentAIDevelopmentCompilerFailure(t *testing.T) {
	if os.Getenv("RUSTRUSH_ASSESS_DOCKER_TESTS") != "1" {
		t.Skip("set RUSTRUSH_ASSESS_DOCKER_TESTS=1 to run real Docker assessment tests")
	}
	runtime, err := newAssessmentRuntime(context.Background(), t.TempDir(), t.TempDir(), "python:3", 60*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	feedback, err := runtime.validateAIDevelopment(context.Background(), assessmentExperiment{
		baselineName: "baseline.py", baseline: []byte("pass\n"),
		candidate: []byte("fn candidate() { let x: i32 = \"private-diagnostic\"; }\n"),
		input:     []byte("1\n0\n"),
	})
	if err != nil || !strings.Contains(feedback, "did not compile") ||
		strings.Contains(feedback, "private-diagnostic") || strings.Contains(feedback, "/rr/") {
		t.Fatalf("compiler feedback was not safely classified: %q, %v", feedback, err)
	}
}

func TestAssessmentAIIntermediateContract(t *testing.T) {
	valid := `{"function":"candidate","input_type":"list[int]","output_type":"int","helpers":[],"assumptions":[],"unsupported_behavior":[]}`
	if _, err := parseAssessmentAIIntermediate(valid); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{
		`{"function":"candidate","input_type":"list[int]","output_type":"int","helpers":["fs"],"assumptions":[],"unsupported_behavior":[]}`,
		`{"function":"candidate","input_type":"list[int]","output_type":"int","helpers":[],"assumptions":[],"unsupported_behavior":[],"extra":"x"}`,
		valid + `{}`,
		`{"function":"candidate","input_type":"list[int]","output_type":"int","helpers":[],"assumptions":["<img src=x>"],"unsupported_behavior":[]}`,
	} {
		if _, err := parseAssessmentAIIntermediate(invalid); err == nil {
			t.Errorf("accepted invalid AI candidate: %s", invalid)
		}
	}
}

func TestAssessmentAIGoSourceExtraction(t *testing.T) {
	project := t.TempDir()
	writeTestFile(t, filepath.Join(project, "calc.go"), "package calc\n// comment\nfunc Total(values []int64) int64 {\n total := int64(0)\n return total\n}\n")
	source, err := assessmentAIOriginalSource(project, &goAssessmentAdapter{}, AssessmentFunction{Path: "calc.go", Function: "Total"})
	if err != nil || !strings.Contains(source, "func Total") || strings.Contains(source, "package calc") ||
		!strings.Contains(source, "return total") {
		t.Fatalf("unexpected Go AI source: %q, %v", source, err)
	}
}

func TestAssessmentAIProviderSystemNamesLanguage(t *testing.T) {
	for _, language := range []string{"python", "go", "javascript", "typescript"} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var payload struct {
				Messages []struct {
					Role    string `json:"role"`
					Content string `json:"content"`
				} `json:"messages"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			if len(payload.Messages) != 2 || !strings.Contains(payload.Messages[0].Content, language) ||
				!strings.Contains(payload.Messages[0].Content, "unsupported_behavior") {
				t.Errorf("provider prompt did not identify %s: %+v", language, payload.Messages)
			}
			response, _ := json.Marshal(map[string]any{
				"choices": []any{map[string]any{"message": map[string]string{"content": `{"function":"def candidate(values: list[int]) -> int:\n    return 0\n","input_type":"list[int]","output_type":"int","helpers":[],"assumptions":[],"unsupported_behavior":[]}`}}},
			})
			fmt.Fprint(w, string(response))
		}))
		provider, err := newOpenAICompatibleAssessmentProvider(assessmentAIProviderConfig{
			BaseURL: server.URL, Model: "mock", Timeout: time.Second, MaxResponseBytes: 16 << 10,
		})
		if err != nil {
			server.Close()
			t.Fatal(err)
		}
		if _, err := provider.generate(context.Background(), assessmentAIGenerationRequest{
			Language: language, Function: "Total", Source: "func Total() int { return 0 }",
		}, true); err != nil {
			t.Errorf("%s provider request: %v", language, err)
		}
		server.Close()
	}
}

func TestAssessmentAIDoesNotTransmitWithoutNeedOrConsent(t *testing.T) {
	if os.Getenv("RUSTRUSH_ASSESS_DOCKER_TESTS") != "1" {
		t.Skip("set RUSTRUSH_ASSESS_DOCKER_TESTS=1 to run real Docker assessment tests")
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		calls.Add(1)
	}))
	defer server.Close()
	for _, tc := range []struct {
		name, function string
		deny           bool
	}{
		{"supported deterministic", "total = 0\n    for value in values:\n        total += value\n    return total", false},
		{"denied source consent", "return sum(values)", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project := t.TempDir()
			writeTestFile(t, filepath.Join(project, "app.py"), "def f(values: list[int]) -> int:\n    "+tc.function+"\n")
			writeTestFile(t, filepath.Join(project, "workload.py"), "from app import f\nfor _ in range(500):\n    f([1, 2, 3])\n")
			writeTestFile(t, filepath.Join(project, "input.json"), "[[1,2],[-1,4]]")
			report, err := RunAssessment(context.Background(), AssessmentOptions{
				Project: project, Workload: "workload.py", Input: "input.json", Target: "app.py:f",
				AllowExecute: true, Timeout: 60 * time.Second, Repetitions: 3, Generator: "auto",
				AI: AssessmentAIConfig{
					Provider: "openai-compatible", Model: "mock", BaseURL: server.URL,
					Timeout: time.Second, MaxResponseBytes: 16 << 10, MaxAttempts: 1,
				},
				AuthorizeSourceTransmission: func(AssessmentAIDisclosure) error {
					return fmt.Errorf("source transmission denied")
				},
			})
			if tc.deny {
				if err == nil || !strings.Contains(err.Error(), "source transmission denied") {
					t.Fatalf("expected consent failure, got %v", err)
				}
			} else if err != nil || report.GenerationMethod != "deterministic" || report.Correctness != "PASSED" {
				t.Fatalf("deterministic assessment failed: %v, %+v", err, report)
			}
			if calls.Load() != 0 {
				t.Fatal("sent source without need or consent")
			}
		})
	}
}

func TestAssessmentAIPythonRealDocker(t *testing.T) {
	if os.Getenv("RUSTRUSH_ASSESS_DOCKER_TESTS") != "1" {
		t.Skip("set RUSTRUSH_ASSESS_DOCKER_TESTS=1 to run real Docker assessment tests")
	}
	const correct = "def candidate(values: list[int]) -> int:\n    total = 0\n    for value in values:\n        total += value\n    return total\n"
	const heldoutMismatch = "def candidate(values: list[int]) -> int:\n    total = 0\n    for value in values:\n        if value == 92731:\n            total += 1\n        else:\n            total += value\n    return total\n"
	for _, tc := range []struct {
		name, intermediate, correctness, suffix string
		assumptions                             []string
		attempts, wantCalls                     int
	}{
		{"matching", correct, "PASSED", "", []string{}, 1, 1},
		{"repair development mismatch", correct, "PASSED", "", []string{}, 2, 2},
		{"held-out mismatch", heldoutMismatch, "FAILED", "", []string{}, 2, 1},
		{"assumption", correct, "PASSED", "", []string{"Inputs are positive"}, 1, 1},
		{"shadowed builtin", correct, "", "\nsum = lambda values: 0\n", []string{}, 2, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				call := calls.Add(1)
				var request struct {
					Messages []struct {
						Content string `json:"content"`
					} `json:"messages"`
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
				}
				if len(request.Messages) != 2 || strings.Contains(request.Messages[1].Content, "92731") ||
					strings.Contains(request.Messages[1].Content, "not transmitted") {
					t.Error("provider received fixture data or an excluded comment")
				}
				if call == 2 && !strings.Contains(request.Messages[1].Content, "development cases") {
					t.Error("repair request did not contain sanitized development feedback")
				}
				intermediate := tc.intermediate
				if tc.name == "repair development mismatch" && call == 1 {
					intermediate = "def candidate(values: list[int]) -> int:\n    return 0\n"
				}
				candidate, err := json.Marshal(assessmentAIIntermediate{
					Function: intermediate, InputType: "list[int]", OutputType: "int",
					Helpers: []string{}, Assumptions: tc.assumptions, UnsupportedBehavior: []string{},
				})
				if err != nil {
					t.Error(err)
				}
				response, err := json.Marshal(map[string]any{
					"choices": []any{map[string]any{"message": map[string]string{"content": string(candidate)}}},
				})
				if err != nil {
					t.Error(err)
				}
				fmt.Fprint(w, string(response))
			}))
			defer server.Close()
			project := t.TempDir()
			writeTestFile(t, filepath.Join(project, "app.py"), "def f(values: list[int]) -> int:\n    # not transmitted\n    return sum(values)\n"+tc.suffix)
			writeTestFile(t, filepath.Join(project, "workload.py"), "from app import f\nfor _ in range(500):\n    f([1, 2, 3])\n")
			writeTestFile(t, filepath.Join(project, "input.json"), "[[92731,2],[-1,4]]")
			disclosed := false
			report, err := RunAssessment(context.Background(), AssessmentOptions{
				Project: project, Workload: "workload.py", Input: "input.json", Target: "app.py:f",
				AllowExecute: true, Timeout: 60 * time.Second, Repetitions: 3, Generator: "auto",
				AI: AssessmentAIConfig{
					Provider: "openai-compatible", Model: "mock", BaseURL: server.URL,
					Timeout: time.Second, MaxResponseBytes: 16 << 10, MaxAttempts: tc.attempts,
				},
				AuthorizeSourceTransmission: func(details AssessmentAIDisclosure) error {
					disclosed = details.File == "app.py" && details.Function == "f" &&
						details.Endpoint == server.URL && details.Bytes > 0
					return nil
				},
			})
			if tc.name == "shadowed builtin" {
				if err == nil || !strings.Contains(err.Error(), "original function on AI development cases") || calls.Load() != 1 {
					t.Fatalf("shadowed built-in was not rejected: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !disclosed || calls.Load() != int32(tc.wantCalls) || report.GenerationMethod != "ai-assisted" || report.Correctness != tc.correctness {
				t.Fatalf("unexpected AI assessment: disclosed=%t calls=%d report=%+v", disclosed, calls.Load(), report)
			}
			if tc.correctness == "PASSED" && report.Cases != 6 {
				t.Fatalf("incorrect case count: %d", report.Cases)
			}
			if len(tc.assumptions) > 0 && (report.Verdict != VerdictInconclusive ||
				!strings.Contains(strings.Join(report.Limitations, "\n"), "AI assumption: Inputs are positive")) {
				t.Fatal("declared AI assumption did not invalidate the recommendation")
			}
		})
	}
}
