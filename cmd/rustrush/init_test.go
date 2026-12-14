package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TejasMehra/RustRush/internal/rustrush"
)

func writeInitFile(t *testing.T, root, name, contents string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}

func initFixture(t *testing.T, language string) string {
	t.Helper()
	root := t.TempDir()
	switch language {
	case "go":
		writeInitFile(t, root, "go.mod", "module example.com/project\n\ngo 1.22\n")
		writeInitFile(t, root, "main.go", "package main\nfunc main() {}\n")
	case "python":
		writeInitFile(t, root, "pyproject.toml", "[project]\nname = 'example'\n")
		writeInitFile(t, root, "main.py", "raise RuntimeError('must not execute during init')\n")
	case "nodejs":
		writeInitFile(t, root, "package.json", `{"name":"example"}`)
		writeInitFile(t, root, "index.js", "throw new Error('must not execute during init');\n")
	}
	writeInitFile(t, root, "candidate.rs", "fn main() {}\n")
	writeInitFile(t, root, "input.json", "{}\n")
	return root
}

func nonInteractiveInitOptions() initOptions {
	return initOptions{
		input: "input.json", inputMode: "stdin", comparison: "exact",
		provided: map[string]bool{"input": true},
	}
}

func TestInitGeneratesValidatedProfileWithoutExecution(t *testing.T) {
	for _, test := range []struct {
		language, baseline, run string
	}{
		{"go", ".", "/rr/out/baseline"},
		{"python", "main.py", "python3"},
		{"nodejs", "index.js", "node"},
	} {
		t.Run(test.language, func(t *testing.T) {
			root := initFixture(t, test.language)
			var output bytes.Buffer
			if err := initProject(root, nonInteractiveInitOptions(), strings.NewReader(""), &output, false); err != nil {
				t.Fatal(err)
			}
			profile, err := rustrush.LoadWorkloadProfile(filepath.Join(root, "rustrush.json"))
			if err != nil {
				t.Fatalf("generated profile failed existing validation: %v", err)
			}
			if profile.Options.BaselineLanguage != test.language ||
				profile.Options.Baseline != filepath.Join(root, test.baseline) ||
				profile.Options.Candidate != filepath.Join(root, "candidate.rs") ||
				len(profile.Options.BaselineRun) == 0 || profile.Options.BaselineRun[0] != test.run ||
				profile.Options.AllowExecute {
				t.Fatalf("incorrect profile: %+v", profile)
			}
			if !strings.Contains(output.String(), "rustrush compare --allow-execute") {
				t.Fatalf("missing next command: %s", output.String())
			}
		})
	}
}

func TestInitPromptsAndProtectsExistingConfiguration(t *testing.T) {
	root := initFixture(t, "go")
	var output bytes.Buffer
	responses := "\n\n\ninput.json\n\n\n\n\n\n"
	if err := initProject(root, initOptions{inputMode: "stdin", comparison: "exact"}, strings.NewReader(responses), &output, true); err != nil {
		t.Fatalf("interactive setup: %v, output: %s", err, output.String())
	}
	path := filepath.Join(root, "rustrush.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := initProject(root, nonInteractiveInitOptions(), strings.NewReader(""), &output, false); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("non-interactive overwrite was not refused: %v", err)
	}
	if err := initProject(root, initOptions{}, strings.NewReader("no\n"), &output, true); err == nil || !strings.Contains(err.Error(), "not changed") {
		t.Fatalf("unconfirmed overwrite was not refused: %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("existing configuration changed without confirmation")
	}
	options := nonInteractiveInitOptions()
	options.force = true
	options.comparison = "invalid"
	options.provided["comparison"] = true
	if err := initProject(root, options, strings.NewReader(""), &output, false); err == nil {
		t.Fatal("invalid replacement accepted")
	}
	after, err = os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("invalid replacement changed existing configuration")
	}
	options.comparison = "json"
	if err := initProject(root, options, strings.NewReader(""), &output, false); err != nil {
		t.Fatalf("explicitly confirmed replacement failed: %v", err)
	}
	profile, err := rustrush.LoadWorkloadProfile(path)
	if err != nil || profile.Options.Comparison != "json" {
		t.Fatalf("replacement was not valid: %+v, %v", profile, err)
	}
}

