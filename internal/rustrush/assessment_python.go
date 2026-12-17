package rustrush

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

//go:embed assessment_python_helper.py
var assessmentPythonHelper []byte

type pythonAssessmentAdapter struct {
	defaultValue     *int64
	originalBuiltins []string
	recordKey        *string
	recordValue      string
	recordMissingOK  bool
	recordGuard      *string
	recordNotEqual   bool
	recordMode       string
	textMode         bool
	textChars        *string
}

func (pythonAssessmentAdapter) language() string { return "python" }
func (pythonAssessmentAdapter) image() string    { return "python:3" }
func (pythonAssessmentAdapter) includesSource(path string) bool {
	return strings.HasSuffix(path, ".py")
}
func (pythonAssessmentAdapter) limitations() []string {
	return []string{
		"Profiling uses wall-clock time with instrumentation overhead, not CPU attribution.",
		"Python integers are arbitrary precision; generated Rust uses checked arithmetic.",
		"Optional integer arguments are assessed only with their original default value; profiling may include calls with other values.",
	}
}

func (pythonAssessmentAdapter) setup(tools string) error {
	if err := os.WriteFile(filepath.Join(tools, "helper.py"), assessmentPythonHelper, 0o600); err != nil {
		return fmt.Errorf("prepare Python assessment helper: %w", err)
	}
	return nil
}

func (pythonAssessmentAdapter) profile(ctx context.Context, runtime *assessmentRuntime, workload, fixture string) (AssessmentProfile, error) {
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
	profile.Method = "instrumented_wall"
	return profile, nil
}

func (adapter *pythonAssessmentAdapter) translate(ctx context.Context, runtime *assessmentRuntime, target AssessmentFunction) (string, string, error) {
	adapter.defaultValue = nil
	adapter.recordKey = nil
	adapter.textMode = false
	if !assessmentIdentifier.MatchString(target.Function) {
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
		Source          string  `json:"source"`
		Unsupported     string  `json:"unsupported"`
		DefaultValue    *int64  `json:"default"`
		RecordKey       *string `json:"record_key"`
		RecordValue     string  `json:"record_value"`
		RecordMissingOK bool    `json:"record_missing_ok"`
		RecordGuard     *string `json:"record_guard"`
		RecordNotEqual  bool    `json:"record_not_equal"`
		RecordMode      string  `json:"record_mode"`
		TextMode        bool    `json:"text_mode"`
		TextChars       *string `json:"text_chars"`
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
	adapter.defaultValue = response.DefaultValue
	adapter.recordKey = response.RecordKey
	adapter.recordValue = response.RecordValue
	adapter.recordMissingOK = response.RecordMissingOK
	adapter.recordGuard = response.RecordGuard
	adapter.recordNotEqual = response.RecordNotEqual
	adapter.recordMode = response.RecordMode
	adapter.textMode = response.TextMode
	adapter.textChars = response.TextChars
	return response.Source, "", nil
}

func (adapter *pythonAssessmentAdapter) prepare(target AssessmentFunction, source, fixture string) (assessmentExperiment, error) {
	module := strings.TrimSuffix(filepath.ToSlash(target.Path), ".py")
	if strings.HasSuffix(module, "/__init__") {
		module = strings.TrimSuffix(module, "/__init__")
	}
	parts := strings.Split(module, "/")
	for _, part := range parts {
		if !assessmentIdentifier.MatchString(part) {
			return assessmentExperiment{}, errors.New("selected Python module path must contain only ASCII identifiers")
		}
	}
	if !assessmentIdentifier.MatchString(target.Function) {
		return assessmentExperiment{}, errors.New("selected Python function name is unsupported")
	}
	if adapter.recordKey != nil {
		return preparePythonRecordFilter(target, source, fixture, strings.Join(parts, "."), *adapter.recordKey, adapter.recordValue, adapter.recordMissingOK, adapter.recordGuard, adapter.recordNotEqual, adapter.recordMode)
	}
	if adapter.textMode {
		return preparePythonText(target, source, fixture, strings.Join(parts, "."), adapter.textChars)
	}
	input, err := assessmentIntegerInput(fixture)
	if err != nil {
		return assessmentExperiment{}, err
	}
	checks := ""
	if strings.Contains(source, "__rustrush_len(values)?") {
		checks += `if function.__globals__.get("len", original_len) is not original_len or function.__builtins__.get("len") is not original_len:
    raise ValueError("the selected function shadows the built-in len")
`
	}
	if strings.Contains(source, "__rustrush_range(") {
		checks += `if function.__globals__.get("range", original_range) is not original_range or function.__builtins__.get("range") is not original_range:
    raise ValueError("the selected function shadows the built-in range")
`
	}
	if adapter.defaultValue != nil {
		checks += fmt.Sprintf(`if function.__defaults__ is None or original_len(function.__defaults__) != 1 or type(function.__defaults__[0]) is not int or function.__defaults__[0] != %d:
    raise ValueError("the selected function's default argument has changed")
`, *adapter.defaultValue)
	}
	if len(adapter.originalBuiltins) > 0 {
		names := make([]string, len(adapter.originalBuiltins))
		for i, name := range adapter.originalBuiltins {
			names[i] = strconv.Quote(name)
		}
		checks += fmt.Sprintf(`for name in [%s]:
    original = original_builtins[name]
    if function.__globals__.get(name, original) is not original or function.__builtins__.get(name) is not original:
        raise ValueError("the selected function shadows a built-in used by AI")
`, strings.Join(names, ", "))
	}
	baseline := fmt.Sprintf(pythonAssessmentBaseline, strconv.Quote(strings.Join(parts, ".")), strconv.Quote(target.Function),
		strconv.Quote("/rr/src/"+filepath.ToSlash(target.Path)), target.Line, checks, input.batch)
	return assessmentExperiment{
		baseline: []byte(baseline), candidate: []byte(source + fmt.Sprintf(assessmentRustMain, input.batch, "")),
		baselineName: "baseline.py",
		input:        input.data, baselineCommand: []string{"python3", "-I", "-B", "/rr/tools/baseline.py"},
		cases: input.cases, batch: input.batch, representatives: input.representatives, varied: input.varied,
	}, nil
}

const pythonAssessmentBaseline = `import builtins, contextlib, importlib, os, sys
original_len = len
original_range = range
original_builtins = {name: getattr(builtins, name) for name in ("sum", "min", "max", "abs", "range", "len", "enumerate")}
sys.path.insert(0, "/rr/src")
with open(os.devnull, "w") as sink, contextlib.redirect_stdout(sink), contextlib.redirect_stderr(sink):
    module = importlib.import_module(%s)
function = getattr(module, %s)
if not hasattr(function, "__code__") or function.__code__.co_filename != %s or function.__code__.co_firstlineno != %d:
    raise ValueError("imported function does not match the profiled function")
%s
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
