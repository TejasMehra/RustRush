package rustrush

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrationAnalysisMixedNestedAndDeterministic(t *testing.T) {
	root := t.TempDir()
	for name, contents := range map[string]string{
		"api/requirements.txt":       "fastapi>=0.1\n",
		"api/pyproject.toml":         "[project]\ndependencies = [\"flask>=2\"]\n",
		"api/app.py":                 "for item in items:\n    process(item)\nrequests.get(url)\n",
		"web/package.json":           `{"dependencies":{"express":"1"},"description":"fastify"}`,
		"web/server.js":              "const value = JSON.parse(input);\n",
		"worker/go.mod":              "module worker\nrequire github.com/gin-gonic/gin v1.0.0\n",
		"worker/main.go":             "package main\nfunc f() { for range []int{1} {} }\n",
		"other/requirements.txt":     "# flask\nnotdjango\n",
		"other/package.json":         "{invalid",
		"node_modules/pkg/hidden.py": "while True: pass\n",
		"secret_token.py":            "while True: pass\n",
	} {
		writeTestFile(t, filepath.Join(root, filepath.FromSlash(name)), contents)
	}

	first, err := Analyze(root)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Analyze(root)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(first)
	b, _ := json.Marshal(second)
	if string(a) != string(b) {
		t.Fatal("analysis is not deterministic")
	}
	output := string(a)
	for _, expected := range []string{"fastapi", "express", "flask", "invalid_manifest", "api/app.py:1", "api/app.py:3", "worker/main.go:2", "network_hypothesis", `"schema_version":"1.0"`} {
		if !strings.Contains(output, expected) {
			t.Errorf("missing %q in %s", expected, output)
		}
	}
	for _, excluded := range []string{"fastify", "notdjango", "hidden.py", "secret_token", "process(item)"} {
		if strings.Contains(output, excluded) {
			t.Errorf("unexpected %q in %s", excluded, output)
		}
	}
}

func TestMigrationAnalysisBoundsAndSymlinks(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	writeTestFile(t, filepath.Join(outside, "outside.py"), "while True: pass\n")
	symlinkErr := os.Symlink(outside, filepath.Join(root, "external"))
	if symlinkErr != nil {
		t.Logf("symlink check unavailable: %v", symlinkErr)
	}

	writeTestFile(t, filepath.Join(root, "large.py"), strings.Repeat("x", maxSourceFileBytes+1))
	writeTestFile(t, filepath.Join(root, "binary.py"), "for\x00while")
	path := root
	for i := 0; i < maxScanDepth+1; i++ {
		path = filepath.Join(path, "nested")
	}
	writeTestFile(t, filepath.Join(path, "deep.py"), "for x in y: pass\n")
	result, err := Analyze(root)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Truncated || result.FilesInspected != 0 || len(result.Findings) != 0 {
		t.Fatalf("unexpected bounded scan result: %+v", result)
	}
	if symlinkErr == nil {
		if _, err := Analyze(filepath.Join(root, "external")); err == nil {
			t.Fatal("symlink root must be rejected")
		}
	}
}
