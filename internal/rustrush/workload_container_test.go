package rustrush

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestBoundedCapture(t *testing.T) {
	capture := boundedCapture{limit: 4}
	for _, part := range []string{"abc", "def", "ghi"} {
		n, err := capture.Write([]byte(part))
		if err != nil || n != len(part) {
			t.Fatalf("write returned %d, %v", n, err)
		}
	}
	if !capture.excess || !bytes.Equal(capture.buffer.Bytes(), []byte("abcd")) {
		t.Fatalf("unexpected capture: %q, excess=%v", capture.buffer.Bytes(), capture.excess)
	}
}

func TestWorkloadContainerIntegration(t *testing.T) {
	if os.Getenv("RUSTRUSH_TEST_WORKLOAD_CONTAINER") != "1" {
		t.Skip("set RUSTRUSH_TEST_WORKLOAD_CONTAINER=1 to run the Docker integration test")
	}
	docker, err := exec.LookPath("docker")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	engine, err := newContainerEngine(ctx, ContainerConfig{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	spec := containerSpec{Image: engine.config.GoImage, Workdir: "/tmp", Command: []string{"/bin/cat"}}
	input := []byte("{\"input\":true}\n")
	result, err := engine.runWorkloadContainer(ctx, docker, spec, input)
	if err != nil || !bytes.Equal(result.Stdout, input) || result.ExitCode != 0 || result.DurationNS == 0 {
		t.Fatalf("stdin roundtrip failed: %+v, %v", result, err)
	}
	spec.Command = []string{"/usr/bin/head", "-c", "100000", "/dev/zero"}
	result, err = engine.runWorkloadContainer(ctx, docker, spec, nil)
	if err == nil || !strings.Contains(err.Error(), "output exceeded") || len(result.Stdout) != maxWorkloadOutputBytes {
		t.Fatalf("large output was not bounded: stdout=%d err=%v", len(result.Stdout), err)
	}
	spec.Command = []string{"/bin/false"}
	result, err = engine.runWorkloadContainer(ctx, docker, spec, nil)
	if err == nil || result.ExitCode != 1 {
		t.Fatalf("nonzero exit not captured: exit=%d err=%v", result.ExitCode, err)
	}
	spec.Command = []string{"/bin/sleep", "30"}
	originalExec := engine.exec
	var removed string
	engine.exec = func(ctx context.Context, args []string) (string, string, error) {
		if len(args) == 3 && args[0] == "rm" && args[1] == "--force" {
			removed = args[2]
		}
		return originalExec(ctx, args)
	}
	timeoutCtx, timeoutCancel := context.WithTimeout(ctx, 3*time.Second)
	defer timeoutCancel()
	_, err = engine.runWorkloadContainer(timeoutCtx, docker, spec, nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout was not recorded: %v", err)
	}
	if removed == "" {
		t.Fatal("timed-out container was not cleaned up")
	}
	if _, _, err := originalExec(ctx, []string{"inspect", removed}); err == nil {
		t.Fatalf("timed-out container %s still exists", removed)
	}
}
