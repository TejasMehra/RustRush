package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/TejasMehra/RustRush/internal/rustrush"
)

func httpInitTestOptions() httpInitOptions {
	return httpInitOptions{
		baselinePort: "8080", candidatePort: "8081", baselineReady: "/", candidateReady: "/",
		method: "GET", path: "/", headers: "{}", expectedStatus: "200", comparison: "exact",
		requiredHeaders: "{}", warmup: "2s", duration: "10s", repetitions: "3",
		concurrency: "[1]", startupTimeout: "30s", requestTimeout: "5s", cpus: "1",
		memory: "512m", output: "results",
		provided: map[string]bool{"baseline-port": true, "candidate-port": true, "baseline-readiness-path": true, "candidate-readiness-path": true, "path": true},
	}
}

func TestHTTPInitNonInteractiveAndOverwrite(t *testing.T) {
	root := initFixture(t, "python")
	o := httpInitTestOptions()
	var out bytes.Buffer
	if err := initHTTPProject(root, o, strings.NewReader(""), &out, false); err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(root, rustrush.HTTPConfigFilename)
	p, err := rustrush.LoadHTTPProfile(filename)
	if err != nil {
		t.Fatal(err)
	}
	if p.BaselineLanguage != "python" || p.Baseline.Port != 8080 || p.Candidate.Port != 8081 || p.Baseline.Run[0] != "python3" {
		t.Fatal("incorrect generated profile")
	}
	before, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	if err := initHTTPProject(root, o, strings.NewReader(""), &out, false); err == nil {
		t.Fatal("unconfirmed overwrite succeeded")
	}
	o.force, o.comparison = true, "bad"
	if err := initHTTPProject(root, o, strings.NewReader(""), &out, false); err == nil {
		t.Fatal("invalid replacement succeeded")
	}
	after, err := os.ReadFile(filename)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("original configuration changed")
	}
	o.comparison = "json"
	if err := initHTTPProject(root, o, strings.NewReader(""), &out, false); err != nil {
		t.Fatal(err)
	}
	p, err = rustrush.LoadHTTPProfile(filename)
	if err != nil || p.Request.Comparison != "json" {
		t.Fatalf("replacement failed: %v", err)
	}
}

func TestHTTPInitRequiresAmbiguousChoicesAndCommands(t *testing.T) {
	root := initFixture(t, "python")
	writeInitFile(t, root, "index.js", "throw Error('not executed')")
	o := httpInitTestOptions()
	var out bytes.Buffer
	if err := initHTTPProject(root, o, strings.NewReader(""), &out, false); err == nil || !strings.Contains(err.Error(), "--baseline-language") {
		t.Fatalf("missing choice: %v", err)
	}
	o.language, o.provided["baseline-language"] = "python", true
	o.baseline, o.provided["baseline"] = ".", true
	if err := initHTTPProject(root, o, strings.NewReader(""), &out, false); err == nil || !strings.Contains(err.Error(), "--baseline-run") {
		t.Fatalf("missing command: %v", err)
	}
	o.baselineRun, o.provided["baseline-run"] = `["python3","main.py"]`, true
	o.baselinePort = "bad"
	if err := initHTTPProject(root, o, strings.NewReader(""), &out, false); err == nil {
		t.Fatal("invalid port accepted")
	}
	if _, err := os.Stat(filepath.Join(root, rustrush.HTTPConfigFilename)); !os.IsNotExist(err) {
		t.Fatal("invalid setup created a configuration")
	}
}

func TestHTTPInitHelp(t *testing.T) {
	if err := httpInit([]string{"--help"}); err != nil {
		t.Fatal(err)
	}
}

