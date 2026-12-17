package rustrush

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type goAssessmentAdapter struct {
	selection string
	source    string
	target    AssessmentFunction
	vendor    bool
}

func (*goAssessmentAdapter) language() string   { return "go" }
func (*goAssessmentAdapter) image() string      { return DefaultContainerGoImage }
func (*goAssessmentAdapter) setup(string) error { return nil }
func (*goAssessmentAdapter) includesSource(path string) bool {
	return filepath.Base(path) == "go.mod" || strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go")
}
func (*goAssessmentAdapter) limitations() []string {
	return []string{
		"CPU profile samples are not wall-clock workload fractions; no application-level estimate is calculated.",
		"Go CPU profiling may miss inlined functions and short-running work.",
	}
}

func (adapter *goAssessmentAdapter) profile(ctx context.Context, runtime *assessmentRuntime, workload, fixture string) (AssessmentProfile, error) {
	path, name, ok := strings.Cut(adapter.selection, ":")
	if !ok || path != filepath.ToSlash(workload) || !assessmentIdentifier.MatchString(name) || name == "_" {
		return AssessmentProfile{}, errors.New("Go assessment requires --function PATH.go:Function matching --workload PATH.go")
	}
	sourcePath := filepath.Join(runtime.project, workload)
	source, err := os.ReadFile(sourcePath)
	if err != nil {
		return AssessmentProfile{}, fmt.Errorf("read Go source: %w", err)
	}
	code, line, err := translateGoAssessment(source, name)
	if err != nil {
		return AssessmentProfile{}, fmt.Errorf("unsupported Go function: %w", err)
	}
	packageName, err := validateGoAssessmentPackage(filepath.Dir(sourcePath), sourcePath, name)
	if err != nil {
		return AssessmentProfile{}, err
	}
	input, err := assessmentIntegerInput(fixture)
	if err != nil {
		return AssessmentProfile{}, err
	}
	driver := fmt.Sprintf(goAssessmentTest, packageName, name, input.batch, name)
	if err := os.WriteFile(filepath.Join(runtime.tools, "go_assessment_test.go"), []byte(driver), 0o600); err != nil {
		return AssessmentProfile{}, fmt.Errorf("prepare Go baseline adapter: %w", err)
	}
	directory := filepath.ToSlash(filepath.Dir(workload))
	moduleMode := "readonly"
	if adapter.vendor {
		moduleMode = "vendor"
	}
	result, err := runtime.run(ctx, DefaultContainerGoImage, []string{
		"sh", "-c", `set -eu
mkdir /tmp/rrwork
cp -R /rr/src/. /tmp/rrwork/
test ! -e "/tmp/rrwork/$1/go_assessment_test.go"
cp /rr/tools/go_assessment_test.go "/tmp/rrwork/$1/go_assessment_test.go"
cd /tmp/rrwork
GO111MODULE=on go test -mod="$2" -p=1 -c -buildvcs=false -o /tmp/go-baseline "./$1"
cat /tmp/go-baseline`, "sh", directory, moduleMode,
	}, nil, true, 16<<20)
	if err != nil {
		if diagnostic := goAssessmentBuildDiagnostic(string(result.Stderr)); diagnostic != "" {
			return AssessmentProfile{}, fmt.Errorf("build optimized Go baseline without downloading dependencies (check the Go module and external dependencies): %s: %w", diagnostic, err)
		}
		return AssessmentProfile{}, fmt.Errorf("build optimized Go baseline without downloading dependencies (check the Go module and external dependencies): %w", err)
	}
	if len(result.Stdout) == 0 {
		return AssessmentProfile{}, errors.New("Go baseline build produced an empty binary")
	}
	if err := os.WriteFile(filepath.Join(runtime.tools, "go-baseline"), result.Stdout, 0o700); err != nil {
		return AssessmentProfile{}, fmt.Errorf("save Go baseline: %w", err)
	}
	// Profiling and timing use the same optimized baseline. The profile is
	// sampled CPU time, never an elapsed-time fraction.
	result, err = runtime.run(ctx, DefaultContainerGoImage, []string{
		"sh", "-c", `set -eu
RR_PROFILE=1 /rr/tools/go-baseline -test.run '^TestRustRushAssessment$' -test.cpuprofile /tmp/assessment.prof >/dev/null
go tool pprof -top -lines -nodecount=50 /tmp/assessment.prof`,
	}, input.data, false, 32<<10)
	if err != nil {
		return AssessmentProfile{}, fmt.Errorf("profile selected Go function: %w", err)
	}
	seconds := sampledGoFunctionTime(string(result.Stdout), name, filepath.ToSlash(workload))
	adapter.source = code
	adapter.target = AssessmentFunction{Path: filepath.ToSlash(workload), Function: name, Line: line, ExclusiveSeconds: seconds}
	profile := AssessmentProfile{Method: "sampled_cpu", Functions: []AssessmentFunction{}}
	if seconds > 0 {
		profile.Functions = append(profile.Functions, adapter.target)
	}
	return profile, nil
}