func TestInitCommandTreatsDevNullAsNonInteractive(t *testing.T) {
	root := initFixture(t, "go")
	originalDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(originalDir); err != nil {
			t.Errorf("restore working directory: %v", err)
		}
	})
	input, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	originalInput := os.Stdin
	os.Stdin = input
	t.Cleanup(func() {
		os.Stdin = originalInput
		if err := input.Close(); err != nil {
			t.Errorf("close input: %v", err)
		}
	})
	if err := initProjectCommand([]string{"--input", "input.json"}); err != nil {
		t.Fatalf("non-terminal character device was treated as interactive: %v", err)
	}
}

func TestInitAmbiguousMissingAndInvalidInputs(t *testing.T) {
	t.Run("mixed languages", func(t *testing.T) {
		root := initFixture(t, "go")
		writeInitFile(t, root, "package.json", `{"name":"mixed"}`)
		var output bytes.Buffer
		err := initProject(root, nonInteractiveInitOptions(), strings.NewReader(""), &output, false)
		if err == nil || !strings.Contains(err.Error(), "multiple baseline languages") || !strings.Contains(err.Error(), "--baseline-language") {
			t.Fatalf("ambiguous language was not actionable: %v", err)
		}
	})
	t.Run("ambiguous entrypoints", func(t *testing.T) {
		root := initFixture(t, "python")
		writeInitFile(t, root, "app.py", "pass\n")
		var output bytes.Buffer
		err := initProject(root, nonInteractiveInitOptions(), strings.NewReader(""), &output, false)
		if err == nil || !strings.Contains(err.Error(), "--baseline") {
			t.Fatalf("ambiguous entrypoints accepted: %v", err)
		}
	})
	t.Run("missing candidate", func(t *testing.T) {
		root := initFixture(t, "go")
		if err := os.Remove(filepath.Join(root, "candidate.rs")); err != nil {
			t.Fatal(err)
		}
		var output bytes.Buffer
		err := initProject(root, nonInteractiveInitOptions(), strings.NewReader(""), &output, false)
		if err == nil || !strings.Contains(err.Error(), "--candidate") || !strings.Contains(output.String(), "equivalent Rust implementation") {
			t.Fatalf("missing candidate was not explained: %v, %s", err, output.String())
		}
		if _, err := os.Stat(filepath.Join(root, "rustrush.json")); !os.IsNotExist(err) {
			t.Fatal("setup created a profile without a candidate")
		}
	})
	t.Run("invalid command", func(t *testing.T) {
		root := initFixture(t, "go")
		options := nonInteractiveInitOptions()
		options.baselineRun = "go run ."
		options.provided["baseline-run"] = true
		err := initProject(root, options, strings.NewReader(""), &bytes.Buffer{}, false)
		if err == nil || !strings.Contains(err.Error(), "JSON array") {
			t.Fatalf("invalid command accepted: %v", err)
		}
	})
	t.Run("missing input", func(t *testing.T) {
		root := initFixture(t, "go")
		err := initProject(root, initOptions{}, strings.NewReader(""), &bytes.Buffer{}, false)
		if err == nil || !strings.Contains(err.Error(), "--input") {
			t.Fatalf("missing input was not actionable: %v", err)
		}
	})
	t.Run("file input requires explicit run commands", func(t *testing.T) {
		root := initFixture(t, "go")
		options := nonInteractiveInitOptions()
		options.inputMode = "file"
		options.provided["input-mode"] = true
		var output bytes.Buffer
		err := initProject(root, options, strings.NewReader(""), &output, false)
		if err == nil || !strings.Contains(err.Error(), "--baseline-run") || !strings.Contains(output.String(), "/rr/input/input.json") {
			t.Fatalf("file arguments were guessed or not explained: %v, %s", err, output.String())
		}
	})
}

