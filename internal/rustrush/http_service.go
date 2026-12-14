package rustrush

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"time"
)

type httpLoadRequest struct {
	URL              string            `json:"url"`
	Method           string            `json:"method"`
	Headers          map[string]string `json:"headers,omitempty"`
	Body             []byte            `json:"body"`
	ExpectedStatus   int               `json:"expected_status"`
	ExpectedBody     []byte            `json:"expected_body"`
	Comparison       string            `json:"comparison"`
	RequiredHeaders  map[string]string `json:"required_headers,omitempty"`
	Warmup           int64             `json:"warmup"`
	Duration         int64             `json:"duration"`
	Concurrency      int               `json:"concurrency"`
	RequestTimeout   int64             `json:"request_timeout"`
	MaxResponseBytes int               `json:"max_response_bytes"`
	Probe            bool              `json:"probe"`
}

type httpLoadResult struct {
	Total        uint64 `json:"total"`
	Successes    uint64 `json:"successes"`
	Failures     uint64 `json:"failures"`
	Timeouts     uint64 `json:"timeouts"`
	Mismatches   uint64 `json:"mismatches"`
	StatusErrors uint64 `json:"status_errors"`
	Warmup       struct {
		Mismatches   uint64 `json:"mismatches"`
		StatusErrors uint64 `json:"status_errors"`
	} `json:"warmup"`
	DurationNS       int64 `json:"duration_ns"`
	LatencyHistogram struct {
		Count uint64 `json:"count"`
		P50NS int64  `json:"p50_ns"`
		P95NS int64  `json:"p95_ns"`
		P99NS int64  `json:"p99_ns"`
	} `json:"latency_histogram"`
	ObservedStatus       int    `json:"observed_status"`
	ObservedBody         []byte `json:"observed_body"`
	ObservedHeadersMatch bool   `json:"observed_headers_match"`
	Error                string `json:"error"`
	StartupError         string `json:"startup_error"`
	MeasuredError        string `json:"measured_error"`
	MeasuredCPUUsageNS   *int64 `json:"measured_cpu_usage_ns"`
	CPUUsageSource       string `json:"cpu_usage_source"`
}

func runHTTPLoad(ctx context.Context, engine *containerEngine, docker, network, helper, service string, request httpLoadRequest) (result httpLoadResult, resources *HTTPResources, err error) {
	name, err := newContainerName()
	if err != nil {
		return result, nil, err
	}
	generatorConfig := engine.httpGeneratorConfig
	if generatorConfig.CPUs == "" {
		generatorConfig = engine.config
	}
	spec := containerSpec{
		Name: name, Image: engine.httpHelperID, User: engine.user, Config: generatorConfig,
		Workdir: "/tmp", Mounts: []containerMount{{helper, "/rr/helper", true}},
		Command: []string{"/rr/helper/http-load"},
	}
	args, err := httpContainerArgs(spec, network, false)
	if err != nil {
		return result, nil, err
	}
	args = append(args[:1], append([]string{"--interactive"}, args[1:]...)...)
	input, err := json.Marshal(request)
	if err != nil {
		return result, nil, fmt.Errorf("encode HTTP load request: %w", err)
	}
	command := exec.CommandContext(ctx, docker, append([]string{"--host", engine.localHost}, args...)...)
	command.Env = localDockerEnvironment()
	command.Stdin = bytes.NewReader(input)
	command.WaitDelay = 5 * time.Second
	stdout, stderr := boundedCapture{limit: 256 << 10}, boundedCapture{limit: 8192}
	command.Stdout, command.Stderr = &stdout, &stderr
	if service != "" && !request.Probe {
		monitor := startHTTPResourceMonitor(ctx, engine.localHost, service)
		command.Stderr = io.MultiWriter(&stderr, &httpPhaseWriter{monitor: monitor})
		defer func() {
			measurement := monitor.finish()
			resources = &measurement
		}()
	}
	runErr := command.Run()
	if runErr != nil || ctx.Err() != nil {
		cleanupErr := engine.removeHTTPContainer(name)
		if ctx.Err() != nil {
			return result, nil, errors.Join(ctx.Err(), cleanupErr)
		}
		return result, nil, errors.Join(errors.New("trusted HTTP load generator failed; check Docker and service availability"), cleanupErr)
	}
	if stdout.excess || stderr.excess {
		return result, nil, errors.New("HTTP load generator output exceeded its limit")
	}
	decoder := json.NewDecoder(bytes.NewReader(stdout.buffer.Bytes()))
	if err := decoder.Decode(&result); err != nil {
		return result, nil, errors.New("HTTP load generator returned invalid evidence")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return result, nil, errors.New("HTTP load generator returned trailing data")
	}
	if result.Error != "" || result.StartupError != "" || result.MeasuredError != "" {
		return result, nil, errors.New("HTTP load generator reported a request, warmup, or measurement failure")
	}
	return result, nil, nil
}

func withHTTPService(ctx context.Context, engine *containerEngine, network, source, output string, side HTTPSide, run func(string) error) (err error) {
	name, err := newContainerName()
	if err != nil {
		return err
	}
	spec := containerSpec{
		Name: name, Image: side.Image, User: engine.user, Config: engine.config,
		Workdir: containerSrc,
		Mounts:  []containerMount{{source, containerSrc, true}, {output, containerOut, true}},
		Env: []string{"HOME=/tmp", "TMPDIR=/tmp", "GOPROXY=off", "GOTOOLCHAIN=local",
			"GOTELEMETRY=off", "CARGO_NET_OFFLINE=true"},
		Command: side.Run,
	}
	args, err := httpContainerArgs(spec, network, true)
	if err != nil {
		return err
	}
	args = append(args[:1], append([]string{"--detach"}, args[1:]...)...)
	defer func() { err = errors.Join(err, engine.removeHTTPContainer(name)) }()
	_, stderr, err := engine.exec(ctx, args)
	if err != nil {
		return fmt.Errorf("start HTTP service container: %s; check the configured run command", firstLine(stderr, err))
	}
	return run(name)
}

func waitHTTPReady(ctx context.Context, engine *containerEngine, docker, network, helper string, side HTTPSide, requestTimeout time.Duration) error {
	var lastErr error
	for {
		request := httpLoadRequest{
			URL:    "http://service:" + strconv.Itoa(side.Port) + side.ReadinessPath,
			Method: "GET", Probe: true, Concurrency: 1, RequestTimeout: int64(requestTimeout),
			MaxResponseBytes: 64 << 10,
		}
		result, _, err := runHTTPLoad(ctx, engine, docker, network, helper, "", request)
		if err == nil && result.ObservedStatus >= 200 && result.ObservedStatus < 300 {
			return nil
		}
		lastErr = err
		select {
		case <-ctx.Done():
			return errors.Join(errors.New("HTTP service readiness timed out; check the listening port and readiness path"), ctx.Err(), lastErr)
		case <-time.After(200 * time.Millisecond):
		}
	}
}
