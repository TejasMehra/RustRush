package rustrush

import (
	"context"
	"errors"
	"hash/fnv"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestBackendIOFixtureIntegrity(t *testing.T) {
	root := filepath.Join("..", "..", "examples", "backend-workloads")
	data, err := os.ReadFile(filepath.Join(root, "io-payload.txt"))
	if err != nil {
		t.Fatal(err)
	}
	hash := fnv.New64a()
	if _, err := hash.Write(data); err != nil {
		t.Fatal(err)
	}
	if len(data) != 338 || hash.Sum64() != 0x46a005795b6cc0a0 {
		t.Fatalf("I/O fixture bytes changed: length=%d FNV-1a=%016x", len(data), hash.Sum64())
	}
	attributes, err := os.ReadFile(filepath.Join(root, ".gitattributes"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains("\n"+strings.ReplaceAll(string(attributes), "\r\n", "\n"), "\nio-payload.txt -text\n") {
		t.Fatal("I/O fixture must have a scoped -text Git attribute")
	}
}

func TestIsBackendWorkload(t *testing.T) {
	for _, workload := range []string{"backend-cpu", "io-fixture", "backend-api"} {
		if !IsBackendWorkload(workload) {
			t.Errorf("%q should be a bundled backend workload", workload)
		}
	}
	for _, workload := range []string{"", "cpu", "json", "database-fixture", "other"} {
		if IsBackendWorkload(workload) {
			t.Errorf("%q should not be a bundled backend workload", workload)
		}
	}
}

func TestBackendWorkloadProgramsAgree(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", "examples", "backend-workloads"))
	if err != nil {
		t.Fatal(err)
	}
	type executable struct {
		name string
		path string
		run  func(context.Context, string, string, uint64) ([]byte, error)
	}
	var available []executable
	if goPath, err := exec.LookPath("go"); err == nil {
		available = append(available, executable{name: "go", path: goPath, run: func(ctx context.Context, path, input string, iterations uint64) ([]byte, error) {
			cmd := exec.CommandContext(ctx, path, "run", ".", "--input", input, "--iterations", formatIterations(iterations))
			cmd.Dir = filepath.Join(root, "go")
			return cmd.CombinedOutput()
		}})
	}
	if pythonPath, err := findPython(exec.LookPath); err == nil && toolRuns(pythonPath, "--version", "Python 3.") {
		available = append(available, executable{name: "python", path: pythonPath, run: func(ctx context.Context, path, input string, iterations uint64) ([]byte, error) {
			return exec.CommandContext(ctx, path, "-s", "-S", "-B", filepath.Join(root, "baseline.py"), "--input", input, "--iterations", formatIterations(iterations)).CombinedOutput()
		}})
	}
	if nodePath, err := findNode(exec.LookPath); err == nil && nodeRuns(nodePath) {
		available = append(available, executable{name: "nodejs", path: nodePath, run: func(ctx context.Context, path, input string, iterations uint64) ([]byte, error) {
			return exec.CommandContext(ctx, path, filepath.Join(root, "baseline.js"), "--input", input, "--iterations", formatIterations(iterations)).CombinedOutput()
		}})
	}
	if rustc, err := exec.LookPath("rustc"); err == nil {
		temp := t.TempDir()
		binary := filepath.Join(temp, "backend-candidate")
		if runtime.GOOS == "windows" {
			binary += ".exe"
		}
		buildTimeout := 30 * time.Second
		if runtime.GOOS == "windows" {
			buildTimeout = 90 * time.Second
		}
		ctx, cancel := context.WithTimeout(context.Background(), buildTimeout)
		cmd := exec.CommandContext(ctx, rustc, "--edition=2021", "-C", "opt-level=3",
			filepath.Join(root, "candidate.rs"), "-o", binary)
		start := time.Now()
		output, buildErr := cmd.CombinedOutput()
		contextErr := ctx.Err()
		cancel()
		if buildErr != nil {
			if errors.Is(contextErr, context.DeadlineExceeded) {
				t.Fatalf("compile Rust workload timed out after %s: %v\n%s", time.Since(start).Round(time.Millisecond), buildErr, output)
			}
			t.Fatalf("compile Rust workload failed after %s: %v\n%s", time.Since(start).Round(time.Millisecond), buildErr, output)
		}
		available = append(available, executable{name: "rust", path: binary, run: func(ctx context.Context, path, input string, iterations uint64) ([]byte, error) {
			return exec.CommandContext(ctx, path, "--input", input, "--iterations", formatIterations(iterations)).CombinedOutput()
		}})
	}
	if len(available) < 2 {
		t.Skip("need at least two installed workload runtimes to check cross-language output parity")
	}

	fixtures := []struct {
		name       string
		iterations uint64
		expected   string
	}{
		{"cpu-records.json", 10, `{"records":4,"active":3,"units":8,"gross_cents":900}`},
		{"api-request.json", 10, `{"id":42,"accepted":true,"amount_cents":250}`},
		{"api-request-inactive.json", 10, `{"id":43,"accepted":false,"amount_cents":0}`},
		{"io-payload.txt", 3, `{"bytes":338,"fnv1a64":"46a005795b6cc0a0"}`},
	}
	for _, fixture := range fixtures {
		input := filepath.Join(root, fixture.name)
		var reference string
		for i, program := range available {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			output, err := program.run(ctx, program.path, input, fixture.iterations)
			cancel()
			if err != nil {
				t.Fatalf("%s failed %s workload: %v\n%s", program.name, fixture.name, err, output)
			}
			got := strings.TrimSpace(string(output))
			if i == 0 {
				reference = got
			} else if got != reference {
				t.Errorf("%s output for %s differs from %s:\n got: %s\nwant: %s",
					program.name, fixture.name, available[0].name, got, reference)
			}
			if fixture.expected != "" && got != fixture.expected {
				t.Errorf("%s returned %q for %s; want %q", program.name, got, fixture.name, fixture.expected)
			}
		}
	}

	invalidRecords := []struct {
		name string
		body string
	}{
		{"extra-delimiter-id", `"id":101:999,"active":true,"unit_price_cents":125,"quantity":2`},
		{"extra-delimiter-quantity", `"id":101,"active":true,"unit_price_cents":125,"quantity":2:999`},
		{"invalid-number", `"id":101,"active":true,"unit_price_cents":125,"quantity":2.5`},
		{"noncanonical-number", `"id":101,"active":true,"unit_price_cents":125,"quantity":02`},
		{"missing-field", `"id":101,"active":true,"unit_price_cents":125`},
		{"incorrect-types", `"id":101,"active":"true","unit_price_cents":125,"quantity":2`},
		{"quoted-number", `"id":101,"active":true,"unit_price_cents":125,"quantity":"2"`},
		{"negative-quantity", `"id":101,"active":true,"unit_price_cents":125,"quantity":-2`},
	}
	for _, invalid := range invalidRecords {
		for _, shape := range []struct {
			name, prefix, suffix string
		}{
			{"records", `{"records":[{`, `}]}`},
			{"request", `{"request":{`, `}}`},
		} {
			t.Run(invalid.name+"/"+shape.name, func(t *testing.T) {
				input := filepath.Join(t.TempDir(), "invalid.json")
				if err := os.WriteFile(input, []byte(shape.prefix+invalid.body+shape.suffix), 0o600); err != nil {
					t.Fatal(err)
				}
				for _, program := range available {
					ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
					output, err := program.run(ctx, program.path, input, 1)
					ctxErr := ctx.Err()
					cancel()
					if ctxErr != nil {
						t.Errorf("%s timed out or was cancelled: %v", program.name, ctxErr)
						continue
					}
					var exitErr *exec.ExitError
					if !errors.As(err, &exitErr) {
						t.Errorf("%s should reject invalid input with a non-zero exit; got %v, output: %s", program.name, err, output)
					}
				}
			})
		}
	}
}

func TestRunBackendWorkloadDemoRejectsUnknownLanguage(t *testing.T) {
	_, err := runBackendWorkloadDemo(context.Background(), DemoOptions{
		Workload: "backend-api", BaselineLanguage: "ruby", Iterations: 1,
		Repetitions: 3, Timeout: time.Second, SourceRoot: t.TempDir(),
	})
	if err == nil || !strings.Contains(err.Error(), "unsupported baseline language") {
		t.Fatalf("unexpected result for an unsupported language: %v", err)
	}
}

func formatIterations(iterations uint64) string {
	return strconv.FormatUint(iterations, 10)
}

func toolRuns(path, versionArg, prefix string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, path, versionArg).CombinedOutput()
	return err == nil && strings.HasPrefix(strings.TrimSpace(string(output)), prefix)
}

func nodeRuns(path string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, path, "--version").CombinedOutput()
	if err != nil {
		return false
	}
	_, err = parseNodeVersion(string(output))
	return err == nil
}