func TestInitDoesNotTraverseProjectDirectories(t *testing.T) {
	root := initFixture(t, "go")
	if err := os.Symlink("missing", filepath.Join(root, "dependency-link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	err := initProject(root, nonInteractiveInitOptions(), strings.NewReader(""), &bytes.Buffer{}, false)
	if err != nil {
		t.Fatalf("setup should not traverse project contents: %v", err)
	}
	if _, err := rustrush.LoadWorkloadProfile(filepath.Join(root, "rustrush.json")); err == nil {
		t.Fatal("full execution-time snapshot validation must still reject symlinks")
	}
}

func TestCompareDefaultDiscoveryAndExplicitPrecedence(t *testing.T) {
	root := initFixture(t, "go")
	if err := initProject(root, nonInteractiveInitOptions(), strings.NewReader(""), &bytes.Buffer{}, false); err != nil {
		t.Fatal(err)
	}
	validPath := filepath.Join(root, "profile.json")
	valid, err := os.ReadFile(filepath.Join(root, "rustrush.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(validPath, valid, 0o600); err != nil {
		t.Fatal(err)
	}
	original, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(original); err != nil {
			t.Errorf("restore working directory: %v", err)
		}
	})
	t.Setenv("PATH", root)
	if err := compare(nil); err == nil || !strings.Contains(err.Error(), "rustrush compare --allow-execute") {
		t.Fatalf("missing consent did not give next command: %v", err)
	}
	if err := compare([]string{"--allow-execute"}); err == nil || !strings.Contains(err.Error(), "docker CLI is unavailable") {
		t.Fatalf("default profile not loaded before Docker check: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "rustrush.json"), []byte(`{"version":99}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := compare([]string{"--allow-execute"}); err == nil || !strings.Contains(err.Error(), "unsupported config version") {
		t.Fatalf("invalid default profile accepted: %v", err)
	}
	if err := compare([]string{"--config", validPath, "--allow-execute"}); err == nil || !strings.Contains(err.Error(), "docker CLI is unavailable") {
		t.Fatalf("explicit profile did not take precedence: %v", err)
	}
	if err := os.Remove(filepath.Join(root, "rustrush.json")); err != nil {
		t.Fatal(err)
	}
	if err := compare(nil); err == nil || !strings.Contains(err.Error(), "rustrush init") {
		t.Fatalf("missing default config was not actionable: %v", err)
	}
}

func TestCompareSavedReportsStillWorks(t *testing.T) {
	path := filepath.Join("..", "..", "internal", "rustrush", "testdata", "report-v1.0-complete.json")
	if err := compare([]string{path, path}); err != nil {
		t.Fatalf("saved-report comparison failed: %v", err)
	}
}

func TestCompareFailureGuidance(t *testing.T) {
	baseline := cliMeasurement("Go baseline", baselineDurations)
	candidate := cliMeasurement("Rust candidate", baselineDurations)
	for _, test := range []struct {
		name, correctness, status, message string
	}{
		{"mismatch", "FAILED", "correctness_failed", "outputs did not match"},
		{"timeout", "NOT_RUN", "timed_out", `"timeout": "90s"`},
		{"build failure", "NOT_RUN", "build_failed", "inspect the build or execution errors"},
	} {
		t.Run(test.name, func(t *testing.T) {
			failed := candidate
			failed.Status = test.status
			report := cliReport(test.correctness, rustrush.VerdictInconclusive, baseline, failed)
			if err := finishWorkloadComparison(report, t.TempDir(), false); err == nil || !strings.Contains(err.Error(), test.message) {
				t.Fatalf("missing actionable error: %v", err)
			}
		})
	}
}
