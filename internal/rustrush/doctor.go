package rustrush

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// ToolState is the beginner-facing state of one dependency.
type ToolState string

const (
	ToolReady       ToolState = "ready"
	ToolNotFound    ToolState = "not_found"
	ToolNeedsNewer  ToolState = "needs_newer_version"
	ToolCouldNotRun ToolState = "could_not_run"
)

// ToolStatus is the result of checking one dependency. Detail holds the
// detected version when Ready, or the reason otherwise.
type ToolStatus struct {
	State  ToolState
	Detail string
}

// DoctorReport is the outcome of CheckEnvironment. It is separate from
// Toolchain so the existing Toolchain JSON shape is untouched.
type DoctorReport struct {
	GOOS           string
	Rust           ToolStatus
	Go             ToolStatus
	Python         ToolStatus
	Node           ToolStatus
	Docker         ToolStatus
	DockerEndpoint ToolStatus
	DockerDaemon   ToolStatus
	DockerImages   map[string]ToolStatus
	HTTPIsolation  ToolStatus
}

// DoctorProbe lets tests replace the host lookups.
type DoctorProbe struct {
	LookPath           func(string) (string, error)
	Run                func(ctx context.Context, path string, args ...string) (string, error)
	GOOS               string
	GOARCH             string
	DockerHostOverride bool
	CheckHTTPIsolation func(context.Context, string, string) error
	Timeout            time.Duration
	RustTimeout        time.Duration
}

func DefaultDoctorProbe() DoctorProbe {
	probe := DoctorProbe{
		LookPath: exec.LookPath,
		Run: func(ctx context.Context, path string, args ...string) (string, error) {
			output, err := exec.CommandContext(ctx, path, args...).CombinedOutput()
			return string(output), err
		},
		GOOS:               runtime.GOOS,
		GOARCH:             runtime.GOARCH,
		DockerHostOverride: os.Getenv("DOCKER_HOST") != "",
		CheckHTTPIsolation: func(ctx context.Context, docker, endpoint string) error {
			engine := &containerEngine{exec: localDockerExec(docker, endpoint)}
			network, err := engine.createHTTPNetwork(ctx)
			if err != nil {
				return err
			}
			return engine.removeHTTPNetwork(network)
		},
		Timeout: 3 * time.Second,
	}
	if runtime.GOOS == "windows" {
		probe.RustTimeout = 15 * time.Second
	}
	return probe
}

// CheckEnvironment checks every dependency without running user code, starting
// containers, or pulling images.
func CheckEnvironment(probe DoctorProbe) DoctorReport {
	if probe.Timeout <= 0 {
		probe.Timeout = 3 * time.Second
	}
	report := DoctorReport{
		GOOS:   probe.GOOS,
		Rust:   checkRust(probe),
		Go:     checkGo(probe),
		Python: checkPython(probe),
		Node:   checkNode(probe),
		Docker: checkDocker(probe),
	}
	if report.Docker.State == ToolReady {
		checkDoctorDocker(probe, &report)
	}
	return report
}

func checkDoctorDocker(probe DoctorProbe, report *DoctorReport) {
	if probe.DockerHostOverride {
		report.DockerEndpoint = ToolStatus{State: ToolCouldNotRun, Detail: "unset DOCKER_HOST and select a local Docker context"}
		return
	}
	path, err := probe.LookPath("docker")
	if err != nil {
		return
	}
	endpoint, failure := runVersion(probe, path, "context", "inspect", "--format", "{{.Endpoints.docker.Host}}")
	if failure != "" || !isLocalDockerEndpoint(endpoint) {
		report.DockerEndpoint = ToolStatus{State: ToolCouldNotRun, Detail: "local Docker context not verified"}
		return
	}
	report.DockerEndpoint = ToolStatus{State: ToolReady}
	version, failure := runVersion(probe, path, "info", "--format", "{{.ServerVersion}}")
	if failure != "" {
		report.DockerDaemon = ToolStatus{State: ToolCouldNotRun, Detail: failure}
		return
	}
	report.DockerDaemon = ToolStatus{State: ToolReady, Detail: version}
	if probe.CheckHTTPIsolation != nil {
		ctx, cancel := context.WithTimeout(context.Background(), probe.Timeout)
		err := probe.CheckHTTPIsolation(ctx, path, endpoint)
		cancel()
		if err != nil {
			report.HTTPIsolation = ToolStatus{State: ToolCouldNotRun, Detail: fmt.Sprintf("isolated bridge probe failed: %v", err)}
		} else {
			report.HTTPIsolation = ToolStatus{State: ToolReady, Detail: "isolated internal bridge"}
		}
	}
	report.DockerImages = make(map[string]ToolStatus)
	arch := probe.GOARCH
	if arch == "" {
		arch = runtime.GOARCH
	}
	for _, image := range []string{"golang:1.24", "rust:1", "python:3", "node:22"} {
		platform, failure := runVersion(probe, path, "image", "inspect", "--format", "{{.Os}}/{{.Architecture}}", image)
		switch {
		case failure != "":
			report.DockerImages[image] = ToolStatus{State: ToolCouldNotRun, Detail: "image not found or could not be inspected"}
		case platform != "linux/"+arch:
			report.DockerImages[image] = ToolStatus{State: ToolCouldNotRun, Detail: "requires native linux/" + arch}
		default:
			report.DockerImages[image] = ToolStatus{State: ToolReady, Detail: platform}
		}
	}
}

