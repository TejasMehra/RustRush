package rustrush

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

var assessmentAIRustErrorCode = regexp.MustCompile(`(?m)^error\[(E[0-9]{4})\]:`)

func assessmentAICompilerFeedback(stderr []byte) string {
	if match := assessmentAIRustErrorCode.FindSubmatch(stderr); len(match) == 2 {
		return "The previous candidate did not compile (Rust " + string(match[1]) + ")."
	}
	return "The previous candidate did not compile."
}

func assessmentAIDevelopmentInput(heldOut []byte) ([]byte, error) {
	reader := bytes.NewReader(heldOut)
	var count int
	if _, err := fmt.Fscan(reader, &count); err != nil || count < 0 || count > 14 {
		return nil, errors.New("invalid held-out assessment input")
	}
	existing := make(map[string]bool, count)
	for i := 0; i < count; i++ {
		var length int
		if _, err := fmt.Fscan(reader, &length); err != nil || length < 0 || length > 1000 {
			return nil, errors.New("invalid held-out assessment input")
		}
		var key strings.Builder
		for j := 0; j < length; j++ {
			var value int64
			if _, err := fmt.Fscan(reader, &value); err != nil {
				return nil, errors.New("invalid held-out assessment input")
			}
			fmt.Fprintf(&key, "%d,", value)
		}
		existing[key.String()] = true
	}
	development := make([][3]int64, 0, 2)
	for i := int64(2); i < 64 && len(development) < 2; i++ {
		values := [3]int64{i, -i - 1, i*2 + 1}
		key := fmt.Sprintf("%d,%d,%d,", values[0], values[1], values[2])
		if !existing[key] {
			development = append(development, values)
		}
	}
	if len(development) != 2 {
		return nil, errors.New("cannot choose distinct AI development cases")
	}
	var result strings.Builder
	fmt.Fprintln(&result, len(development))
	for _, values := range development {
		fmt.Fprintln(&result, len(values))
		for _, value := range values {
			fmt.Fprintln(&result, value)
		}
	}
	return []byte(result.String()), nil
}

func assessmentAITextDevelopmentInput(heldOut []byte) ([]byte, error) {
	reader := bytes.NewReader(heldOut)
	var count int
	if _, err := fmt.Fscan(reader, &count); err != nil || count < 1 || count > 15 {
		return nil, errors.New("invalid held-out text assessment input")
	}
	existing := make(map[string]bool, count)
	for i := 0; i < count; i++ {
		var token string
		if _, err := fmt.Fscan(reader, &token); err != nil || !strings.HasPrefix(token, "x") || len(token) > 4097 {
			return nil, errors.New("invalid held-out text assessment input")
		}
		value, err := hex.DecodeString(token[1:])
		if err != nil || !utf8.Valid(value) {
			return nil, errors.New("invalid held-out text assessment input")
		}
		existing[string(value)] = true
	}
	var extra string
	if _, err := fmt.Fscan(reader, &extra); !errors.Is(err, io.EOF) {
		return nil, errors.New("invalid held-out text assessment input")
	}
	development := make([]string, 0, 2)
	for i := 0; i < 64 && len(development) < 2; i++ {
		text := fmt.Sprintf(" \u2003rr-dev-%d\t", i)
		if !existing[text] {
			development = append(development, text)
		}
	}
	if len(development) != 2 {
		return nil, errors.New("cannot choose distinct AI text development cases")
	}
	var result strings.Builder
	fmt.Fprintln(&result, len(development))
	for _, text := range development {
		fmt.Fprintln(&result, "x"+hex.EncodeToString([]byte(text)))
	}
	return []byte(result.String()), nil
}

func (runtime *assessmentRuntime) validateAIDevelopment(ctx context.Context, experiment assessmentExperiment) (string, error) {
	var input []byte
	var err error
	if experiment.text {
		input, err = assessmentAITextDevelopmentInput(experiment.input)
	} else {
		input, err = assessmentAIDevelopmentInput(experiment.input)
	}
	if err != nil {
		return "", err
	}
	for _, file := range []struct {
		name string
		data []byte
	}{{experiment.baselineName, experiment.baseline}, {"candidate.rs", experiment.candidate}} {
		if err := os.WriteFile(filepath.Join(runtime.tools, file.name), file.data, 0o600); err != nil {
			return "", fmt.Errorf("prepare AI development validation: %w", err)
		}
	}
	build, err := runtime.run(ctx, DefaultContainerRustImage,
		[]string{"sh", "-c", `if rustc --edition=2021 -C opt-level=3 /rr/tools/candidate.rs -o /tmp/candidate; then
printf S
cat /tmp/candidate
else
printf F
fi`},
		nil, true, 16<<20)
	if err != nil {
		return "", fmt.Errorf("compile AI development candidate: %w", err)
	}
	if len(build.Stdout) == 1 && build.Stdout[0] == 'F' {
		if bytes.Contains(build.Stderr, []byte("error:")) || assessmentAIRustErrorCode.Match(build.Stderr) {
			return assessmentAICompilerFeedback(build.Stderr), nil
		}
		return "", errors.New("AI development compiler failed without a compiler diagnostic")
	}
	if len(build.Stdout) < 2 || build.Stdout[0] != 'S' {
		return "", errors.New("AI development compilation produced an empty binary")
	}
	if err := os.WriteFile(filepath.Join(runtime.tools, "candidate"), build.Stdout[1:], 0o700); err != nil {
		return "", fmt.Errorf("save AI development candidate: %w", err)
	}
	if experiment.ready {
		if err := runtime.buildBinary(ctx, DefaultContainerGoImage,
			"go build -buildvcs=false -o /tmp/timer /rr/tools/timer.go && cat /tmp/timer", "timer"); err != nil {
			return "", fmt.Errorf("build AI development readiness timer: %w", err)
		}
	}
	run := func(image string, command []string) (workloadExecution, error) {
		if !experiment.ready {
			return runtime.run(ctx, image, command, input, false, 32<<10)
		}
		timerCommand := append([]string{"/rr/tools/timer", "--ready"}, command...)
		result, err := runtime.run(ctx, image, timerCommand, input, false, 32<<10)
		if err != nil {
			return workloadExecution{}, err
		}
		timed, _, err := parseWorkloadTimer(result.Stdout)
		return timed, err
	}
	baseline, err := run(runtime.baselineImage, experiment.baselineCommand)
	if err != nil {
		detail := strings.TrimSpace(string(baseline.Stderr))
		if detail != "" {
			return "", fmt.Errorf("run original function on AI development cases: %s: %w", firstLine(detail, nil), err)
		}
		return "", fmt.Errorf("run original function on AI development cases: %w", err)
	}
	candidate, err := run(DefaultContainerRustImage, []string{"/rr/tools/candidate"})
	if err != nil {
		return "", fmt.Errorf("run AI development candidate: %w", err)
	}
	if !bytes.Equal(baseline.Stdout, candidate.Stdout) {
		return "The previous candidate disagreed with the original on development cases.", nil
	}
	return "", nil
}
