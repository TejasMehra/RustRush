package rustrush

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type assessmentRuntime struct {
	engine        *containerEngine
	docker        string
	project       string
	tools         string
	baselineImage string
	timeout       time.Duration
}

func newAssessmentRuntime(ctx context.Context, temporary, project, baselineImage string, timeout time.Duration) (*assessmentRuntime, error) {
	docker, err := exec.LookPath("docker")
	if err != nil {
		return nil, errors.New("Docker is required for assessment; install and start Docker, then retry")
	}
	endpoint, err := localDockerEndpoint(ctx, docker, timeout)
	if err != nil {
		return nil, err
	}
	engine, err := newContainerEngine(ctx, ContainerConfig{GoImage: baselineImage, RustImage: DefaultContainerRustImage}, nil, localDockerExec(docker, endpoint))
	if err != nil {
		return nil, err
	}
	engine.localHost = endpoint
	platform := ""
	for _, image := range []string{baselineImage, DefaultContainerRustImage, DefaultContainerGoImage} {
		probeCtx, cancel := context.WithTimeout(ctx, timeout)
		value, stderr, probeErr := engine.exec(probeCtx, []string{"image", "inspect", "--format", "{{.Os}}/{{.Architecture}}", image})
		cancel()
		if probeErr != nil || strings.TrimSpace(value) == "" {
			return nil, fmt.Errorf("local image %s is required; pull it explicitly first: %s", image, firstLine(stderr, probeErr))
		}
		if platform == "" {
			platform = strings.TrimSpace(value)
		} else if platform != strings.TrimSpace(value) {
			return nil, errors.New("assessment images must use the same OS and architecture")
		}
	}
	tools := filepath.Join(temporary, "tools")
	if err := os.Mkdir(tools, 0o700); err != nil {
		return nil, fmt.Errorf("create assessment tools directory: %w", err)
	}
	if err := os.WriteFile(filepath.Join(tools, "timer.go"), workloadTimerSource, 0o600); err != nil {
		return nil, fmt.Errorf("prepare assessment timer: %w", err)
	}
	return &assessmentRuntime{engine: engine, docker: docker, project: project, tools: tools, baselineImage: baselineImage, timeout: timeout}, nil
}

func (runtime *assessmentRuntime) run(ctx context.Context, image string, command []string, input []byte, build bool, limit int) (workloadExecution, error) {
	runCtx, cancel := context.WithTimeout(ctx, runtime.timeout)
	defer cancel()
	result, err := runtime.engine.runWorkloadContainerLimit(runCtx, runtime.docker, containerSpec{
		Image: image, Workdir: "/rr/src", TmpfsExec: build,
		Mounts: []containerMount{{runtime.project, "/rr/src", true}, {runtime.tools, "/rr/tools", true}},
		Env: []string{
			"HOME=/tmp", "TMPDIR=/tmp", "GOCACHE=/tmp/gocache", "GOPROXY=off",
			"GOTOOLCHAIN=local", "GOWORK=off", "GO111MODULE=off", "CGO_ENABLED=0",
		},
		Command: command,
	}, input, limit)
	if err != nil {
		return result, fmt.Errorf("isolated container failed: %w", err)
	}
	return result, nil
}

func (runtime *assessmentRuntime) buildBinary(ctx context.Context, image, command, name string) error {
	result, err := runtime.run(ctx, image, []string{"sh", "-c", command}, nil, true, 16<<20)
	if err != nil {
		return fmt.Errorf("build %s in bounded container storage: %w", name, err)
	}
	if len(result.Stdout) == 0 {
		return fmt.Errorf("build %s produced an empty binary", name)
	}
	if err := os.WriteFile(filepath.Join(runtime.tools, name), result.Stdout, 0o700); err != nil {
		return fmt.Errorf("save bounded %s binary: %w", name, err)
	}
	return nil
}

