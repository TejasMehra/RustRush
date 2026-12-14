package rustrush

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWorkloadProfileValidation(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "baseline", "sub", "main"), "baseline")
	writeTestFile(t, filepath.Join(root, "candidate", "main"), "candidate")
	writeTestFile(t, filepath.Join(root, "input.json"), "{}")
	valid := `{"version":1,"baseline_language":"go","baseline":{"path":"baseline","workdir":"baseline/sub","run":["app"]},"candidate":{"path":"candidate","run":["app"]},"input":"input.json"}`
	configPath := filepath.Join(root, "profile.json")
	load := func(contents string) (WorkloadProfile, error) {
		t.Helper()
		if err := os.WriteFile(configPath, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
		return LoadWorkloadProfile(configPath)
	}
	for _, language := range []string{"go", "python", "nodejs"} {
		profile, err := load(strings.Replace(valid, `"go"`, `"`+language+`"`, 1))
		if err != nil {
			t.Fatalf("%s: %v", language, err)
		}
		if profile.Options.Baseline != filepath.Join(root, "baseline") || profile.Options.Input != filepath.Join(root, "input.json") || profile.Options.BaselineWorkdir != "sub" || profile.Output != filepath.Join(root, "results") || profile.Options.AllowExecute || profile.Options.Timeout != 30*time.Second {
			t.Fatalf("incorrect effective profile: %+v", profile)
		}
	}
	tests := []struct{ name, value string }{
		{"version", strings.Replace(valid, `"version":1`, `"version":2`, 1)},
		{"missing language", strings.Replace(valid, `"baseline_language":"go",`, "", 1)},
		{"language", strings.Replace(valid, `"go"`, `"ruby"`, 1)},
		{"missing path", strings.Replace(valid, `"path":"baseline",`, "", 1)},
		{"missing input", strings.Replace(valid, `,"input":"input.json"`, "", 1)},
		{"missing run", strings.Replace(valid, `,"run":["app"]`, "", 1)},
		{"empty run", strings.Replace(valid, `["app"]`, `[]`, 1)},
		{"empty build", strings.Replace(valid, `"workdir":"baseline/sub"`, `"build":[]`, 1)},
		{"invalid argv", strings.Replace(valid, `["app"]`, `["app",5]`, 1)},
		{"null", strings.Replace(valid, `["app"]`, `null`, 1)},
		{"image", strings.Replace(valid, `"workdir":"baseline/sub"`, `"image":"bad image"`, 1)},
		{"workdir escape", strings.Replace(valid, `"baseline/sub"`, `"candidate"`, 1)},
		{"missing workdir", strings.Replace(valid, `"baseline/sub"`, `"baseline/missing"`, 1)},
		{"unknown", strings.Replace(valid, `"version":1`, `"version":1,"unexpected":true`, 1)},
		{"case-sensitive field", strings.Replace(valid, `"version":1`, `"Version":1`, 1)},
		{"case-sensitive nested field", strings.Replace(valid, `"path":"baseline"`, `"Path":"baseline"`, 1)},
		{"duplicate", strings.Replace(valid, `"version":1`, `"version":1,"version":1`, 1)},
		{"timeout", strings.Replace(valid, `"version":1`, `"version":1,"timeout":"0s"`, 1)},
		{"empty timeout", strings.Replace(valid, `"version":1`, `"version":1,"timeout":""`, 1)},
		{"repetitions", strings.Replace(valid, `"version":1`, `"version":1,"repetitions":2`, 1)},
		{"input mode", strings.Replace(valid, `"version":1`, `"version":1,"input_mode":"shell"`, 1)},
		{"comparison", strings.Replace(valid, `"version":1`, `"version":1,"comparison":"ignore"`, 1)},
		{"output is file", strings.Replace(valid, `"version":1`, `"version":1,"output":"input.json"`, 1)},
		{"extra JSON", valid + `{}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := load(test.value); err == nil {
				t.Fatal("invalid configuration accepted")
			}
		})
	}
}

func TestExampleWorkloadProfile(t *testing.T) {
	profile, err := LoadWorkloadProfile(filepath.Join("..", "..", "examples", "backend-workload-profile.json"))
	if err != nil {
		t.Fatal(err)
	}
	if profile.Options.BaselineLanguage != "go" || profile.Options.InputMode != "file" {
		t.Fatalf("unexpected example: %+v", profile)
	}
	if _, err := json.Marshal(profile.Options); err != nil {
		t.Fatal(err)
	}
}
