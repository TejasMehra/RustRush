package rustrush

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// OwnWorkloadOptions describes commands as argument vectors, never shell text.
// Paths in commands refer to /rr/src, /rr/out, and /rr/input/input.json.
type OwnWorkloadOptions struct {
	BaselineLanguage string
	Baseline         string
	Candidate        string
	Input            string
	BaselineImage    string
	CandidateImage   string
	BaselineBuild    []string
	CandidateBuild   []string
	BaselineRun      []string
	CandidateRun     []string
	BaselineWorkdir  string
	CandidateWorkdir string
	InputMode        string
	Comparison       string
	Repetitions      int
	Timeout          time.Duration
	AllowExecute     bool
}

func workloadWorkdir(value string) (string, error) {
	if value == "" {
		value = "."
	}
	if strings.ContainsAny(value, "\\\x00") || strings.HasPrefix(value, "/") {
		return "", errors.New("working directory must be relative to the project, using forward slashes")
	}
	clean := path.Clean(value)
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", errors.New("working directory must stay inside the project")
	}
	return path.Join(containerSrc, clean), nil
}

func validateWorkloadCommand(command []string, label string, required bool) error {
	if len(command) == 0 {
		if required {
			return fmt.Errorf("%s command is required", label)
		}

		return nil
	}
	if len(command) > 128 || command[0] == "" {
		return fmt.Errorf("%s command must contain an executable and at most 128 arguments", label)
	}
	totalBytes := 0
	for _, arg := range command {
		if len(arg) > 4096 || strings.ContainsRune(arg, 0) {
			return fmt.Errorf("%s command contains an invalid argument", label)
		}
		totalBytes += len(arg)
	}
	if totalBytes > 32<<10 {
		return fmt.Errorf("%s command exceeds the 32 KiB argument limit", label)
	}
	return nil
}

func workloadCommandJSON(command []string) string {
	data, _ := json.Marshal(command)
	return string(data)
}

func workloadProject(pathValue, label string) (string, bool, error) {
	if pathValue == "" {
		return "", false, fmt.Errorf("%s project path is required", label)
	}
	absolute, err := filepath.Abs(pathValue)
	if err != nil {
		return "", false, fmt.Errorf("resolve %s: %w", label, err)
	}
	info, err := os.Lstat(absolute)
	if err != nil {
		return "", false, fmt.Errorf("inspect %s: %w", label, err)
	}
	if info.IsDir() {
		return absolute, false, nil
	}
	if !info.Mode().IsRegular() {
		return "", false, fmt.Errorf("%s must be a project directory or regular file, not a symlink", label)
	}
	if err := requireRegularFile(absolute, label); err != nil {
		return "", false, err
	}
	return absolute, true, nil
}

