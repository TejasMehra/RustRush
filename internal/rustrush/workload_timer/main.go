package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"
)

const outputLimit = 8 << 10

type capture struct {
	buffer bytes.Buffer
	excess bool
}

func (c *capture) Write(data []byte) (int, error) {
	n := len(data)
	remaining := outputLimit - c.buffer.Len()
	if n > remaining {
		c.excess = true
	}
	if remaining > 0 {
		if len(data) > remaining {
			data = data[:remaining]
		}
		_, _ = c.buffer.Write(data)
	}
	return n, nil
}

type result struct {
	DurationNS     int64  `json:"duration_ns"`
	ResolutionNS   uint64 `json:"resolution_ns"`
	StdoutBase64   string `json:"stdout_base64"`
	StderrBase64   string `json:"stderr_base64"`
	StdoutExceeded bool   `json:"stdout_exceeded"`
	StderrExceeded bool   `json:"stderr_exceeded"`
	ExitCode       int    `json:"exit_code"`
	ExecutionError string `json:"execution_error"`
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "a workload executable is required")
		os.Exit(2)
	}
	resolution := clockResolution()
	if resolution == 0 {
		fmt.Fprintln(os.Stderr, "monotonic clock resolution could not be measured")
		os.Exit(1)
	}
	command := exec.Command(os.Args[1], os.Args[2:]...)
	command.Stdin = os.Stdin
	stdout, stderr := &capture{}, &capture{}
	command.Stdout, command.Stderr = stdout, stderr
	start := time.Now()
	err := command.Run()
	duration := time.Since(start)
	result := result{
		DurationNS: duration.Nanoseconds(), ResolutionNS: resolution,
		StdoutBase64:   base64.StdEncoding.EncodeToString(stdout.buffer.Bytes()),
		StderrBase64:   base64.StdEncoding.EncodeToString(stderr.buffer.Bytes()),
		StdoutExceeded: stdout.excess, StderrExceeded: stderr.excess, ExitCode: -1,
	}
	if command.ProcessState != nil {
		result.ExitCode = command.ProcessState.ExitCode()
	}
	if err != nil {
		var exitError *exec.ExitError
		if !errors.As(err, &exitError) {
			result.ExecutionError = err.Error()
		}
	}
	if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func clockResolution() uint64 {
	var best time.Duration
	previous := time.Now()
	for i := 0; i < 10000; i++ {
		current := time.Now()
		if delta := current.Sub(previous); delta > 0 && (best == 0 || delta < best) {
			best = delta
		}
		previous = current
	}
	if best <= 0 {
		return 0
	}
	return uint64(best)
}
