package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/TejasMehra/RustRush/internal/rustrush"
	"golang.org/x/term"
)

type httpInitOptions struct {
	language, baseline, candidate, baselineImage, candidateImage                                     string
	baselineBuild, baselineRun, candidateBuild, candidateRun                                         string
	baselinePort, candidatePort, baselineReady, candidateReady                                       string
	method, path, headers, bodyFile, expectedStatus, comparison, requiredHeaders                     string
	warmup, duration, repetitions, concurrency, startupTimeout, requestTimeout, cpus, memory, output string
	generatorCPUs, generatorMemory                                                                   string
	force                                                                                            bool
	provided                                                                                         map[string]bool
}

// httpInit creates a profile only; it never runs project commands.
func httpInit(args []string) error {
	var o httpInitOptions
	f := flag.NewFlagSet("http init", flag.ContinueOnError)
	f.SetOutput(os.Stderr)
	f.Usage = func() {
		fmt.Fprintln(f.Output(), "Create rustrush.http.json without executing project code. Commands and headers are JSON.")
		f.PrintDefaults()
	}
	for _, v := range []struct {
		p               *string
		name, def, help string
	}{
		{&o.language, "baseline-language", "", "baseline language: go, python, nodejs"},
		{&o.baseline, "baseline", "", "baseline project path"},
		{&o.candidate, "candidate", "", "Rust project path"},
		{&o.baselineImage, "baseline-image", "", "baseline container image"},
		{&o.candidateImage, "candidate-image", "", "candidate container image"},
		{&o.baselineBuild, "baseline-build", "", "baseline build argv as JSON array"},
		{&o.baselineRun, "baseline-run", "", "baseline run argv as JSON array"},
		{&o.candidateBuild, "candidate-build", "", "candidate build argv as JSON array"},
		{&o.candidateRun, "candidate-run", "", "candidate run argv as JSON array"},
		{&o.baselinePort, "baseline-port", "", "baseline application port"},
		{&o.candidatePort, "candidate-port", "", "candidate application port"},
		{&o.baselineReady, "baseline-readiness-path", "", "baseline readiness path"},
		{&o.candidateReady, "candidate-readiness-path", "", "candidate readiness path"},
		{&o.method, "method", "GET", "request method"},
		{&o.path, "path", "", "request path and optional query"},
		{&o.headers, "headers", "{}", "request headers as JSON object (may contain secrets)"},
		{&o.bodyFile, "body-file", "", "request body file"},
		{&o.expectedStatus, "expected-status", "200", "expected response status"},
		{&o.comparison, "comparison", "exact", "response comparison: exact or json"},
		{&o.requiredHeaders, "required-headers", "{}", "required response headers as JSON object"},
		{&o.warmup, "warmup", "2s", "warmup duration"},
		{&o.duration, "duration", "10s", "measurement duration"},
		{&o.repetitions, "repetitions", "3", "number of repetitions"},
		{&o.concurrency, "concurrency", "[1]", "concurrency levels as JSON array"},
		{&o.startupTimeout, "startup-timeout", "30s", "startup timeout"},
		{&o.requestTimeout, "request-timeout", "5s", "request timeout"},
		{&o.cpus, "cpus", "1", "container CPU limit"},
		{&o.memory, "memory", "512m", "container memory limit"},
		{&o.generatorCPUs, "generator-cpus", "", "load generator CPU limit (defaults to --cpus)"},
		{&o.generatorMemory, "generator-memory", "", "load generator memory limit (defaults to --memory)"},
		{&o.output, "output", "results", "report output directory"},
	} {
		f.StringVar(v.p, v.name, v.def, v.help)
	}
	f.BoolVar(&o.force, "force", false, "replace an existing configuration")
	help, err := parseFlags(f, args)
	if err != nil || help {
		return err
	}
	if f.NArg() != 0 {
		return errors.New("http init does not accept positional arguments")
	}
	o.provided = map[string]bool{}
	f.Visit(func(v *flag.Flag) { o.provided[v.Name] = true })
	return initHTTPProject(".", o, os.Stdin, os.Stdout, term.IsTerminal(int(os.Stdin.Fd())))
}

