package rustrush

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

//go:embed http_load/main.go
var httpLoadSource []byte

type httpPreparedSide struct {
	config HTTPSide
	source string
	output string
}

func snapshotHTTPSide(side HTTPSide, directory, label string) (httpPreparedSide, error) {
	source, single, err := workloadProject(side.Path, label)
	if err != nil {
		return httpPreparedSide{}, err
	}
	sourceDir, outputDir := filepath.Join(directory, label+"-source"), filepath.Join(directory, label+"-output")
	if single {
		if err := os.Mkdir(sourceDir, 0o700); err != nil {
			return httpPreparedSide{}, err
		}
		data, mode, err := readWorkloadFile(source, label+" project")
		if err != nil {
			return httpPreparedSide{}, err
		}
		if err := os.WriteFile(filepath.Join(sourceDir, filepath.Base(source)), data, 0o600|(mode.Perm()&0o100)); err != nil {
			return httpPreparedSide{}, err
		}
	} else if err := snapshotWorkloadDirectory(source, sourceDir); err != nil {
		return httpPreparedSide{}, err
	}
	if err := os.Mkdir(outputDir, 0o700); err != nil {
		return httpPreparedSide{}, err
	}
	return httpPreparedSide{config: side, source: sourceDir, output: outputDir}, nil
}