// runVersion runs a version command and returns its trimmed output, or a
// short failure reason.
func runVersion(probe DoctorProbe, path string, args ...string) (string, string) {
	ctx, cancel := context.WithTimeout(context.Background(), probe.Timeout)
	defer cancel()
	output, err := probe.Run(ctx, path, args...)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
			return "", "timed out"
		}
		return "", firstLine(output, err)
	}
	output = strings.TrimSpace(output)
	if output == "" {
		return "", "it printed no version"
	}
	return firstLine(output, nil), ""
}

func checkRust(probe DoctorProbe) ToolStatus {
	path, err := probe.LookPath("rustc")
	if err != nil || path == "" {
		return ToolStatus{State: ToolNotFound}
	}
	if probe.RustTimeout > 0 {
		probe.Timeout = probe.RustTimeout
	}
	version, failure := runVersion(probe, path, "--version")
	if failure != "" {
		return ToolStatus{State: ToolCouldNotRun, Detail: failure}
	}
	return ToolStatus{State: ToolReady, Detail: version}
}

func checkGo(probe DoctorProbe) ToolStatus {
	path, err := probe.LookPath("go")
	if err != nil || path == "" {
		return ToolStatus{State: ToolNotFound}
	}
	version, failure := runVersion(probe, path, "version")
	if failure != "" {
		return ToolStatus{State: ToolCouldNotRun, Detail: failure}
	}
	if fields := strings.Fields(version); len(fields) >= 3 && fields[0] == "go" && fields[1] == "version" {
		version = fields[2]
	}
	return ToolStatus{State: ToolReady, Detail: version}
}

// checkPython inspects only the interpreter that candidate runs would use
// (findPython), so Ready never overstates what a benchmark would do.
func checkPython(probe DoctorProbe) ToolStatus {
	path, err := findPythonFor(probe.GOOS, probe.LookPath)
	if err != nil {
		return ToolStatus{State: ToolNotFound}
	}
	version, failure := runVersion(probe, path, "--version")
	if failure != "" {
		return ToolStatus{State: ToolCouldNotRun, Detail: failure}
	}
	switch {
	case strings.HasPrefix(version, "Python 3."):
		return ToolStatus{State: ToolReady, Detail: version}
	case strings.HasPrefix(version, "Python "):
		return ToolStatus{State: ToolNeedsNewer, Detail: "Python 3 is required; found " + version}
	}
	return ToolStatus{State: ToolCouldNotRun, Detail: "it did not report a Python version"}
}

func checkNode(probe DoctorProbe) ToolStatus {
	path, err := findNode(probe.LookPath)
	if err != nil {
		return ToolStatus{State: ToolNotFound}
	}
	version, failure := runVersion(probe, path, "--version")
	if failure != "" {
		return ToolStatus{State: ToolCouldNotRun, Detail: failure}
	}
	name, parseErr := parseNodeVersion(version)
	if parseErr == nil {
		return ToolStatus{State: ToolReady, Detail: name}
	}
	if nodeVersionPattern.MatchString(version) {
		return ToolStatus{State: ToolNeedsNewer, Detail: fmt.Sprintf("Node.js %d or newer is required; found %s", minNodeMajor, version)}
	}
	return ToolStatus{State: ToolCouldNotRun, Detail: "it did not report a Node.js version"}
}

func checkDocker(probe DoctorProbe) ToolStatus {
	if path, err := probe.LookPath("docker"); err != nil || path == "" {
		return ToolStatus{State: ToolNotFound}
	}
	return ToolStatus{State: ToolReady}
}

// CanCompare reports whether any Rust comparison, including the built-in demo,
// can run. Missing optional runtimes never make this false.
func (r DoctorReport) CanCompare() bool {
	return r.Rust.State == ToolReady
}

// Comparison is one thing the user may want to run.
type Comparison struct {
	Name  string
	Ready bool
	// Fix says what to install when the comparison is unavailable.
	Fix string
}

