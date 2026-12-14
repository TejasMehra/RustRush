package rustrush

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

func localDockerEnvironment() []string {
	var result []string
	for _, value := range dockerEnvironment() {
		if !strings.HasPrefix(value, "DOCKER_HOST=") && !strings.HasPrefix(value, "DOCKER_CONTEXT=") {
			result = append(result, value)
		}
	}
	return result
}

func isLocalDockerEndpoint(endpoint string) bool {
	lower := strings.ToLower(endpoint)
	return !strings.ContainsAny(endpoint, "\r\n\x00") &&
		(strings.HasPrefix(lower, "unix:///") || strings.HasPrefix(lower, "npipe:////./pipe/"))
}

// Pin a local endpoint before providing Docker with source or input mounts.
func localDockerEndpoint(ctx context.Context, docker string, timeout time.Duration) (string, error) {
	if os.Getenv("DOCKER_HOST") != "" {
		return "", errors.New("DOCKER_HOST overrides are not allowed for workload comparisons; select a local Docker context instead")
	}
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	command := exec.CommandContext(probeCtx, docker, "context", "inspect", "--format", "{{.Endpoints.docker.Host}}")
	command.Env = dockerEnvironment()
	output := boundedCapture{limit: 4096}
	command.Stdout, command.Stderr = &output, &output
	if err := command.Run(); err != nil {
		if probeCtx.Err() != nil {
			return "", fmt.Errorf("inspect Docker context: %w", probeCtx.Err())
		}
		return "", fmt.Errorf("inspect Docker context: %w: %s", err, firstLine(output.buffer.String(), nil))
	}
	endpoint := strings.TrimSpace(output.buffer.String())
	if output.excess || !isLocalDockerEndpoint(endpoint) {
		return "", errors.New("workload comparisons require a local Unix socket or local Windows named-pipe Docker context; remote daemons are refused")
	}
	return endpoint, nil
}

func localDockerExec(docker, endpoint string) containerExecFn {
	return func(ctx context.Context, args []string) (string, string, error) {
		command := exec.CommandContext(ctx, docker, append([]string{"--host", endpoint}, args...)...)
		command.Env = localDockerEnvironment()
		stdout, stderr := boundedCapture{limit: 8192}, boundedCapture{limit: 8192}
		command.Stdout, command.Stderr = &stdout, &stderr
		err := command.Run()
		if stdout.excess || stderr.excess {
			err = errors.Join(err, errors.New("Docker control output exceeded its limit"))
		}
		return stdout.buffer.String(), stderr.buffer.String(), err
	}
}