// RunHTTPComparison builds and benchmarks one service at a time. It does not
// run project code without explicit consent or outside the hardened runtime.
func RunHTTPComparison(ctx context.Context, profile HTTPProfile, allowExecute bool) (report HTTPReport, err error) {
	if !allowExecute {
		return report, errors.New("HTTP comparison requires explicit consent: run `rustrush http compare --allow-execute`")
	}
	report = HTTPReport{
		SchemaVersion: "http-1.0", GeneratedAt: time.Now().UTC(),
		Baseline: baselineMeasurementName(profile.BaselineLanguage), Candidate: "Rust candidate",
		Correctness: "NOT_RUN", Method: profile.Request.Method, Comparison: profile.Request.Comparison,
		Settings: HTTPReportSettings{
			Warmup: profile.Warmup.String(), Duration: profile.Duration.String(), Repetitions: profile.Repetitions,
			StartupTimeout: profile.StartupTimeout.String(), RequestTimeout: profile.RequestTimeout.String(),
			ExpectedStatus: profile.Request.ExpectedStatus, RequiredHeaders: len(profile.Request.RequiredHeaders),
			BodyPresent: profile.Request.BodyFile != "",
		},
		Environment: map[string]string{}, Limits: map[string]string{"cpus": profile.CPUs, "memory": profile.Memory, "generator_cpus": profile.GeneratorCPUs, "generator_memory": profile.GeneratorMemory},
		Methodology: []string{
			"Closed-loop concurrency; paired trials alternate service order.",
			"Warmup precedes every measured trial. Latency percentiles include all completed attempts and use a bounded histogram with at most 6.25% bucket width.",
			"Build and service startup are excluded from measurement; generator and service use separate containers.",
		},
		Limitations: []string{
			"One request cannot establish equivalence for all inputs or represent an entire production backend.",
			"Closed-loop load can underrepresent overload compared with open-loop production traffic.",
			"Containers share the host kernel; Docker isolation is not an absolute security boundary.",
			"Service CPU and memory are Docker daemon samples within the measurement window; sampled peaks may miss spikes and CPU per request is unavailable.",
			"Resource counters and load-generator saturation detection may be unavailable.",
			"Requests, headers, bodies, query strings and command arguments are intentionally omitted from this shareable report.",
		},
	}
	if profile.Baseline.Image == "" {
		profile.Baseline.Image = map[string]string{"go": DefaultContainerGoImage, "python": "python:3", "nodejs": "node:22"}[profile.BaselineLanguage]
	}
	if profile.Candidate.Image == "" {
		profile.Candidate.Image = DefaultContainerRustImage
	}
	docker, err := exec.LookPath("docker")
	if err != nil {
		return report, errors.New("Docker CLI not found; install Docker Desktop and put docker on PATH; no host fallback is allowed")
	}
	endpoint, err := localDockerEndpoint(ctx, docker, 20*time.Second)
	if err != nil {
		return report, err
	}
	engine, err := newContainerEngine(ctx, ContainerConfig{
		GoImage: profile.Baseline.Image, RustImage: profile.Candidate.Image,
		CPUs: profile.CPUs, Memory: profile.Memory,
	}, nil, localDockerExec(docker, endpoint))
	if err != nil {
		return report, err
	}
	engine.localHost = endpoint
	if profile.GeneratorCPUs == "" {
		profile.GeneratorCPUs = profile.CPUs
	}
	if profile.GeneratorMemory == "" {
		profile.GeneratorMemory = profile.Memory
	}
	engine.httpGeneratorConfig = engine.config
	engine.httpGeneratorConfig.CPUs = profile.GeneratorCPUs
	engine.httpGeneratorConfig.Memory = profile.GeneratorMemory
	report.Limits["generator_cpus"] = profile.GeneratorCPUs
	report.Limits["generator_memory"] = profile.GeneratorMemory
	report.Environment["docker_server"] = engine.serverVersion
	report.Environment["host"] = runtime.GOOS + "/" + runtime.GOARCH
	imageIDs := make(map[string]string)
	imageIDPattern := regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	for _, image := range []struct{ label, name string }{
		{"baseline_image", profile.Baseline.Image},
		{"candidate_image", profile.Candidate.Image},
		{"load_generator_image", DefaultContainerGoImage},
	} {
		probe, cancel := context.WithTimeout(ctx, 20*time.Second)
		platform, stderr, imageErr := engine.exec(probe, []string{"image", "inspect", "--format", "{{.Os}}/{{.Architecture}} {{.Id}}", image.name})
		cancel()
		if imageErr != nil {
			return report, fmt.Errorf("local Docker image %s is required (%s); pull it explicitly with `docker pull %s`", image.name, firstLine(stderr, imageErr), image.name)
		}
		fields := strings.Fields(platform)
		if len(fields) != 2 || fields[0] != "linux/"+runtime.GOARCH || !imageIDPattern.MatchString(fields[1]) {
			return report, fmt.Errorf("image %s must have a valid immutable ID and match native linux/%s; emulated or mismatched images are refused", image.name, runtime.GOARCH)
		}
		report.Environment[image.label] = image.name + " " + fields[1]
		imageIDs[image.label] = fields[1]
	}
	profile.Baseline.Image, profile.Candidate.Image = imageIDs["baseline_image"], imageIDs["candidate_image"]
	engine.httpHelperID = imageIDs["load_generator_image"]
	for _, version := range []struct {
		label, image string
		command      []string
	}{
		{"baseline_runtime", profile.Baseline.Image, map[string][]string{
			"go": {"go", "version"}, "python": {"python3", "--version"}, "nodejs": {"node", "--version"},
		}[profile.BaselineLanguage]},
		{"rust_compiler", profile.Candidate.Image, []string{"rustc", "--version"}},
	} {
		versionCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		stdout, stderr, versionErr := engine.run(versionCtx, containerSpec{
			Image: version.image, Workdir: "/tmp", Command: version.command,
		})
		cancel()
		value := firstLine(stdout+stderr, nil)
		if versionErr != nil || value == "" {
			report.Environment[version.label] = "unavailable"
			report.Limitations = append(report.Limitations, version.label+" version could not be recorded.")
		} else {
			report.Environment[version.label] = value
		}
	}
	var body []byte
	if profile.Request.BodyFile != "" {
		body, _, err = readWorkloadFileLimit(profile.Request.BodyFile, "HTTP request body", 1<<20)
		if err != nil {
			return report, err
		}
	}
	tempDir, err := os.MkdirTemp("", "rustrush-http-*")
	if err != nil {
		return report, fmt.Errorf("create private HTTP workspace: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(tempDir)) }()
	sides := make([]httpPreparedSide, 2)
	for i, item := range []struct {
		config HTTPSide
		label  string
	}{{profile.Baseline, "baseline"}, {profile.Candidate, "candidate"}} {
		sides[i], err = snapshotHTTPSide(item.config, tempDir, item.label)
		if err != nil {
			return report, fmt.Errorf("prepare %s source snapshot: %w", item.label, err)
		}
	}
	helperSrc, helperBin := filepath.Join(tempDir, "helper-src"), filepath.Join(tempDir, "helper-bin")
	for _, dir := range []string{helperSrc, helperBin} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			return report, err
		}
	}
	if err := os.WriteFile(filepath.Join(helperSrc, "main.go"), httpLoadSource, 0o600); err != nil {
		return report, err
	}
	helperCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	helperResult, helperErr := engine.runWorkloadContainer(helperCtx, docker, containerSpec{
		Image: engine.httpHelperID, Workdir: containerSrc, TmpfsExec: true,
		Mounts:  []containerMount{{helperSrc, containerSrc, true}, {helperBin, containerOut, false}},
		Env:     []string{"HOME=/tmp", "GOCACHE=/tmp/gocache", "GOPROXY=off", "GOTOOLCHAIN=local", "GOTELEMETRY=off", "CGO_ENABLED=0", "GOWORK=off", "GOMAXPROCS=2"},
		Command: []string{"go", "build", "-p=1", "-buildvcs=false", "-o", "/rr/out/http-load", "/rr/src/main.go"},
	}, nil)
	cancel()
	if helperErr != nil {
		return report, fmt.Errorf("build trusted HTTP helper: %w: %s; check the local Go image and increase the memory limit if needed", helperErr, firstLine(string(helperResult.Stderr), nil))
	}
	for _, side := range sides {
		buildCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		buildErr := buildHTTPService(buildCtx, engine, docker, side.config, side.source, side.output, helperBin)
		cancel()
		if buildErr != nil {
			return report, buildErr
		}
	}
	networkCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	network, err := engine.createHTTPNetwork(networkCtx)
	cancel()
	if err != nil {
		return report, err
	}
	defer func() { err = errors.Join(err, engine.removeHTTPNetwork(network)) }()
	runSide := func(side httpPreparedSide, execute func(string) error) error {
		return withHTTPService(ctx, engine, network, side.source, side.output, side.config, func(name string) error {
			readyCtx, cancel := context.WithTimeout(ctx, profile.StartupTimeout)
			readyErr := waitHTTPReady(readyCtx, engine, docker, network, helperBin, side.config, profile.RequestTimeout)
			cancel()
			if readyErr != nil {
				return readyErr
			}
			return execute(name)
		})
	}
	probeBodies := make([][]byte, 2)
	for i, side := range sides {
		index, side := i, side
		err := runSide(side, func(_ string) error {
			probeCtx, cancel := context.WithTimeout(ctx, profile.RequestTimeout+30*time.Second)
			defer cancel()
			result, _, err := runHTTPLoad(probeCtx, engine, docker, network, helperBin, "", httpLoadRequest{
				URL:    "http://service:" + strconv.Itoa(side.config.Port) + profile.Request.Path,
				Method: profile.Request.Method, Headers: profile.Request.Headers, Body: body,
				ExpectedStatus: profile.Request.ExpectedStatus, Comparison: profile.Request.Comparison,
				RequiredHeaders: profile.Request.RequiredHeaders, Probe: true, Concurrency: 1,
				RequestTimeout: int64(profile.RequestTimeout), MaxResponseBytes: 64 << 10,
			})
			if err != nil {
				return err
			}
			if result.ObservedStatus != profile.Request.ExpectedStatus || !result.ObservedHeadersMatch {
				return errors.New("HTTP correctness probe did not match the expected status or required headers")
			}
			probeBodies[index] = result.ObservedBody
			return nil
		})
		if err != nil {
			report.Correctness = "FAILED"
			return report, fmt.Errorf("HTTP correctness probe failed: %w", err)
		}
	}
	baselineKey, baseErr := workloadOutputKey(probeBodies[0], profile.Request.Comparison)
	candidateKey, candidateErr := workloadOutputKey(probeBodies[1], profile.Request.Comparison)
	if baseErr != nil || candidateErr != nil || baselineKey != candidateKey {
		report.Correctness = "FAILED"
		return report, errors.New("HTTP response bodies differ or are invalid; correctness failed and no performance verdict is possible")
	}
	report.Correctness = "PASSED_FOR_REQUEST"
	cpus, err := strconv.ParseFloat(profile.GeneratorCPUs, 64)
	if err != nil || cpus <= 0 {
		return report, errors.New("invalid HTTP CPU limit")
	}
	for _, concurrency := range profile.Concurrency {
		trials := make([]HTTPTrial, 0, profile.Repetitions)
		for i := 0; i < profile.Repetitions; i++ {
			var pair [2]HTTPMeasurement
			for j := 0; j < 2; j++ {
				index := (i + j) % 2
				side := sides[index]
				var warmupMismatch bool
				err := runSide(side, func(service string) error {
					loadCtx, cancel := context.WithTimeout(ctx, profile.Warmup+profile.Duration+profile.RequestTimeout+30*time.Second)
					defer cancel()
					result, resources, err := runHTTPLoad(loadCtx, engine, docker, network, helperBin, service, httpLoadRequest{
						URL:    "http://service:" + strconv.Itoa(side.config.Port) + profile.Request.Path,
						Method: profile.Request.Method, Headers: profile.Request.Headers, Body: body,
						ExpectedStatus: profile.Request.ExpectedStatus, ExpectedBody: probeBodies[0],
						Comparison: profile.Request.Comparison, RequiredHeaders: profile.Request.RequiredHeaders,
						Warmup: int64(profile.Warmup), Duration: int64(profile.Duration), Concurrency: concurrency,
						RequestTimeout: int64(profile.RequestTimeout), MaxResponseBytes: 64 << 10,
					})
					pair[index] = httpMeasurement(result, cpus)
					pair[index].Resources = resources
					warmupMismatch = result.Warmup.Mismatches > 0 || result.Warmup.StatusErrors > 0
					return err
				})
				if err != nil {
					trials = append(trials, HTTPTrial{Baseline: pair[0], Candidate: pair[1]})
					if warmupMismatch || pair[index].Mismatches > 0 || pair[index].StatusErrors > 0 {
						report.Correctness = "FAILED"
						suppressHTTPVerdicts(&report)
					}
					incomplete := DecideHTTP(concurrency, trials)
					incomplete.Verdict = httpInconclusive
					incomplete.Reason = "A trial failed or was incomplete; inspect its error, timeout and mismatch counts."
					report.Results = append(report.Results, incomplete)
					return report, fmt.Errorf("HTTP measurement was incomplete; no speedup is claimed: %w", err)
				}
			}
			trials = append(trials, HTTPTrial{Baseline: pair[0], Candidate: pair[1]})
			if pair[0].Mismatches > 0 || pair[1].Mismatches > 0 ||
				pair[0].StatusErrors > 0 || pair[1].StatusErrors > 0 {
				report.Correctness = "FAILED"
				report.Results = append(report.Results, DecideHTTP(concurrency, trials))
				suppressHTTPVerdicts(&report)
				return report, errors.New("HTTP response mismatch during measurement; correctness failed and no speedup is claimed")
			}
		}
		report.Results = append(report.Results, DecideHTTP(concurrency, trials))
	}
	return report, nil
}