func initHTTPProject(root string, o httpInitOptions, in io.Reader, out io.Writer, interactive bool) (err error) {
	if o.provided["generator-cpus"] && o.generatorCPUs == "" {
		return errors.New("--generator-cpus must not be empty")
	}
	if o.provided["generator-memory"] && o.generatorMemory == "" {
		return errors.New("--generator-memory must not be empty")
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return fmt.Errorf("resolve project directory: %w", err)
	}
	detection, err := rustrush.DetectQuickstartProject(root)
	if err != nil {
		return fmt.Errorf("inspect project: %w", err)
	}
	configPath := filepath.Join(root, rustrush.HTTPConfigFilename)
	existing, err := os.Lstat(configPath)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("inspect configuration: %w", err)
	}
	if existing != nil && !existing.Mode().IsRegular() {
		return errors.New("existing HTTP configuration is not a regular file; refusing replacement")
	}
	reader := bufio.NewReader(in)
	ask := func(label, flagName, current, fallback string, required bool) (string, error) {
		if o.provided[flagName] {
			if required && strings.TrimSpace(current) == "" {
				return "", fmt.Errorf("--%s must not be empty", flagName)
			}
			return current, nil
		}
		if !interactive {
			if fallback == "" && required {
				return "", fmt.Errorf("non-interactive HTTP setup needs --%s", flagName)
			}
			return fallback, nil
		}
		if fallback != "" {
			label += " [" + fallback + "]"
		}
		if _, err := fmt.Fprint(out, label+": "); err != nil {
			return "", err
		}
		line, readErr := reader.ReadString('\n')
		if readErr != nil && !(errors.Is(readErr, io.EOF) && len(line) > 0) {
			return "", fmt.Errorf("read %s: %w", flagName, readErr)
		}
		value := strings.TrimSpace(line)
		if value == "" {
			value = fallback
		}
		if required && value == "" {
			return "", fmt.Errorf("--%s is required", flagName)
		}
		return value, nil
	}
	if existing != nil && !o.force {
		if !interactive {
			return errors.New("rustrush.http.json already exists; use --force to replace it")
		}
		answer, err := ask("Replace existing rustrush.http.json? Type yes", "confirm", "", "", false)
		if err != nil {
			return err
		}
		if !strings.EqualFold(answer, "yes") {
			return errors.New("existing HTTP configuration was not changed")
		}
	}
	if _, err := fmt.Fprintln(out, "Setup does not execute programs. Review commands and keep configuration credentials private."); err != nil {
		return err
	}
	defaultLanguage := ""
	if len(detection.BaselineLanguages) == 1 {
		defaultLanguage = detection.BaselineLanguages[0]
	}
	language, err := ask("Baseline language", "baseline-language", o.language, defaultLanguage, true)
	if err != nil {
		return err
	}
	baseDefault := ""
	switch language {
	case "go":
		if len(detection.GoEntrypoints) == 1 && detection.GoEntrypoints[0] == "." {
			baseDefault = "."
		}
	case "python":
		if len(detection.PythonEntrypoints) == 1 {
			baseDefault = detection.PythonEntrypoints[0]
		}
	case "nodejs":
		if len(detection.NodeEntrypoints) == 1 {
			baseDefault = detection.NodeEntrypoints[0]
		}
	}
	baseline, err := ask("Baseline project path", "baseline", o.baseline, baseDefault, true)
	if err != nil {
		return err
	}
	candidateDefault := ""
	if len(detection.RustCandidates) == 1 {
		candidateDefault = detection.RustCandidates[0]
	}
	if len(detection.RustCandidates) == 0 && !o.provided["candidate"] {
		if _, err := fmt.Fprintln(out, "An equivalent Rust implementation is required; RustRush does not generate or translate one."); err != nil {
			return err
		}
	}
	candidate, err := ask("Equivalent Rust project path", "candidate", o.candidate, candidateDefault, true)
	if err != nil {
		return err
	}
	baseBuildDefault, baseRunDefault := "", ""
	if baseline == baseDefault && baseDefault != "" {
		switch language {
		case "go":
			baseBuildDefault, baseRunDefault = `["go","build","-o","/rr/out/baseline","."]`, `["/rr/out/baseline"]`
		case "python", "nodejs":
			exe := "python3"
			if language == "nodejs" {
				exe = "node"
			}
			b, _ := json.Marshal([]string{exe, filepath.Base(baseline)})
			baseRunDefault = string(b)
		}
	}
	candidateBuildDefault, candidateRunDefault := "", ""
	if candidate == candidateDefault && strings.EqualFold(filepath.Ext(candidate), ".rs") {
		b, _ := json.Marshal([]string{"rustc", "--edition=2021", "-C", "opt-level=3", filepath.Base(candidate), "-o", "/rr/out/candidate"})
		candidateBuildDefault, candidateRunDefault = string(b), `["/rr/out/candidate"]`
	}
	baseBuild, err := ask("Baseline build argv (JSON, blank for none)", "baseline-build", o.baselineBuild, baseBuildDefault, false)
	if err != nil {
		return err
	}
	baseRun, err := ask("Baseline run argv (JSON)", "baseline-run", o.baselineRun, baseRunDefault, true)
	if err != nil {
		return err
	}
	candidateBuild, err := ask("Candidate build argv (JSON, blank for none)", "candidate-build", o.candidateBuild, candidateBuildDefault, false)
	if err != nil {
		return err
	}
	candidateRun, err := ask("Candidate run argv (JSON)", "candidate-run", o.candidateRun, candidateRunDefault, true)
	if err != nil {
		return err
	}
	basePort, err := ask("Baseline application port", "baseline-port", o.baselinePort, "", true)
	if err != nil {
		return err
	}
	candidatePort, err := ask("Candidate application port", "candidate-port", o.candidatePort, "", true)
	if err != nil {
		return err
	}
	baseReady, err := ask("Baseline readiness path", "baseline-readiness-path", o.baselineReady, "", true)
	if err != nil {
		return err
	}
	candidateReady, err := ask("Candidate readiness path", "candidate-readiness-path", o.candidateReady, "", true)
	if err != nil {
		return err
	}
	requestPath, err := ask("Request path (and optional query)", "path", o.path, "", true)
	if err != nil {
		return err
	}
	method, err := ask("Request method", "method", o.method, o.method, true)
	if err != nil {
		return err
	}
	bodyFile, err := ask("Request body file (blank for none)", "body-file", o.bodyFile, o.bodyFile, false)
	if err != nil {
		return err
	}
	expectedStatus, err := ask("Expected response status", "expected-status", o.expectedStatus, o.expectedStatus, true)
	if err != nil {
		return err
	}
	comparison, err := ask("Response comparison (exact or json)", "comparison", o.comparison, o.comparison, true)
	if err != nil {
		return err
	}
	// All remaining values have explicit, documented defaults; flags override them.
	parseJSON := func(label, text string, dst any, optional bool) error {
		if text == "" && optional {
			return nil
		}
		if err := json.Unmarshal([]byte(text), dst); err != nil {
			return fmt.Errorf("--%s must be valid JSON of the expected type", label)
		}
		return nil
	}
	type side struct {
		Path          string      `json:"path"`
		Image         string      `json:"image,omitempty"`
		Build         []string    `json:"build,omitempty"`
		Run           []string    `json:"run"`
		Port          json.Number `json:"port"`
		ReadinessPath string      `json:"readiness_path"`
	}
	var b, c side
	b.Path, b.Image, b.Port, b.ReadinessPath = baseline, o.baselineImage, json.Number(basePort), baseReady
	c.Path, c.Image, c.Port, c.ReadinessPath = candidate, o.candidateImage, json.Number(candidatePort), candidateReady
	for _, v := range []struct {
		label, text string
		dst         any
		optional    bool
	}{
		{"baseline-build", baseBuild, &b.Build, true}, {"baseline-run", baseRun, &b.Run, false},
		{"candidate-build", candidateBuild, &c.Build, true}, {"candidate-run", candidateRun, &c.Run, false},
	} {
		if err := parseJSON(v.label, v.text, v.dst, v.optional); err != nil {
			return err
		}
	}
	for _, v := range []struct {
		name string
		text string
		args []string
	}{
		{"baseline-build", baseBuild, b.Build},
		{"baseline-run", baseRun, b.Run},
		{"candidate-build", candidateBuild, c.Build},
		{"candidate-run", candidateRun, c.Run},
	} {
		if v.text != "" && len(v.args) == 0 {
			return fmt.Errorf("--%s must be a nonempty JSON array of strings", v.name)
		}
	}
	var headers, requiredHeaders map[string]string
	var concurrency []int
	for _, v := range []struct {
		label, text string
		dst         any
	}{
		{"headers", o.headers, &headers}, {"required-headers", o.requiredHeaders, &requiredHeaders}, {"concurrency", o.concurrency, &concurrency},
	} {
		if err := parseJSON(v.label, v.text, v.dst, false); err != nil {
			return err
		}
	}
	profile := struct {
		Version   int    `json:"version"`
		Language  string `json:"baseline_language"`
		Baseline  side   `json:"baseline"`
		Candidate side   `json:"candidate"`
		Request   struct {
			Method          string            `json:"method"`
			Path            string            `json:"path"`
			Headers         map[string]string `json:"headers"`
			BodyFile        string            `json:"body_file,omitempty"`
			ExpectedStatus  json.Number       `json:"expected_status"`
			Comparison      string            `json:"comparison"`
			RequiredHeaders map[string]string `json:"required_headers"`
		} `json:"request"`
		Warmup          string      `json:"warmup"`
		Duration        string      `json:"duration"`
		Repetitions     json.Number `json:"repetitions"`
		Concurrency     []int       `json:"concurrency"`
		StartupTimeout  string      `json:"startup_timeout"`
		RequestTimeout  string      `json:"request_timeout"`
		CPUs            string      `json:"cpus"`
		Memory          string      `json:"memory"`
		GeneratorCPUs   string      `json:"generator_cpus,omitempty"`
		GeneratorMemory string      `json:"generator_memory,omitempty"`
		Output          string      `json:"output"`
	}{}
	profile.Version, profile.Language, profile.Baseline, profile.Candidate = 1, language, b, c
	profile.Request.Method, profile.Request.Path, profile.Request.Headers, profile.Request.BodyFile = method, requestPath, headers, bodyFile
	profile.Request.ExpectedStatus, profile.Request.Comparison, profile.Request.RequiredHeaders = json.Number(expectedStatus), comparison, requiredHeaders
	profile.Warmup, profile.Duration, profile.Repetitions, profile.Concurrency = o.warmup, o.duration, json.Number(o.repetitions), concurrency
	profile.StartupTimeout, profile.RequestTimeout, profile.CPUs, profile.Memory, profile.Output = o.startupTimeout, o.requestTimeout, o.cpus, o.memory, o.output
	profile.GeneratorCPUs, profile.GeneratorMemory = o.generatorCPUs, o.generatorMemory
	data, err := json.MarshalIndent(profile, "", "  ")
	if err != nil {
		return errors.New("invalid numeric HTTP setup option")
	}
	data = append(data, '\n')
	temp, err := os.CreateTemp(root, ".rustrush-http-init-*.json")
	if err != nil {
		return fmt.Errorf("create staging configuration: %w", err)
	}
	tempPath := temp.Name()
	defer func() {
		if e := os.Remove(tempPath); e != nil && !os.IsNotExist(e) {
			err = errors.Join(err, e)
		}
	}()
	_, writeErr := temp.Write(data)
	closeErr := temp.Close()
	if writeErr != nil || closeErr != nil {
		return fmt.Errorf("write staging configuration: %w", errors.Join(writeErr, closeErr))
	}
	if _, err := rustrush.ValidateHTTPProfileForSetup(tempPath); err != nil {
		return fmt.Errorf("invalid HTTP configuration: %w", err)
	}
	if existing == nil {
		if err := os.Link(tempPath, configPath); err != nil {
			return fmt.Errorf("create HTTP configuration without overwrite: %w", err)
		}
	} else {
		current, err := os.Lstat(configPath)
		if err != nil || !os.SameFile(existing, current) {
			return errors.New("HTTP configuration changed during setup; refusing replacement")
		}
		if err := os.Rename(tempPath, configPath); err != nil {
			return fmt.Errorf("replace HTTP configuration: %w", err)
		}
	}
	_, err = fmt.Fprintln(out, "Created rustrush.http.json. Review paths, commands, ports and credentials, then run `rustrush http compare --allow-execute`.")
	return err
}
