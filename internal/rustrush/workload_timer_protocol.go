package rustrush

import (
	"bytes"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
)

//go:embed workload_timer/main.go
var workloadTimerSource []byte

func parseWorkloadTimer(data []byte) (workloadExecution, uint64, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return workloadExecution{}, 0, errors.New("invalid workload timer response")
	}
	fields := make(map[string]json.RawMessage)
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return workloadExecution{}, 0, errors.New("invalid workload timer field")
		}
		key, ok := token.(string)
		if !ok {
			return workloadExecution{}, 0, errors.New("invalid workload timer field name")
		}
		if _, exists := fields[key]; exists {
			return workloadExecution{}, 0, fmt.Errorf("duplicate workload timer field %q", key)
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return workloadExecution{}, 0, fmt.Errorf("invalid workload timer field %q: %w", key, err)
		}
		fields[key] = value
	}
	if token, err = decoder.Token(); err != nil || token != json.Delim('}') {
		return workloadExecution{}, 0, errors.New("invalid workload timer object")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return workloadExecution{}, 0, errors.New("trailing data in workload timer response")
	}
	keys := []string{"duration_ns", "resolution_ns", "stdout_base64", "stderr_base64", "stdout_exceeded", "stderr_exceeded", "exit_code", "execution_error"}
	if len(fields) != len(keys) {
		return workloadExecution{}, 0, errors.New("workload timer response has missing or unknown fields")
	}
	var duration int64
	var resolution uint64
	var stdout, stderr, executionError *string
	var stdoutExceeded, stderrExceeded *bool
	var exitCode *int
	targets := []any{&duration, &resolution, &stdout, &stderr, &stdoutExceeded, &stderrExceeded, &exitCode, &executionError}
	for i, key := range keys {
		if fields[key] == nil || json.Unmarshal(fields[key], targets[i]) != nil {
			return workloadExecution{}, 0, fmt.Errorf("invalid workload timer field %q", key)
		}
	}
	if duration <= 0 || resolution == 0 || resolution > math.MaxInt64 || stdout == nil || stderr == nil ||
		stdoutExceeded == nil || stderrExceeded == nil || exitCode == nil || executionError == nil {
		return workloadExecution{}, 0, errors.New("invalid workload timer values")
	}
	out, outErr := base64.StdEncoding.DecodeString(*stdout)
	errOut, errErr := base64.StdEncoding.DecodeString(*stderr)
	if outErr != nil || errErr != nil || len(out) > maxWorkloadOutputBytes || len(errOut) > maxWorkloadOutputBytes {
		return workloadExecution{}, 0, errors.New("invalid or oversized workload timer output")
	}
	result := workloadExecution{Stdout: out, Stderr: errOut, ExitCode: *exitCode, DurationNS: uint64(duration)}
	if *stdoutExceeded || *stderrExceeded {
		return result, resolution, fmt.Errorf("workload output exceeded the %d-byte stdout or stderr limit", maxWorkloadOutputBytes)
	}
	if *exitCode != 0 || *executionError != "" {
		return result, resolution, fmt.Errorf("workload exited with code %d: %s", *exitCode, *executionError)
	}
	return result, resolution, nil
}