func suppressHTTPVerdicts(report *HTTPReport) {
	for i := range report.Results {
		report.Results[i].Verdict = httpInconclusive
		report.Results[i].Reason = "A correctness mismatch invalidated the comparison."
	}
}

func httpMeasurement(result httpLoadResult, cpus float64) HTTPMeasurement {
	m := HTTPMeasurement{
		Attempts: result.Total, Successes: result.Successes, Failures: result.Failures,
		Timeouts: result.Timeouts, Mismatches: result.Mismatches, StatusErrors: result.StatusErrors,
		DurationNS: result.DurationNS, LatencyCount: result.LatencyHistogram.Count,
		P50NS: result.LatencyHistogram.P50NS, P95NS: result.LatencyHistogram.P95NS, P99NS: result.LatencyHistogram.P99NS,
	}
	if m.DurationNS > 0 {
		m.TotalRPS = float64(m.Attempts) * 1e9 / float64(m.DurationNS)
		m.SuccessfulRPS = float64(m.Successes) * 1e9 / float64(m.DurationNS)
		if result.MeasuredCPUUsageNS != nil && result.CPUUsageSource == "cgroup_v2" {
			fraction := float64(*result.MeasuredCPUUsageNS) / (float64(m.DurationNS) * cpus)
			m.GeneratorCPU = &fraction
			m.GeneratorLimited = fraction >= 0.85
		}
	}
	return m
}
