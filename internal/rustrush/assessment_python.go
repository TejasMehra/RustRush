package rustrush

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

//go:embed assessment_python_helper.py
var assessmentPythonHelper []byte

var pythonIdentifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

type pythonAssessmentAdapter struct{}

func (pythonAssessmentAdapter) language() string { return "python" }
func (pythonAssessmentAdapter) image() string    { return "python:3" }
func (pythonAssessmentAdapter) includesSource(path string) bool {
	return strings.HasSuffix(path, ".py")
}

func (pythonAssessmentAdapter) setup(tools string) error {
	if err := os.WriteFile(filepath.Join(tools, "helper.py"), assessmentPythonHelper, 0o600); err != nil {
		return fmt.Errorf("prepare Python assessment helper: %w", err)
	}
	return nil
}

func (pythonAssessmentAdapter) profile(ctx context.Context, runtime *assessmentRuntime, workload string) (AssessmentProfile, error) {
	result, err := runtime.run(ctx, runtime.baselineImage, []string{
		"python3", "-I", "-B", "/rr/tools/helper.py", "profile", "/rr/src/" + filepath.ToSlash(workload),
	}, nil, false, 32<<10)
	if err != nil {
		return AssessmentProfile{}, fmt.Errorf("profile selected Python workload: %w", err)
	}
	var profile AssessmentProfile
	if err := json.Unmarshal(result.Stdout, &profile); err != nil || profile.DurationSeconds <= 0 {
		return AssessmentProfile{}, errors.New("Python profiler returned malformed results; the workload may have written directly to stdout")
	}
	if len(profile.Functions) > 50 {
		return AssessmentProfile{}, errors.New("Python profiler returned too many functions")
	}
	for _, function := range profile.Functions {
		if function.Line <= 0 || function.Calls <= 0 || function.ExclusiveSeconds < 0 || function.CumulativeSeconds < 0 {
			return AssessmentProfile{}, errors.New("Python profiler returned invalid function measurements")
		}
	}
	return profile, nil
}

func (pythonAssessmentAdapter) translate(ctx context.Context, runtime *assessmentRuntime, target AssessmentFunction) (string, string, error) {
	if !pythonIdentifier.MatchString(target.Function) {
		return "", "function name is not a supported Python identifier", nil
	}
	result, err := runtime.run(ctx, runtime.baselineImage, []string{
		"python3", "-I", "-B", "/rr/tools/helper.py", "translate",
		"/rr/src/" + filepath.ToSlash(target.Path), target.Function, strconv.Itoa(target.Line),
	}, nil, false, 64<<10)
	if err != nil {
		return "", "", fmt.Errorf("inspect Python function: %w", err)
	}
	var response struct {
		Source      string `json:"source"`
		Unsupported string `json:"unsupported"`
	}
	if err := json.Unmarshal(result.Stdout, &response); err != nil {
		return "", "", errors.New("Python translator returned malformed output")
	}
	if response.Unsupported != "" {
		return "", response.Unsupported, nil
	}
	if response.Source == "" {
		return "", "", errors.New("Python translator returned no source")
	}
	return response.Source, "", nil
}

