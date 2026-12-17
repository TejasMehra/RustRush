package rustrush

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAssessmentAICrossLanguageDocker(t *testing.T) {
	if os.Getenv("RUSTRUSH_ASSESS_DOCKER_TESTS") != "1" {
		t.Skip("set RUSTRUSH_ASSESS_DOCKER_TESTS=1 to run real Docker assessment tests")
	}
	for _, tc := range []struct {
		language, path, name, source string
	}{
		{"go", "calc/total.go", "Total", "package calc\nfunc Total(values []int64) (total int64) { for _, v := range values { total += v }; return }\n"},
		{"javascript", "calc/total.js", "total", "function total(values) { let total = 0; for (const v of values) { total += v; } return total; }\nmodule.exports = { total };\n"},
		{"typescript", "calc/total.ts", "total", "export function total(values: number[]): number { let total = 0; for (const v of values) { total += v; } return total; }\n"},
	} {
		for _, scenario := range []string{"matching", "held-out-mismatch", "repair"} {
			if scenario == "repair" && tc.language != "javascript" {
				continue
			}
			name := tc.language
			if scenario != "matching" {
				name += "/" + scenario
			}
			t.Run(name, func(t *testing.T) {
				project := t.TempDir()
				if tc.language == "go" {
					writeTestFile(t, filepath.Join(project, "go.mod"), "module example.com/assessment\n\ngo 1.22\n")
				}
				writeTestFile(t, filepath.Join(project, tc.path), tc.source)
				writeTestFile(t, filepath.Join(project, "input.json"), "[[92731,2],[-1,4]]")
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
						return
					}
					if len(request.Messages) != 2 || strings.Contains(request.Messages[1].Content, "92731") ||
						!strings.Contains(request.Messages[1].Content, `"language":"`+tc.language+`"`) {
						t.Error("provider request did not preserve source/fixture boundary")
					}
					if scenario == "repair" && call == 2 &&
						!strings.Contains(request.Messages[1].Content, "development cases") {
						t.Error("repair request did not include development feedback")
					}
					body := "total += v"
					if scenario == "held-out-mismatch" {
						body = "if v == 92731:\n            total += 1\n        else:\n            total += v"
					}
					if scenario == "repair" && call == 1 {
						body = "total += 0"
					}
					candidate := assessmentAIIntermediate{
						Function:  "def candidate(values: list[int]) -> int:\n    total = 0\n    for v in values:\n        " + body + "\n    return total\n",
						InputType: "list[int]", OutputType: "int", Helpers: []string{},
						Assumptions: []string{}, UnsupportedBehavior: []string{},
					}
					content, err := json.Marshal(candidate)
					if err != nil {
						t.Error(err)
						return
					}
					if err := json.NewEncoder(w).Encode(map[string]any{
						"choices": []any{map[string]any{"message": map[string]string{"content": string(content)}}},
					}); err != nil {
						t.Error(err)
					}
				}))
				defer server.Close()
				disclosed := false
				report, err := RunAssessment(context.Background(), AssessmentOptions{
					Project: project, Workload: tc.path, Input: "input.json", Target: tc.path + ":" + tc.name,
					AllowExecute: true, Timeout: 120 * time.Second, Repetitions: 3, Generator: "ai",
					AI: AssessmentAIConfig{
						Provider: "openai-compatible", Model: "mock", BaseURL: server.URL,
						Timeout: 5 * time.Second, MaxResponseBytes: 16 << 10, MaxAttempts: 2,
					},
					AuthorizeSourceTransmission: func(details AssessmentAIDisclosure) error {
						disclosed = details.File == tc.path && details.Function == tc.name && details.Bytes > 0
						return nil
					},
				})
				if err != nil {
					t.Fatal(err)
				}
				want := "PASSED"
				if scenario == "held-out-mismatch" {
					want = "FAILED"
				}
				wantCalls := int32(1)
				if scenario == "repair" {
					wantCalls = 2
				}
				if !disclosed || calls.Load() != wantCalls || report.Correctness != want ||
					report.GenerationMethod != "ai-assisted" || scenario != "held-out-mismatch" && report.Cases != 6 {
					t.Fatalf("disclosed=%v calls=%d correctness=%s cases=%d method=%s skipped=%v reason=%s",
						disclosed, calls.Load(), report.Correctness, report.Cases, report.GenerationMethod, report.Skipped, report.Reason)
				}
				if scenario == "held-out-mismatch" && report.Verdict != VerdictInconclusive {
					t.Fatalf("held-out mismatch produced verdict %s", report.Verdict)
				}
			})
		}
	}
}