func (runtime *assessmentRuntime) compare(ctx context.Context, report AssessmentReport, experiment assessmentExperiment, options AssessmentOptions) (AssessmentReport, error) {
	report.PreExtractedFields = experiment.incomparableReason != ""
	report.RepresentativeCases = experiment.representatives
	report.GeneratedCases = experiment.cases - experiment.representatives
	report.Limitations = append(report.Limitations, experiment.limitations...)
	for _, file := range []struct {
		name string
		data []byte
	}{{experiment.baselineName, experiment.baseline}, {"candidate.rs", experiment.candidate}} {
		if err := os.WriteFile(filepath.Join(runtime.tools, file.name), file.data, 0o600); err != nil {
			return report, fmt.Errorf("prepare assessment adapter: %w", err)
		}
	}
	if err := runtime.buildBinary(ctx, DefaultContainerRustImage,
		"rustc --edition=2021 -C opt-level=3 /rr/tools/candidate.rs -o /tmp/candidate && cat /tmp/candidate", "candidate"); err != nil {
		report.Reason = "Generated Rust did not compile; no performance conclusion is available."
		report.Skipped = append(report.Skipped, err.Error())
		return report, nil
	}
	if err := runtime.buildBinary(ctx, DefaultContainerGoImage,
		"go build -buildvcs=false -o /tmp/timer /rr/tools/timer.go && cat /tmp/timer", "timer"); err != nil {
		return report, err
	}
	run := func(image string, command []string) func() (Sample, error) {
		return func() (Sample, error) {
			timerCommand := []string{"/rr/tools/timer"}
			if experiment.ready {
				timerCommand = append(timerCommand, "--ready")
			}
			timerCommand = append(timerCommand, command...)
			result, err := runtime.run(ctx, image, timerCommand, experiment.input, false, 32<<10)
			if err != nil {
				return Sample{}, err
			}
			timed, resolution, err := parseWorkloadTimer(result.Stdout)
			if err != nil {
				return Sample{}, err
			}
			return Sample{DurationNS: timed.DurationNS, TimerResolutionNS: resolution, Output: string(timed.Stdout)}, nil
		}
	}
	baseline, candidate, correct, pairErr := measurePairWithRuns(
		DemoOptions{Iterations: 1, Repetitions: options.Repetitions, Timeout: options.Timeout},
		"Baseline", run(runtime.baselineImage, experiment.baselineCommand),
		run(DefaultContainerRustImage, []string{"/rr/tools/candidate"}),
	)
	if pairErr != nil {
		report.Correctness = "INCOMPLETE"
		if errors.Is(pairErr, context.DeadlineExceeded) {
			report.Reason = "A correctness probe or trial timed out; increase --timeout or reduce the workload. No performance conclusion is available."
		} else {
			report.Reason = "A correctness probe or trial failed; check the generated candidate, fixture and measurement errors in the JSON report. No performance conclusion is available."
		}
	} else if !correct {
		report.Correctness = "FAILED"
		report.Reason = "Outputs differed; no performance conclusion is available."
	} else {
		report.Correctness = "PASSED"
		report.Cases = experiment.cases
		report.Verdict, report.Reason = assessmentMeasurementVerdict(baseline, candidate)
		if !experiment.varied {
			report.Verdict = VerdictInconclusive
			report.Reason = "The representative input does not exercise sufficiently varied values or outcomes; provide a more varied fixture before drawing a conclusion."
		}
		if experiment.incomparableReason != "" {
			report.Verdict = VerdictInconclusive
			report.Reason = experiment.incomparableReason
		}
		switch report.Verdict {
		case VerdictPort:
			report.Recommendation = "Worth investigating this function, not a whole-backend rewrite"
		case VerdictDontPort:
			report.Recommendation = "No improvement demonstrated for this workload"
		case VerdictOptimizeFirst:
			report.Recommendation = "Optimize the existing implementation first"
		}
	}
	if experiment.ready {
		report.Limitations = append(report.Limitations, fmt.Sprintf("Each case is invoked %d times during measurement after warm-up; startup and warm-up are excluded.", experiment.batch))
	} else {
		report.Limitations = append(report.Limitations, fmt.Sprintf("Each case is invoked %d times per process after one initial call; the process comparison includes startup.", experiment.batch))
	}
	for _, measurement := range []*Measurement{&baseline, &candidate} {
		measurement.CorrectnessOutput = ""
		for i := range measurement.Samples {
			measurement.Samples[i].Output = ""
		}
	}
	report.Measurements = []Measurement{baseline, candidate}
	return report, nil
}

func assessmentMeasurementVerdict(baseline, candidate Measurement) (Verdict, string) {
	verdict, reason := Decide("PASSED_FOR_CHECKSUM", baseline, candidate)
	if verdict != VerdictInconclusive {
		for _, measurement := range []Measurement{baseline, candidate} {
			for _, sample := range measurement.Samples {
				if sample.DurationNS < 10_000_000 {
					return VerdictInconclusive, "A batched process sample was shorter than 10 ms; startup and timer overhead may dominate."
				}
			}
		}
	}
	return verdict, reason
}