func (pythonAssessmentAdapter) prepare(target AssessmentFunction, source, fixture string) (assessmentExperiment, error) {
	module := strings.TrimSuffix(filepath.ToSlash(target.Path), ".py")
	if strings.HasSuffix(module, "/__init__") {
		module = strings.TrimSuffix(module, "/__init__")
	}
	parts := strings.Split(module, "/")
	for _, part := range parts {
		if !pythonIdentifier.MatchString(part) {
			return assessmentExperiment{}, errors.New("selected Python module path must contain only ASCII identifiers")
		}
	}
	if !pythonIdentifier.MatchString(target.Function) {
		return assessmentExperiment{}, errors.New("selected Python function name is unsupported")
	}
	data, err := os.ReadFile(fixture)
	if err != nil {
		return assessmentExperiment{}, fmt.Errorf("read snapshotted input fixture: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var values []any
	if err := decoder.Decode(&values); err != nil || values == nil {
		return assessmentExperiment{}, errors.New("input fixture must be a JSON array of integers")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return assessmentExperiment{}, errors.New("input fixture must contain one JSON array")
	}
	if len(values) > 1000 {
		return assessmentExperiment{}, errors.New("input fixture must contain at most 1000 integers")
	}
	parsed := make([]int64, len(values))
	for i, value := range values {
		number, ok := value.(json.Number)
		if !ok {
			return assessmentExperiment{}, errors.New("fixture values must be JSON integers, not strings or other types")
		}
		parsed[i], err = strconv.ParseInt(string(number), 10, 64)
		if err != nil || parsed[i] < -1_000_000 || parsed[i] > 1_000_000 {
			return assessmentExperiment{}, errors.New("fixture values must be integers between -1000000 and 1000000")
		}
	}
	cases := [][]int64{parsed, {}, {0}, {-1, 0, 1}, {1, 2, -3}}
	batch := min(1_000_000, max(1000, 20_000_000/max(1, len(parsed))))
	var input strings.Builder
	fmt.Fprintln(&input, len(cases))
	for _, values := range cases {
		fmt.Fprintln(&input, len(values))
		for _, value := range values {
			fmt.Fprintln(&input, value)
		}
	}
	baseline := fmt.Sprintf(pythonAssessmentBaseline, strconv.Quote(strings.Join(parts, ".")), strconv.Quote(target.Function),
		strconv.Quote("/rr/src/"+filepath.ToSlash(target.Path)), target.Line, batch)
	return assessmentExperiment{
		baseline: []byte(baseline), candidate: []byte(source + fmt.Sprintf(assessmentRustMain, batch)),
		baselineName: "baseline.py",
		input:        []byte(input.String()), baselineCommand: []string{"python3", "-I", "-B", "/rr/tools/baseline.py"},
		cases: len(cases), batch: batch,
	}, nil
}

const pythonAssessmentBaseline = `import contextlib, importlib, os, sys
sys.path.insert(0, "/rr/src")
with open(os.devnull, "w") as sink, contextlib.redirect_stdout(sink), contextlib.redirect_stderr(sink):
    module = importlib.import_module(%s)
function = getattr(module, %s)
if not hasattr(function, "__code__") or function.__code__.co_filename != %s or function.__code__.co_firstlineno != %d:
    raise ValueError("imported function does not match the profiled function")
tokens = iter(sys.stdin.read().split())
count = int(next(tokens))
for _ in range(count):
    size = int(next(tokens))
    values = [int(next(tokens)) for _ in range(size)]
    expected = function(values)
    if type(expected) is not int:
        raise TypeError("expected an integer result")
    for _ in range(%d):
        if function(values) != expected:
            raise ValueError("nondeterministic output")
    print(expected)
`

const assessmentRustMain = `
fn run() -> Result<(), Box<dyn std::error::Error>> {
    use std::io::{self, Read};
    let mut input = String::new();
    io::stdin().read_to_string(&mut input)?;
    let mut tokens = input.split_whitespace();
    let missing = || io::Error::new(io::ErrorKind::InvalidData, "invalid input");
    let count: usize = tokens.next().ok_or_else(missing)?.parse()?;
    for _ in 0..count {
        let size: usize = tokens.next().ok_or_else(missing)?.parse()?;
        let mut values = Vec::with_capacity(size);
        for _ in 0..size {
            values.push(tokens.next().ok_or_else(missing)?.parse::<i64>()?);
        }
        let calculate = || candidate(std::hint::black_box(&values))
            .map_err(|error| io::Error::new(io::ErrorKind::InvalidData, error));
        let expected = calculate()?;
        for _ in 0..%d {
            if calculate()? != expected {
                return Err(io::Error::new(io::ErrorKind::InvalidData, "nondeterministic output").into());
            }
        }
        println!("{}", expected);
    }
    Ok(())
}
fn main() {
    if run().is_err() {
        eprintln!("candidate failed");
        std::process::exit(1);
    }
}
`
