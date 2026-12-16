package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAssessAICLIWithMockProvider(t *testing.T) {
	if os.Getenv("RUSTRUSH_ASSESS_DOCKER_TESTS") != "1" {
		t.Skip("set RUSTRUSH_ASSESS_DOCKER_TESTS=1 to run real Docker assessment tests")
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		content, err := json.Marshal(map[string]any{
			"function":   "def candidate(values: list[int]) -> int:\n    total = 0\n    for value in values:\n        total += value\n    return total\n",
			"input_type": "list[int]", "output_type": "int", "helpers": []string{},
			"assumptions": []string{}, "unsupported_behavior": []string{},
		})
		if err != nil {
			t.Error(err)
		}
		response, err := json.Marshal(map[string]any{
			"choices": []any{map[string]any{"message": map[string]string{"content": string(content)}}},
		})
		if err != nil {
			t.Error(err)
		}
		fmt.Fprint(w, string(response))
	}))
	defer server.Close()
	project, output := t.TempDir(), filepath.Join(t.TempDir(), "report")
	for path, content := range map[string]string{
		"app.py":      "def f(values: list[int]) -> int:\n    return sum(values)\n",
		"workload.py": "from app import f\nfor _ in range(500):\n    f([1, 2, 3])\n",
		"input.json":  "[[1,2],[-1,4]]",
	} {
		if err := os.WriteFile(filepath.Join(project, path), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	binary := filepath.Join(t.TempDir(), "rustrush")
	if output, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build CLI: %v: %s", err, output)
	}
	args := []string{"assess", project, "--workload", "workload.py", "--function", "app.py:f",
		"--input", "input.json", "--generator", "auto", "--ai-provider", "openai-compatible",
		"--ai-model", "mock", "--ai-base-url", server.URL, "--out", output, "--allow-execute"}
	denied, err := exec.Command(binary, args...).CombinedOutput()
	if err == nil || !strings.Contains(string(denied), "source transmission was not authorized") || calls.Load() != 0 {
		t.Fatalf("consent was bypassed: %v, %s", err, denied)
	}
	args = append(args, "--allow-source-transmission")
	result, err := exec.Command(binary, args...).CombinedOutput()
	if err != nil || calls.Load() != 1 ||
		!strings.Contains(string(result), "AI source transmission: provider openai-compatible") ||
		!strings.Contains(string(result), "Generation method: ai-assisted") ||
		!strings.Contains(string(result), "Correctness: PASSED (6 cases)") {
		t.Fatalf("AI CLI assessment failed: %v, %s", err, result)
	}
}
