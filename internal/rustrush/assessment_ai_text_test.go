package rustrush

import (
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

func TestAssessmentAITextRealDocker(t *testing.T) {
	if os.Getenv("RUSTRUSH_ASSESS_DOCKER_TESTS") != "1" {
		t.Skip("set RUSTRUSH_ASSESS_DOCKER_TESTS=1 to run real Docker assessment tests")
	}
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
		if len(request.Messages) != 2 || !strings.Contains(request.Messages[0].Content, `"str"`) ||
			strings.Contains(request.Messages[1].Content, "private") ||
			strings.Contains(request.Messages[1].Content, "fixture-secret") {
			t.Errorf("text request included excluded content or wrong contract: %+v", request)
		}
		if call == 2 && !strings.Contains(request.Messages[1].Content, "development cases") {
			t.Error("repair request did not contain generic mismatch feedback")
		}
		method := "strip"
		if call == 1 {
			method = "lstrip"
		}
		candidate, err := json.Marshal(assessmentAIIntermediate{
			Function:  "def candidate(text: str) -> str:\n    return text." + method + "()\n",
			InputType: "str", OutputType: "str", Helpers: []string{},
			Assumptions: []string{}, UnsupportedBehavior: []string{},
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
	writeTestFile(t, filepath.Join(project, "app.py"), "def normalize(text: 'private annotation') -> str:\n    \"\"\"private documentation\"\"\"\n    # private comment\n    return text.strip()\n")
	writeTestFile(t, filepath.Join(project, "workload.py"), "from app import normalize\nfor _ in range(500):\n    normalize(' value ')\n")
	writeTestFile(t, filepath.Join(project, "input.json"), `[" fixture-secret ","\u2003snow\u00a0"]`)
	options := AssessmentOptions{
		Project: project, Workload: "workload.py", Input: "input.json", Target: "app.py:normalize",
		AllowExecute: true, Timeout: 120 * time.Second, Repetitions: 3, Generator: "ai",
		AI: AssessmentAIConfig{
			Provider: "openai-compatible", Model: "mock", BaseURL: server.URL,
			Timeout: 5 * time.Second, MaxResponseBytes: 16 << 10, MaxAttempts: 2,
		},
		AuthorizeSourceTransmission: func(AssessmentAIDisclosure) error { return nil },
	}
	report, err := RunAssessment(context.Background(), options)
	if err != nil || calls.Load() != 2 || report.GenerationMethod != "ai-assisted" ||
		report.Correctness != "PASSED" || report.Cases != 6 {
		t.Fatalf("AI text assessment failed: calls=%d, %v, %+v", calls.Load(), err, report)
	}
	options.AuthorizeSourceTransmission = func(AssessmentAIDisclosure) error { return fmt.Errorf("source transmission denied") }
	if _, err := RunAssessment(context.Background(), options); err == nil || !strings.Contains(err.Error(), "source transmission denied") || calls.Load() != 2 {
		t.Fatalf("text source sent without consent: calls=%d, %v", calls.Load(), err)
	}
	options.Generator = "auto"
	report, err = RunAssessment(context.Background(), options)
	if err != nil || report.GenerationMethod != "deterministic" || report.Correctness != "PASSED" || calls.Load() != 2 {
		t.Fatalf("automatic mode unnecessarily used AI: calls=%d, %v, %+v", calls.Load(), err, report)
	}
	writeTestFile(t, filepath.Join(project, "app.py"), "def normalize(text):\n    return text.strip('private characters')\n")
	options.Generator = "ai"
	disclosed := false
	options.AuthorizeSourceTransmission = func(AssessmentAIDisclosure) error {
		disclosed = true
		return nil
	}
	report, err = RunAssessment(context.Background(), options)
	if err != nil || disclosed || calls.Load() != 2 || report.Correctness == "PASSED" ||
		!strings.Contains(strings.Join(report.Skipped, " "), "literal character sets") {
		t.Fatalf("literal character set was not rejected before disclosure: calls=%d, disclosed=%v, %v, %+v", calls.Load(), disclosed, err, report)
	}
}