func TestHTTPInitInteractiveConfirmationAndSecrets(t *testing.T) {
	root := initFixture(t, "python")
	o := httpInitTestOptions()
	o.headers = `{"Authorization":"Bearer secret-value"}`
	var out bytes.Buffer
	if err := initHTTPProject(root, o, strings.NewReader(""), &out, false); err != nil {
		t.Fatal(err)
	}

	file := filepath.Join(root, rustrush.HTTPConfigFilename)
	info, err := os.Stat(file)
	if err != nil {
		t.Fatalf("stat configuration: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatal("incorrect configuration permissions")
	}
	if strings.Contains(out.String(), "secret-value") {
		t.Fatal("secret printed during setup")
	}
	if err := initHTTPProject(root, o, strings.NewReader("no\n"), &out, true); err == nil {
		t.Fatal("unconfirmed replacement succeeded")
	}
	o.provided["baseline-language"], o.language = true, "python"
	o.provided["baseline"], o.baseline = true, "main.py"
	o.provided["candidate"], o.candidate = true, "candidate.rs"
	o.provided["baseline-run"], o.baselineRun = true, `["python3","main.py"]`
	o.provided["baseline-build"], o.baselineBuild = true, ""
	o.provided["candidate-run"], o.candidateRun = true, `["/rr/out/candidate"]`
	o.provided["candidate-build"], o.candidateBuild = true, `["rustc","candidate.rs","-o","/rr/out/candidate"]`
	for _, name := range []string{"method", "body-file", "expected-status", "comparison"} {
		o.provided[name] = true
	}
	if err := initHTTPProject(root, o, strings.NewReader("yes\n"), &out, true); err != nil {
		t.Fatalf("confirmed replacement: %v", err)
	}
}

func TestHTTPInitFlags(t *testing.T) {
	root := initFixture(t, "python")
	writeInitFile(t, root, "body.json", "{}")
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(old); err != nil {
			t.Error(err)
		}
	})
	args := []string{
		"--baseline-port", "8080", "--candidate-port", "8080",
		"--baseline-readiness-path", "/ready", "--candidate-readiness-path", "/ready",
		"--path", "/api", "--baseline-run", `["python3","main.py"]`,
		"--method", "POST", "--body-file", "body.json", "--expected-status", "201", "--comparison", "json",
		"--generator-cpus", "2", "--generator-memory", "1g",
	}
	if err := httpInit(append(args, "--baseline-build", "[]")); err == nil {
		t.Fatal("empty explicit build command accepted")
	}
	if err := httpInit(args); err != nil {
		t.Fatal(err)
	}
	p, err := rustrush.LoadHTTPProfile(filepath.Join(root, rustrush.HTTPConfigFilename))
	if err != nil || p.Request.Path != "/api" || p.Request.Method != "POST" || p.Request.BodyFile != filepath.Join(root, "body.json") || p.Request.ExpectedStatus != 201 || p.Request.Comparison != "json" || p.GeneratorCPUs != "2" || p.GeneratorMemory != "1g" {
		t.Fatalf("generated configuration failed validation: %v", err)
	}
}

func TestHTTPInitInteractiveRequestConfiguration(t *testing.T) {
	root := initFixture(t, "python")
	writeInitFile(t, root, "body.json", `{"value":1}`)
	o := httpInitTestOptions()
	o.provided["baseline-language"], o.language = true, "python"
	o.provided["baseline"], o.baseline = true, "main.py"
	o.provided["candidate"], o.candidate = true, "candidate.rs"
	o.provided["baseline-run"], o.baselineRun = true, `["python3","main.py"]`
	o.provided["baseline-build"], o.baselineBuild = true, ""
	o.provided["candidate-run"], o.candidateRun = true, `["/rr/out/candidate"]`
	o.provided["candidate-build"], o.candidateBuild = true, `["rustc","candidate.rs","-o","/rr/out/candidate"]`
	var out bytes.Buffer
	if err := initHTTPProject(root, o, strings.NewReader("POST\nbody.json\n201\njson\n"), &out, true); err != nil {
		t.Fatal(err)
	}
	p, err := rustrush.LoadHTTPProfile(filepath.Join(root, rustrush.HTTPConfigFilename))
	if err != nil {
		t.Fatal(err)
	}
	if p.Request.Method != "POST" || p.Request.BodyFile != filepath.Join(root, "body.json") || p.Request.ExpectedStatus != 201 || p.Request.Comparison != "json" {
		t.Fatal("interactive request choices were not saved")
	}
	for _, prompt := range []string{"Request method", "Request body file", "Expected response status", "Response comparison"} {
		if !strings.Contains(out.String(), prompt) {
			t.Fatalf("missing prompt %s", prompt)
		}
	}
}

func TestHTTPInitExplainsMissingRustCandidate(t *testing.T) {
	root := initFixture(t, "python")
	if err := os.Remove(filepath.Join(root, "candidate.rs")); err != nil {
		t.Fatal(err)
	}
	o := httpInitTestOptions()
	var out bytes.Buffer
	err := initHTTPProject(root, o, strings.NewReader(""), &out, false)
	if err == nil || !strings.Contains(err.Error(), "--candidate") || !strings.Contains(out.String(), "equivalent Rust implementation is required") {
		t.Fatalf("missing candidate guidance: %v, output: %s", err, out.String())
	}
}