// RunOwnWorkload runs one project at a time in hardened containers. Project
// snapshots are writable during builds and read-only during measured runs.
func RunOwnWorkload(ctx context.Context, options OwnWorkloadOptions) (report Report, err error) {
	if !options.AllowExecute {
		return report, errors.New("refusing to build or run supplied programs without --allow-execute; review the programs and add --allow-execute to your command")
	}
	language := normalizeBaselineLanguage(options.BaselineLanguage)
	if language != "go" && language != "python" && language != "nodejs" {
		return report, errors.New("baseline language must be go, python, or nodejs")
	}
	if options.Repetitions < 3 || options.Repetitions > 100 || options.Timeout <= 0 {
		return report, errors.New("repetitions must be 3 to 100 and timeout must be positive")
	}
	if options.InputMode != "stdin" && options.InputMode != "file" {
		return report, errors.New("input mode must be stdin or file")
	}
	if options.Comparison != "exact" && options.Comparison != "json" {
		return report, errors.New("comparison must be exact or json")
	}
	for _, command := range []struct {
		name     string
		args     []string
		required bool
	}{
		{"baseline build", options.BaselineBuild, false},
		{"candidate build", options.CandidateBuild, false},
		{"baseline run", options.BaselineRun, true},
		{"candidate run", options.CandidateRun, true},
	} {
		if err := validateWorkloadCommand(command.args, command.name, command.required); err != nil {
			return report, err
		}
	}
	baseline, baselineFile, err := workloadProject(options.Baseline, "baseline")
	if err != nil {
		return report, err
	}
	candidate, candidateFile, err := workloadProject(options.Candidate, "candidate")
	if err != nil {
		return report, err
	}
	baselineDir, err := workloadWorkdir(options.BaselineWorkdir)
	if err != nil {
		return report, fmt.Errorf("baseline: %w", err)
	}
	candidateDir, err := workloadWorkdir(options.CandidateWorkdir)
	if err != nil {
		return report, fmt.Errorf("candidate: %w", err)
	}
	input, _, err := readWorkloadFile(options.Input, "input")
	if err != nil {
		return report, err
	}
	hash := sha256.Sum256(input)
	if options.BaselineImage == "" {
		options.BaselineImage = map[string]string{"go": DefaultContainerGoImage, "python": "python:3", "nodejs": "node:22"}[language]
	}
	if options.CandidateImage == "" {
		options.CandidateImage = DefaultContainerRustImage
	}
	docker, err := exec.LookPath("docker")
	if err != nil {
		return report, errors.New("docker CLI is unavailable; install Docker Desktop and ensure docker is on PATH; refusing to run without container isolation")
	}
	endpoint, err := localDockerEndpoint(ctx, docker, options.Timeout)
	if err != nil {
		return report, err
	}
	engine, err := newContainerEngine(ctx, ContainerConfig{GoImage: options.BaselineImage, RustImage: options.CandidateImage}, nil, localDockerExec(docker, endpoint))
	if err != nil {
		return report, err
	}
	engine.localHost = endpoint
	platforms := make([]string, 0, 3)
	for _, image := range []string{options.BaselineImage, options.CandidateImage, DefaultContainerGoImage} {
		imageCtx, cancel := context.WithTimeout(ctx, options.Timeout)
		platform, stderr, imageErr := engine.exec(imageCtx, []string{"image", "inspect", "--format", "{{.Os}}/{{.Architecture}}", image})
		cancel()
		if imageErr != nil || strings.TrimSpace(platform) == "" {
			return report, fmt.Errorf("inspect platform of image %s: %s; ensure the image is available locally (for example, `docker pull %s`)", image, firstLine(stderr, imageErr), image)
		}
		platforms = append(platforms, strings.TrimSpace(platform))
	}
	if platforms[0] != platforms[1] || platforms[0] != platforms[2] {
		return report, errors.New("baseline, candidate and timer images must use the same OS and architecture")
	}
	probeCtx, probeCancel := context.WithTimeout(ctx, options.Timeout)
	timerImageID, timerImageErr, timerImageProbeErr := engine.exec(probeCtx, []string{"image", "inspect", "--format", "{{.Id}}", DefaultContainerGoImage})
	probeCancel()
	if timerImageProbeErr != nil || strings.TrimSpace(timerImageID) == "" {
		return report, fmt.Errorf("local image %s is required to build the workload timer: %s", DefaultContainerGoImage, firstLine(timerImageErr, timerImageProbeErr))
	}
	tempDir, err := os.MkdirTemp("", "rustrush-own-workload-*")
	if err != nil {
		return report, fmt.Errorf("create private workload directory: %w", err)
	}
	defer func() {
		if cleanupErr := os.RemoveAll(tempDir); cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("remove private workload directory: %w", cleanupErr))
		}
	}()
	baselineName, candidateName := filepath.Base(baseline), filepath.Base(candidate)
	for _, file := range []struct {
		source *string
		single bool
		name   string
	}{{&baseline, baselineFile, "baseline-source"}, {&candidate, candidateFile, "candidate-source"}} {
		directory := filepath.Join(tempDir, file.name)
		if !file.single {
			if err := snapshotWorkloadDirectory(*file.source, directory); err != nil {
				return report, err
			}
			*file.source = directory
			continue
		}
		if err := os.Mkdir(directory, 0o700); err != nil {
			return report, fmt.Errorf("create single-file project: %w", err)
		}
		destination := filepath.Join(directory, filepath.Base(*file.source))
		data, mode, readErr := readWorkloadFile(*file.source, "single-file project")
		if readErr != nil {
			return report, readErr
		}
		if err := os.WriteFile(destination, data, 0o600|(mode.Perm()&0o100)); err != nil {
			return report, fmt.Errorf("snapshot single-file project: %w", err)
		}
		*file.source = directory
	}
	inputDir := filepath.Join(tempDir, "input")
	baselineOut := filepath.Join(tempDir, "baseline-out")
	candidateOut := filepath.Join(tempDir, "candidate-out")
	timerSourceDir := filepath.Join(tempDir, "timer-source")
	timerBinDir := filepath.Join(tempDir, "timer-bin")
	for _, directory := range []string{inputDir, baselineOut, candidateOut, timerSourceDir, timerBinDir} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			return report, fmt.Errorf("create private workload directory: %w", err)
		}
	}
	if err := os.WriteFile(filepath.Join(inputDir, "input.json"), input, 0o600); err != nil {
		return report, fmt.Errorf("snapshot input: %w", err)
	}
	if err := os.WriteFile(filepath.Join(timerSourceDir, "main.go"), workloadTimerSource, 0o600); err != nil {
		return report, fmt.Errorf("prepare workload timer: %w", err)
	}
	report = Report{
		SchemaVersion: SchemaVersion, GeneratedAt: time.Now().UTC(),
		Project: baselineName, Component: "user-supplied workload",
		Workload:   "One invocation per sample with identical snapshotted input; stdout compared using " + options.Comparison,
		Iterations: 1, Correctness: "NOT_RUN", Verdict: VerdictInconclusive,
		Environment: environment(),
		Assumptions: map[string]string{
			"input_sha256": hex.EncodeToString(hash[:]), "input_mode": options.InputMode,
			"comparison": options.Comparison, "baseline_project": baselineName,
			"candidate_project": candidateName, "baseline_workdir": baselineDir,
			"candidate_workdir":    candidateDir,
			"baseline_build_argv":  workloadCommandJSON(options.BaselineBuild),
			"candidate_build_argv": workloadCommandJSON(options.CandidateBuild),
			"baseline_run_argv":    workloadCommandJSON(options.BaselineRun),
			"candidate_run_argv":   workloadCommandJSON(options.CandidateRun),
			"warmup_runs":          "1 per implementation", "trial_order": "alternating",
			"timing_scope": "workload process startup, execution and output capture; excludes Docker lifecycle and timer startup",
		},
		Limitations: []string{
			"Containers share the host kernel and are not an independently verified security boundary.",
			"Each sample includes workload process startup and output capture, but excludes container lifecycle; throughput is process invocations per second, not request-level throughput.",
			"Matching one input does not establish semantic equivalence for other inputs.",
			"The declared languages and user-provided commands are not independently verified.",
			"JSON comparison ignores object order and whitespace, but considers different number spellings distinct and rejects duplicate object keys.",
			"Percentiles from a small number of process samples are descriptive and do not establish tail latency.",
			"Project snapshots and build artifacts are stored on the host without a build-time disk quota until the temporary directory is removed.",
		},
		Reproduction: "Repeat with the same project sources, input, images and argument vectors recorded in assumptions.",
	}
	report.Environment["baseline_language"] = language
	report.Environment["isolation"] = "hardened container; network disabled"
	report.Environment["timing_mode"] = TimingContainerRun
	report.Environment["container_platform"] = platforms[0]
	report.Environment["timer_image"] = DefaultContainerGoImage + " (" + strings.TrimSpace(timerImageID) + ")"
	report.Environment["timing_clock"] = "Go time.Since monotonic clock inside container; accuracy is not calibrated"
	for key, value := range engine.metadata() {
		report.Environment[key] = value
	}
	report.Environment["container_baseline_image"] = report.Environment["container_go_image"]
	report.Environment["container_candidate_image"] = report.Environment["container_rust_image"]
	delete(report.Environment, "container_go_image")
	delete(report.Environment, "container_rust_image")
	timerTimeout := options.Timeout
	if timerTimeout < 60*time.Second {
		timerTimeout = 60 * time.Second
	}
	timerCtx, timerCancel := context.WithTimeout(ctx, timerTimeout)
	timerResult, timerErr := engine.runWorkloadContainer(timerCtx, docker, containerSpec{
		Image: DefaultContainerGoImage, Workdir: containerSrc, TmpfsExec: true,
		Mounts:  []containerMount{{timerSourceDir, containerSrc, true}, {timerBinDir, containerOut, false}},
		Env:     []string{"HOME=/tmp", "GOCACHE=/tmp/gocache", "GOPROXY=off", "GOTOOLCHAIN=local", "CGO_ENABLED=0"},
		Command: []string{"go", "build", "-o", "/rr/out/timer", "/rr/src/main.go"},
	}, nil)
	timerCancel()
	if timerErr != nil {
		return report, fmt.Errorf("prepare workload timer: %w: %s", timerErr, firstLine(string(timerResult.Stderr), nil))
	}
	var versionMissing [2]bool
	for index, probe := range []struct {
		name, image string
		command     []string
	}{
		{"baseline_runtime", options.BaselineImage, map[string][]string{
			"go": {"go", "version"}, "python": {"python3", "--version"}, "nodejs": {"node", "--version"},
		}[language]},
		{"rust_compiler", options.CandidateImage, []string{"rustc", "--version"}},
	} {
		probeCtx, cancel := context.WithTimeout(ctx, options.Timeout)
		result, probeErr := engine.runWorkloadContainer(probeCtx, docker, containerSpec{
			Image: probe.image, Workdir: "/tmp", Command: probe.command,
		}, nil)
		cancel()
		if probeErr != nil {
			versionMissing[index] = true
			report.Limitations = append(report.Limitations, fmt.Sprintf("Could not record %s version: %s", probe.name, probeErr))
		} else {
			report.Environment[probe.name] = strings.TrimSpace(string(append(result.Stdout, result.Stderr...)))
		}
	}
	type workloadSide struct {
		name, source, output, directory, image string
		build, run                             []string
	}
	sides := []workloadSide{
		{baselineMeasurementName(language), baseline, baselineOut, baselineDir, options.BaselineImage, options.BaselineBuild, options.BaselineRun},
		{"Rust candidate", candidate, candidateOut, candidateDir, options.CandidateImage, options.CandidateBuild, options.CandidateRun},
	}
	specFor := func(side workloadSide, command []string, build bool) containerSpec {
		return containerSpec{
			Image: side.image, Workdir: side.directory, TmpfsExec: build,
			Mounts:  []containerMount{{side.source, containerSrc, !build}, {side.output, containerOut, !build}, {inputDir, containerIn, true}, {timerBinDir, "/rr/timer", true}},
			Env:     []string{"HOME=/tmp", "TMPDIR=/tmp", "GOCACHE=/tmp/gocache", "GOPROXY=off", "GOTOOLCHAIN=local", "CARGO_TARGET_DIR=/rr/out", "CARGO_NET_OFFLINE=true"},
			Command: command,
		}
	}
	for i, side := range sides {
		if len(side.build) == 0 {
			report.Assumptions[fmt.Sprintf("build_%d", i)] = "no build command"
			continue
		}
		buildCtx, cancel := context.WithTimeout(ctx, options.Timeout)
		result, buildErr := engine.runWorkloadContainer(buildCtx, docker, specFor(side, side.build, true), nil)
		cancel()
		report.Assumptions[fmt.Sprintf("build_%d_duration_ns", i)] = fmt.Sprint(result.DurationNS)
		report.Assumptions[fmt.Sprintf("build_%d_stdout_base64", i)] = base64.StdEncoding.EncodeToString(result.Stdout)
		report.Assumptions[fmt.Sprintf("build_%d_stderr_base64", i)] = base64.StdEncoding.EncodeToString(result.Stderr)
		report.Assumptions[fmt.Sprintf("build_%d_exit_code", i)] = fmt.Sprint(result.ExitCode)
		if buildErr != nil {
			status := "build_failed"
			if errors.Is(buildErr, context.DeadlineExceeded) {
				status = "timed_out"
			}
			report.Measurements = []Measurement{
				{Name: sides[0].name, Status: "not_run", Iterations: 1, Samples: []Sample{}},
				{Name: sides[1].name, Status: "not_run", Iterations: 1, Samples: []Sample{}},
			}
			report.Measurements[i].Status, report.Measurements[i].ErrorCount, report.Measurements[i].Error = status, 1, buildErr.Error()
			report.Reason = side.name + " build failed; correctness and performance were not measured."
			return report, nil
		}
	}
	run := func(index int) func() (Sample, error) {
		return func() (Sample, error) {
			runCtx, cancel := context.WithTimeout(ctx, options.Timeout)
			defer cancel()
			side := sides[index]
			var stdin []byte
			if options.InputMode == "stdin" {
				stdin = input
			}
			command := append([]string{"/rr/timer/timer"}, side.run...)
			containerResult, runErr := engine.runWorkloadContainerLimit(runCtx, docker, specFor(side, command, false), stdin, 32<<10)
			result := containerResult
			var resolution uint64
			if runErr == nil {
				result, resolution, runErr = parseWorkloadTimer(containerResult.Stdout)
			}
			key := fmt.Sprintf("probe_%d_", index)
			if _, recorded := report.Assumptions[key+"exit_code"]; !recorded {
				report.Assumptions[key+"stdout_base64"] = base64.StdEncoding.EncodeToString(result.Stdout)
				report.Assumptions[key+"stderr_base64"] = base64.StdEncoding.EncodeToString(result.Stderr)
				report.Assumptions[key+"exit_code"] = fmt.Sprint(result.ExitCode)
			}
			if runErr != nil {
				report.Assumptions[key+"failure_stdout_base64"] = base64.StdEncoding.EncodeToString(result.Stdout)
				report.Assumptions[key+"failure_stderr_base64"] = base64.StdEncoding.EncodeToString(result.Stderr)
				report.Assumptions[key+"failure_exit_code"] = fmt.Sprint(result.ExitCode)
				return Sample{}, runErr
			}
			output, err := workloadOutputKey(result.Stdout, options.Comparison)
			if err != nil {
				return Sample{}, err
			}
			return Sample{DurationNS: result.DurationNS, TimerResolutionNS: resolution, Output: output}, nil
		}
	}
	settings := DemoOptions{Iterations: 1, Repetitions: options.Repetitions, Timeout: options.Timeout}
	baseMeasurement, rustMeasurement, correct, pairErr := measurePairWithRuns(settings, sides[0].name, run(0), run(1))
	if versionMissing[0] {
		baseMeasurement.Warnings = append(baseMeasurement.Warnings, "baseline runtime version is unavailable")
	}
	if versionMissing[1] {
		rustMeasurement.Warnings = append(rustMeasurement.Warnings, "Rust compiler version is unavailable")
	}
	report.Measurements = []Measurement{baseMeasurement, rustMeasurement}
	switch {
	case pairErr != nil:
		if correct {
			report.Correctness = "PASSED_FOR_CHECKSUM"
		}
		report.Reason = "A program failed, timed out, or produced invalid output; no performance conclusion is available."
	case !correct:
		report.Correctness = "FAILED"
		report.Reason = "Outputs differed; no performance trials were accepted."
	default:
		report.Correctness = "PASSED_FOR_CHECKSUM"
		report.Verdict, report.Reason = Decide(report.Correctness, baseMeasurement, rustMeasurement)
		if report.Verdict != VerdictInconclusive {
			delta := rustMeasurement.OpsPerSec - baseMeasurement.OpsPerSec
			percent := delta / baseMeasurement.OpsPerSec * 100
			report.ThroughputDeltaOpsPerSec, report.ThroughputDeltaPercent = &delta, &percent
		}
	}
	return report, nil
}
