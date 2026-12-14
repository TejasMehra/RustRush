package rustrush

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"time"
)

// Build outputs stay in a size-limited tmpfs until the trusted helper archives
// them. The service never receives a writable host directory.
func buildHTTPService(ctx context.Context, engine *containerEngine, docker string, side HTTPSide, source, output, helper string) (err error) {
	if len(side.Build) == 0 {
		return nil
	}
	name, err := newContainerName()
	if err != nil {
		return err
	}
	spec := containerSpec{
		Name: name, Image: side.Image, User: engine.user, Config: engine.config,
		Workdir: containerSrc, TmpfsExec: true,
		Mounts: []containerMount{{source, containerSrc, true}, {helper, "/rr/helper", true}},
		Env: []string{"HOME=/tmp", "TMPDIR=/tmp", "GOCACHE=/tmp/gocache", "GOPROXY=off",
			"GOTOOLCHAIN=local", "GOTELEMETRY=off", "CGO_ENABLED=0", "GOWORK=off", "GOMAXPROCS=2", "GOFLAGS=-p=1",
			"CARGO_TARGET_DIR=/rr/out", "CARGO_NET_OFFLINE=true"},
		Command: []string{"infinity"},
	}
	args, err := containerArgs(spec)
	if err != nil {
		return err
	}
	args = append(args[:1], append([]string{
		"--detach", "--entrypoint", "sleep", "--log-driver", "none",
		"--label", "io.rustrush.http-session=" + name,
		"--tmpfs", "/rr/out:rw,nosuid,exec,size=512m,mode=1777",
	}, args[1:]...)...)
	defer func() { err = errors.Join(err, engine.removeHTTPContainer(name)) }()
	_, stderr, err := engine.exec(ctx, args)
	if err != nil {
		return fmt.Errorf("start restricted HTTP build container: %s", firstLine(stderr, err))
	}
	_, stderr, err = engine.exec(ctx, append([]string{"exec", name}, side.Build...))
	if err != nil {
		return fmt.Errorf("HTTP service build failed: %s; check the configured build command and offline dependencies", firstLine(stderr, err))
	}
	command := exec.CommandContext(ctx, docker, "--host", engine.localHost, "exec", name, "/rr/helper/http-load", "--archive", "/rr/out")
	command.Env = localDockerEnvironment()
	command.WaitDelay = 5 * time.Second
	stderrOutput := boundedCapture{limit: 8192}
	command.Stderr = &stderrOutput
	stdout, err := command.StdoutPipe()
	if err != nil {
		return fmt.Errorf("prepare HTTP artifact stream: %w", err)
	}
	if err := command.Start(); err != nil {
		return fmt.Errorf("start HTTP artifact stream: %w", err)
	}
	extractErr := extractHTTPArtifacts(stdout, output)
	closeErr := stdout.Close()
	waitErr := command.Wait()
	var sizeErr error
	if stderrOutput.excess {
		sizeErr = errors.New("artifact helper diagnostics exceeded the output limit")
	}
	if err := errors.Join(extractErr, closeErr, waitErr, sizeErr); err != nil {
		return fmt.Errorf("extract HTTP build artifacts: %w", err)
	}
	return nil
}