// Comparisons lists the demo and each baseline language. A comparison is Ready
// only when Rust and, where needed, that language's runtime are Ready. The
// built-in demo uses RustRush itself as its baseline, so it needs only Rust.
func (r DoctorReport) Comparisons() []Comparison {
	rustFix := ""
	if r.Rust.State != ToolReady {
		rustFix = installAdvice("Rust", r.Rust.State, "https://rustup.rs")
	}
	build := func(name string, runtime ToolStatus, runtimeFix string) Comparison {
		var fixes []string
		if rustFix != "" {
			fixes = append(fixes, rustFix)
		}
		if runtimeFix != "" && runtime.State != ToolReady {
			fixes = append(fixes, runtimeFix)
		}
		return Comparison{Name: name, Ready: len(fixes) == 0, Fix: strings.Join(fixes, " and ")}
	}
	pythonFix := installAdvice("Python 3", r.Python.State, "https://www.python.org/downloads/")
	if r.Python.State == ToolCouldNotRun && r.GOOS == "windows" {
		pythonFix += " (on Windows the Microsoft Store \"python\" shortcut can cause this; turn it off under App execution aliases or install Python from python.org)"
	}
	return []Comparison{
		build("Built-in demo", ToolStatus{State: ToolReady}, ""),
		build("Go vs Rust", r.Go, installAdvice("Go", r.Go.State, "https://go.dev/dl/")),
		build("Python vs Rust", r.Python, pythonFix),
		build("Node.js vs Rust", r.Node, installAdvice(fmt.Sprintf("Node.js %d or newer", minNodeMajor), r.Node.State, "https://nodejs.org")),
	}
}

func installAdvice(name string, state ToolState, url string) string {
	if state == ToolCouldNotRun {
		return fmt.Sprintf("repair or reinstall %s from %s", name, url)
	}
	return fmt.Sprintf("install %s from %s", name, url)
}

func (s ToolStatus) text() string {
	switch s.State {
	case ToolReady:
		if s.Detail != "" {
			return "Ready (" + s.Detail + ")"
		}
		return "Ready"
	case ToolNeedsNewer:
		return "Needs newer version (" + s.Detail + ")"
	case ToolCouldNotRun:
		return "Found but could not run (" + s.Detail + ")"
	}
	return "Not found"
}

// RenderDoctor produces the beginner-facing environment check.
func RenderDoctor(r DoctorReport) string {
	var b strings.Builder
	b.WriteString("RustRush environment check\n\n")
	row := func(name, status string) { fmt.Fprintf(&b, "%-16s%s\n", name, status) }
	row("Rust compiler", r.Rust.text())
	row("Go", r.Go.text())
	row("Python", r.Python.text())
	row("Node.js", r.Node.text())
	docker := "Optional - CLI not found (required for Docker comparisons)"
	if r.Docker.State == ToolReady {
		docker = "CLI found"
	}
	row("Docker", docker)
	if r.Docker.State == ToolReady {
		row("Docker context", r.DockerEndpoint.text())
		daemon := "Not checked"
		if r.DockerDaemon.State != "" {
			daemon = r.DockerDaemon.text()
		}
		row("Docker daemon", daemon)
		for _, image := range []string{"golang:1.24", "rust:1", "python:3", "node:22"} {
			if status, ok := r.DockerImages[image]; ok {
				row(image, status.text())
				if status.State != ToolReady {
					fmt.Fprintf(&b, "  Prepare with: docker pull %s\n", image)
				}
			}
		}
		if len(r.DockerImages) == 0 {
			b.WriteString("HTTP images: not checked; verify the local Docker context and daemon first.\n")
		} else {
			for _, demo := range []struct {
				name  string
				image string
			}{{"Go", "golang:1.24"}, {"Python", "python:3"}, {"Node.js", "node:22"}} {
				ready := r.DockerImages["golang:1.24"].State == ToolReady &&
					r.DockerImages["rust:1"].State == ToolReady && r.DockerImages[demo.image].State == ToolReady
				if ready {
					fmt.Fprintf(&b, "HTTP %s: images available; isolation check required at execution.\n", demo.name)
				} else {
					fmt.Fprintf(&b, "HTTP %s: required local images unavailable.\n", demo.name)
				}
			}
		}
		if r.HTTPIsolation.State == "" {
			b.WriteString("HTTP isolation: not probed; compare verifies isolated bridge support before execution.\n")
		} else {
			row("HTTP isolation", r.HTTPIsolation.text())
			b.WriteString("The comparison verifies isolation again before execution.\n")
		}
	}

	var available, unavailable []string
	for _, comparison := range r.Comparisons() {
		if comparison.Ready {
			available = append(available, "  - "+comparison.Name+"\n")
		} else {
			unavailable = append(unavailable, "  - "+comparison.Name+": "+comparison.Fix+".\n")
		}
	}
	b.WriteString("\nComparisons available:\n")
	if len(available) == 0 {
		b.WriteString("  (none yet)\n")
	}
	for _, line := range available {
		b.WriteString(line)
	}
	if len(unavailable) > 0 {
		b.WriteString("\nNot available:\n")
		for _, line := range unavailable {
			b.WriteString(line)
		}
	}
	if r.CanCompare() {
		b.WriteString("\nTip: run `rustrush demo` for a first comparison.\n")
	}
	return b.String()
}