func goAssessmentBuildDiagnostic(stderr string) string {
	for _, line := range strings.Split(stderr, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "# ") {
			return firstLine(line, nil)
		}
	}
	return ""
}

func sampledGoFunctionTime(profile, name, path string) float64 {
	var total time.Duration
	for _, line := range strings.Split(profile, "\n") {
		if !strings.Contains(line, "."+name+" ") || !strings.Contains(line, "/tmp/rrwork/"+path+":") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		duration, err := time.ParseDuration(fields[0])
		if err == nil && duration > 0 {
			total += duration
		}
	}
	return total.Seconds()
}

func validateGoAssessmentPackage(directory, selected, target string) (string, error) {
	selectedFile, err := parser.ParseFile(token.NewFileSet(), selected, nil, 0)
	if err != nil {
		return "", fmt.Errorf("parse selected Go source: %w", err)
	}
	usesLen := false
	for _, decl := range selectedFile.Decls {
		function, ok := decl.(*ast.FuncDecl)
		if !ok || function.Recv != nil || function.Name.Name != target || function.Body == nil {
			continue
		}
		ast.Inspect(function.Body, func(node ast.Node) bool {
			if call, ok := node.(*ast.CallExpr); ok && goAssessmentIdent(call.Fun, "len") {
				usesLen = true
			}
			return true
		})
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return "", fmt.Errorf("inspect Go package: %w", err)
	}
	packageName := ""
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		path := filepath.Join(directory, entry.Name())
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ParseComments)
		if err != nil {
			return "", fmt.Errorf("parse Go package: %w", err)
		}
		for _, group := range file.Comments {
			for _, comment := range group.List {
				if strings.HasPrefix(comment.Text, "//go:build ") || strings.HasPrefix(comment.Text, "// +build ") {
					return "", errors.New("Go packages using build constraints are not supported for automatic assessment")
				}
			}
		}
		if file.Scope.Lookup("int64") != nil {
			return "", errors.New("Go package shadows the built-in int64 type")
		}
		if usesLen && file.Scope.Lookup("len") != nil {
			return "", errors.New("Go package shadows the built-in len function")
		}
		if path == selected {
			for _, imported := range file.Imports {
				if imported.Name != nil && imported.Name.Name == "int64" {
					return "", errors.New("Go source imports a package as int64")
				}
				if usesLen && (imported.Name == nil || imported.Name.Name == "len") {
					return "", errors.New("indexed loops require explicit import aliases that do not shadow len")
				}
			}
			packageName = file.Name.Name
		}
		for _, declaration := range file.Decls {
			if function, ok := declaration.(*ast.FuncDecl); ok && function.Name.Name == "TestRustRushAssessment" {
				return "", errors.New("Go package already declares TestRustRushAssessment")
			}
		}
	}
	if packageName == "" || packageName == "main" {
		return "", errors.New("select a Go source file in a non-main package")
	}
	return packageName, nil
}

func (adapter *goAssessmentAdapter) translate(_ context.Context, _ *assessmentRuntime, target AssessmentFunction) (string, string, error) {
	if target.Path != adapter.target.Path || target.Function != adapter.target.Function || target.Line != adapter.target.Line {
		return "", "", errors.New("profiled Go function did not match the selected source")
	}
	return adapter.source, "", nil
}

func (*goAssessmentAdapter) prepare(_ AssessmentFunction, source, fixture string) (assessmentExperiment, error) {
	input, err := assessmentIntegerInput(fixture)
	if err != nil {
		return assessmentExperiment{}, err
	}
	return assessmentExperiment{
		baselineName: "baseline-info.txt", baseline: []byte("The baseline is compiled from the original Go package.\n"),
		baselineCommand: []string{"/rr/tools/go-baseline", "-test.run", "^TestRustRushAssessment$"},
		candidate:       []byte(source + fmt.Sprintf(assessmentRustMain, input.batch, `    println!("PASS");`)),
		input:           input.data, cases: input.cases, batch: input.batch, representatives: input.representatives, varied: input.varied,
	}, nil
}

const goAssessmentTest = `package %s
import ("bufio"; "fmt"; "os"; "testing")
func TestRustRushAssessment(t *testing.T) {
    in := bufio.NewReader(os.Stdin)
    var count int
    if _, err := fmt.Fscan(in, &count); err != nil { t.Fatal(err) }
    for i := 0; i < count; i++ {
        var size int
        if _, err := fmt.Fscan(in, &size); err != nil { t.Fatal(err) }
        values := make([]int64, size)
        for j := range values { if _, err := fmt.Fscan(in, &values[j]); err != nil { t.Fatal(err) } }
        expected := %s(values)
        batch := %d
        if os.Getenv("RR_PROFILE") == "1" { batch *= 10 }
        for j := 0; j < batch; j++ {
            if %s(values) != expected { t.Fatal("nondeterministic output") }
        }
        fmt.Println(expected)
    }
}
`
