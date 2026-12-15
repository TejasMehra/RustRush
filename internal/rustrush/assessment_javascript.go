package rustrush

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

//go:embed assessment_javascript_helper.js
var assessmentJavaScriptHelper []byte

type javascriptAssessmentAdapter struct {
	selection string
	source    string
	rust      string
	target    AssessmentFunction
}

func (*javascriptAssessmentAdapter) language() string { return "javascript" }
func (*javascriptAssessmentAdapter) image() string    { return "node:22" }
func (*javascriptAssessmentAdapter) includesSource(path string) bool {
	return strings.HasSuffix(path, ".js") || strings.HasSuffix(path, ".cjs") || filepath.Base(path) == "package.json"
}
func (*javascriptAssessmentAdapter) limitations() []string {
	return []string{
		"V8 CPU sampling disables TurboFan inlining to aid attribution; it is not representative of normal optimized execution or wall-clock workload fractions.",
		"JavaScript integer arithmetic is supported only while every intermediate result remains a safe integer.",
		"Each case is warmed up before measurement; process startup, input parsing and warm-up are excluded.",
		"Only named synchronous CommonJS exports using the documented subset are supported.",
	}
}
func (*javascriptAssessmentAdapter) setup(tools string) error {
	if err := os.WriteFile(filepath.Join(tools, "javascript-helper.js"), assessmentJavaScriptHelper, 0o600); err != nil {
		return fmt.Errorf("prepare JavaScript assessment helper: %w", err)
	}
	return nil
}

