package rustrush

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const maxWorkloadOutputBytes = 8 << 10

type boundedCapture struct {
	buffer bytes.Buffer
	limit  int
	excess bool
}

func (capture *boundedCapture) Write(data []byte) (int, error) {
	n := len(data)
	remaining := capture.limit - capture.buffer.Len()
	if remaining < n {
		capture.excess = true
	}
	if remaining > 0 {
		if remaining < n {
			data = data[:remaining]
		}
		_, _ = capture.buffer.Write(data)
	}
	return n, nil
}

type workloadExecution struct {
	Stdout     []byte
	Stderr     []byte
	ExitCode   int
	DurationNS uint64
}

// runWorkloadContainer sends stdin directly to Docker without invoking a shell.
// Timeout cleanup uses a separate context because the run context has expired.
func (engine *containerEngine) runWorkloadContainer(ctx context.Context, dockerPath string, spec containerSpec, input []byte) (workloadExecution, error) {
	return engine.runWorkloadContainerLimit(ctx, dockerPath, spec, input, maxWorkloadOutputBytes)
}

func (engine *containerEngine) runWorkloadContainerLimit(ctx context.Context, dockerPath string, spec containerSpec, input []byte, outputLimit int) (workloadExecution, error) {
	name, err := newContainerName()
	if err != nil {
		return workloadExecution{}, err
	}
	spec.Name, spec.User, spec.Config = name, engine.user, engine.config
	args, err := containerArgs(spec)
	if err != nil {
		return workloadExecution{}, err
	}
	args = append(args[:1], append([]string{"--interactive"}, args[1:]...)...)
	if engine.localHost != "" {
		args = append([]string{"--host", engine.localHost}, args...)
	}
	command := exec.CommandContext(ctx, dockerPath, args...)
	command.Env = dockerEnvironment()
	if engine.localHost != "" {
		command.Env = localDockerEnvironment()
	}
	command.Stdin = bytes.NewReader(input)
	command.WaitDelay = 5 * time.Second
	stdout := boundedCapture{limit: outputLimit}
	stderr := boundedCapture{limit: outputLimit}
	command.Stdout, command.Stderr = &stdout, &stderr
	start := time.Now()
	runErr := command.Run()
	result := workloadExecution{
		Stdout: stdout.buffer.Bytes(), Stderr: stderr.buffer.Bytes(),
		ExitCode: -1, DurationNS: uint64(time.Since(start).Nanoseconds()),
	}
	if command.ProcessState != nil {
		result.ExitCode = command.ProcessState.ExitCode()
	}
	if ctx.Err() != nil || runErr != nil {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, cleanupStderr, cleanupErr := engine.exec(cleanupCtx, []string{"rm", "--force", name})
		if cleanupErr != nil && strings.Contains(cleanupStderr, "No such container") {
			cleanupErr = nil
		} else if cleanupErr != nil {
			cleanupErr = fmt.Errorf("remove workload container %s: %w: %s", name, cleanupErr, firstLine(cleanupStderr, nil))
		}
		if ctx.Err() != nil {
			return result, errors.Join(ctx.Err(), cleanupErr)
		}
		return result, errors.Join(fmt.Errorf("workload container exited with code %d: %w", result.ExitCode, runErr), cleanupErr)
	}
	if stdout.excess || stderr.excess {
		return result, fmt.Errorf("workload output exceeded the %d-byte stdout or stderr limit", outputLimit)
	}
	return result, nil
}