func (adapter *javascriptAssessmentAdapter) profile(ctx context.Context, runtime *assessmentRuntime, workload, fixture string) (AssessmentProfile, error) {
	path, name, ok := strings.Cut(adapter.selection, ":")
	if !ok || path != filepath.ToSlash(workload) || !assessmentIdentifier.MatchString(name) {
		return AssessmentProfile{}, errors.New("JavaScript assessment requires --function PATH.js:Name matching --workload PATH.js")
	}
	input, err := assessmentIntegerInput(fixture)
	if err != nil {
		return AssessmentProfile{}, err
	}
	result, err := runtime.run(ctx, adapter.image(), []string{
		"sh", "-c", `set -eu
node --no-turbo-inlining --cpu-prof --cpu-prof-dir=/tmp --cpu-prof-name=assessment.cpuprofile /rr/tools/javascript-helper.js "$1" "$2" profile "$3"
cat /tmp/assessment.cpuprofile`, "sh",
		"/rr/src/" + filepath.ToSlash(workload), name, strconv.Itoa(input.batch),
	}, input.data, false, 8<<20)
	if err != nil {
		return AssessmentProfile{}, fmt.Errorf("profile selected CommonJS function (check exports and local dependencies): %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(result.Stdout))
	var metadata struct {
		Source string `json:"source"`
	}
	if err := decoder.Decode(&metadata); err != nil || metadata.Source == "" || len(metadata.Source) > 64<<10 {
		return AssessmentProfile{}, errors.New("JavaScript profiler returned invalid function source")
	}
	var profile struct {
		Nodes []struct {
			ID        int `json:"id"`
			CallFrame struct {
				FunctionName string `json:"functionName"`
				URL          string `json:"url"`
				LineNumber   int    `json:"lineNumber"`
			} `json:"callFrame"`
		} `json:"nodes"`
		Samples    []int `json:"samples"`
		TimeDeltas []int `json:"timeDeltas"`
	}
	if err := decoder.Decode(&profile); err != nil || len(profile.Samples) != len(profile.TimeDeltas) {
		return AssessmentProfile{}, errors.New("V8 profiler returned malformed CPU samples")
	}
	rust, err := translateJavaScriptAssessment(metadata.Source, name)
	if err != nil {
		return AssessmentProfile{}, fmt.Errorf("unsupported JavaScript function: %w", err)
	}
	ids := make(map[int]int)
	for _, node := range profile.Nodes {
		if node.CallFrame.FunctionName == name && node.CallFrame.URL == "file:///rr/src/"+filepath.ToSlash(workload) {
			ids[node.ID] = node.CallFrame.LineNumber + 1
		}
	}
	micros, line, samples := int64(0), 0, 0
	for i, id := range profile.Samples {
		if n, ok := ids[id]; ok && profile.TimeDeltas[i] > 0 {
			micros += int64(profile.TimeDeltas[i])
			line = n
			samples++
		}
	}
	adapter.source = metadata.Source
	adapter.rust = rust
	adapter.target = AssessmentFunction{Path: filepath.ToSlash(workload), Line: line, Function: name, ExclusiveSeconds: float64(micros) / 1e6}
	output := AssessmentProfile{Method: "sampled_cpu", Functions: []AssessmentFunction{}}
	if samples >= 5 && micros > 0 && line > 0 {
		output.Functions = append(output.Functions, adapter.target)
	}
	return output, nil
}

func (adapter *javascriptAssessmentAdapter) translate(_ context.Context, _ *assessmentRuntime, target AssessmentFunction) (string, string, error) {
	if target.Path != adapter.target.Path || target.Function != adapter.target.Function || target.Line != adapter.target.Line {
		return "", "", errors.New("profiled JavaScript function did not match the selected source")
	}
	return adapter.rust, "", nil
}

func (adapter *javascriptAssessmentAdapter) prepare(target AssessmentFunction, source, fixture string) (assessmentExperiment, error) {
	input, err := assessmentIntegerInput(fixture)
	if err != nil {
		return assessmentExperiment{}, err
	}
	return assessmentExperiment{
		baselineName: "baseline-info.txt", baseline: []byte("The baseline loads the original CommonJS export.\n"),
		baselineCommand: []string{"node", "/rr/tools/javascript-helper.js", "/rr/src/" + target.Path, target.Function,
			"measure", strconv.Itoa(input.batch), base64.StdEncoding.EncodeToString([]byte(adapter.source))},
		candidate: []byte(source + fmt.Sprintf(javascriptRustMain, input.batch)),
		input:     input.data, cases: input.cases, batch: input.batch, ready: true, representatives: input.representatives, varied: input.varied,
	}, nil
}

const javascriptRustMain = `
fn run() -> Result<(), Box<dyn std::error::Error>> {
    use std::io::{self, Read, Write};
    let mut input = String::new();
    io::stdin().read_to_string(&mut input)?;
    let mut tokens = input.split_whitespace();
    let missing = || io::Error::new(io::ErrorKind::InvalidData, "invalid input");
    let count: usize = tokens.next().ok_or_else(missing)?.parse()?;
    let mut cases = Vec::new();
    for _ in 0..count {
        let size: usize = tokens.next().ok_or_else(missing)?.parse()?;
        let mut values = Vec::with_capacity(size);
        for _ in 0..size {
            values.push(tokens.next().ok_or_else(missing)?.parse::<i64>()?);
        }
        let calculate = || candidate(std::hint::black_box(&values))
            .map_err(|error| io::Error::new(io::ErrorKind::InvalidData, error));
        let expected = calculate()?;
        for _ in 0..20000 {
            if calculate()? != expected {
                return Err(io::Error::new(io::ErrorKind::InvalidData, "nondeterministic output").into());
            }
        }
        cases.push((values, expected));
    }
    let mut ready = std::fs::OpenOptions::new().write(true).open("/dev/fd/3")?;
    let mut start = std::fs::File::open("/dev/fd/4")?;
    ready.write_all(b"R")?;
    let mut signal = [0];
    start.read_exact(&mut signal)?;
    if signal != *b"S" { return Err("invalid measurement signal".into()); }
    for (values, expected) in cases {
        for _ in 0..%d {
            let actual = candidate(std::hint::black_box(&values))
                .map_err(|error| io::Error::new(io::ErrorKind::InvalidData, error))?;
            if actual != expected { return Err("nondeterministic output".into()); }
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
