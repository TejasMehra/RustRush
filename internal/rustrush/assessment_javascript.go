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

//go:embed assessment_javascript_records.js
var assessmentJavaScriptRecordHelper []byte

type javascriptAssessmentAdapter struct {
	selection  string
	source     string
	rust       string
	target     AssessmentFunction
	typescript bool
	record     *javascriptRecordFilter
}

func (adapter *javascriptAssessmentAdapter) language() string {
	if adapter.typescript {
		return "typescript"
	}
	return "javascript"
}
func (*javascriptAssessmentAdapter) image() string { return "node:22" }
func (adapter *javascriptAssessmentAdapter) includesSource(path string) bool {
	return strings.HasSuffix(path, ".js") || strings.HasSuffix(path, ".cjs") ||
		adapter.typescript && (strings.HasSuffix(path, ".ts") || strings.HasSuffix(path, ".cts")) ||
		filepath.Base(path) == "package.json"
}
func (adapter *javascriptAssessmentAdapter) limitations() []string {
	limitations := []string{
		"V8 CPU sampling disables TurboFan inlining to aid attribution; it is not representative of normal optimized execution or wall-clock workload fractions.",
		"JavaScript integer arithmetic is supported only while every intermediate result remains a safe integer.",
		"Each case is warmed up before measurement; process startup, input parsing and warm-up are excluded.",
	}
	if adapter.typescript {
		return append(limitations, "TypeScript executes with Node's native type stripping, not type checking; only erasable syntax and synchronously loadable named exports are supported.")
	}
	return append(limitations, "Only synchronous named exports or named default exports loadable by Node's require() and using the documented subset are supported.")
}
func (*javascriptAssessmentAdapter) setup(tools string) error {
	if err := os.WriteFile(filepath.Join(tools, "javascript-helper.js"), assessmentJavaScriptHelper, 0o600); err != nil {
		return fmt.Errorf("prepare JavaScript assessment helper: %w", err)
	}
	if err := os.WriteFile(filepath.Join(tools, "javascript-records.js"), assessmentJavaScriptRecordHelper, 0o600); err != nil {
		return fmt.Errorf("prepare JavaScript record helper: %w", err)
	}
	return nil
}

func (adapter *javascriptAssessmentAdapter) profile(ctx context.Context, runtime *assessmentRuntime, workload, fixture string) (AssessmentProfile, error) {
	path, name, ok := strings.Cut(adapter.selection, ":")
	if !ok || path != filepath.ToSlash(workload) || !assessmentIdentifier.MatchString(name) {
		return AssessmentProfile{}, fmt.Errorf("%s assessment requires --function PATH:Name matching --workload PATH", adapter.language())
	}
	if adapter.typescript {
		_, err := runtime.run(ctx, adapter.image(), []string{
			"node", "-e", `if (!process.features.typescript) { console.error("Node.js native TypeScript type stripping is unavailable"); process.exit(1); }`,
		}, nil, false, 4<<10)
		if err != nil {
			return AssessmentProfile{}, fmt.Errorf("TypeScript assessment requires a local node:22 image with native type stripping (Node 22.18 or newer); update the image explicitly: %w", err)
		}
	}
	adapter.record = nil
	input, err := assessmentIntegerInput(fixture)
	helper := "/rr/tools/javascript-helper.js"
	expectedSource, recordKey := "", ""
	if err != nil && looksLikeJavaScriptRecords(fixture) {
		helper = "/rr/tools/javascript-records.js"
		sourceResult, sourceErr := runtime.run(ctx, adapter.image(), []string{
			"node", helper, "/rr/src/" + filepath.ToSlash(workload), name, "source", "0",
		}, nil, false, 128<<10)
		if sourceErr != nil {
			return AssessmentProfile{}, fmt.Errorf("load selected %s record function (check the named export, synchronous loading and local imports; npm dependencies are not installed): %w", adapter.language(), sourceErr)
		}
		var metadata struct {
			Source string `json:"source"`
		}
		if json.Unmarshal(sourceResult.Stdout, &metadata) != nil || metadata.Source == "" || len(metadata.Source) > 64<<10 {
			return AssessmentProfile{}, errors.New("JavaScript record source is invalid")
		}
		filter, translateErr := translateJavaScriptRecordFilter(metadata.Source, name)
		if translateErr != nil {
			return AssessmentProfile{}, fmt.Errorf("unsupported %s record function: %w", adapter.language(), translateErr)
		}
		input, err = filter.input(fixture)
		if err != nil {
			return AssessmentProfile{}, err
		}
		adapter.record = &filter
		recordKey = filter.key
		expectedSource = base64.StdEncoding.EncodeToString([]byte(metadata.Source))
	} else if err != nil {
		return AssessmentProfile{}, fmt.Errorf("%s requires a supported integer-array or record fixture; see the assessment guide: %w", adapter.language(), err)
	}
	result, err := runtime.run(ctx, adapter.image(), []string{
		"sh", "-c", `set -eu
node --no-turbo-inlining --cpu-prof --cpu-prof-dir=/tmp --cpu-prof-name=assessment.cpuprofile "$4" "$1" "$2" profile "$3" "$5" "$6"
cat /tmp/assessment.cpuprofile`, "sh",
		"/rr/src/" + filepath.ToSlash(workload), name, strconv.Itoa(input.batch), helper, expectedSource, recordKey,
	}, input.data, false, 8<<20)
	if err != nil {
		if adapter.typescript {
			return AssessmentProfile{}, fmt.Errorf("profile selected typescript function (check named exports, local dependencies and erasable TypeScript syntax; enums and parameter properties are unsupported): %w", err)
		}
		return AssessmentProfile{}, fmt.Errorf("profile selected %s function (check exports and local dependencies): %w", adapter.language(), err)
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
	rust := ""
	if adapter.record != nil {
		if base64.StdEncoding.EncodeToString([]byte(metadata.Source)) != expectedSource {
			return AssessmentProfile{}, errors.New("record function changed during profiling")
		}
		rust = adapter.record.rust
	} else {
		rust, err = translateJavaScriptAssessment(metadata.Source, name)
		if err != nil {
			return AssessmentProfile{}, fmt.Errorf("unsupported %s function: %w", adapter.language(), err)
		}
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
	if adapter.record != nil {
		filter := adapter.record
		input, err := filter.input(fixture)
		if err != nil {
			return assessmentExperiment{}, err
		}
		compare := `actual.len() != expected.len() || !actual.iter().zip(&expected).all(|(a, b)| std::ptr::eq(*a, *b))`
		output := `println!("{}", expected.iter().map(|record| record.encoded.as_str()).collect::<Vec<_>>().join(","));`
		return assessmentExperiment{
			baselineName: "baseline-info.txt", baseline: []byte("The baseline loads the original JavaScript or TypeScript export with Node.\n"),
			baselineCommand: []string{"node", "/rr/tools/javascript-records.js", "/rr/src/" + target.Path, target.Function,
				"measure", strconv.Itoa(input.batch), base64.StdEncoding.EncodeToString([]byte(adapter.source)), filter.key},
			candidate: []byte(source + fmt.Sprintf(assessmentRecordRustMain, compare, input.batch, compare, output)),
			input:     input.data, cases: input.cases, batch: input.batch, ready: true, representatives: input.representatives, varied: input.varied,
			incomparableReason: "The Rust candidate receives pre-extracted fields while the original performs property lookups; these component measurements are not equivalent, so no performance conclusion is available.",
			limitations: []string{"Missing fields, null and other non-string values never strictly equal a string. Inherited properties are unsupported. JavaScript and TypeScript record integers must be safe integers.",
				"Rust receives pre-extracted fields and carries unchanged records as opaque JSON; JSON parsing is excluded, while result checking and output encoding remain timed."},
		}, nil
	}
	input, err := assessmentIntegerInput(fixture)
	if err != nil {
		return assessmentExperiment{}, err
	}
	baselineInfo := "The baseline loads the original JavaScript export with Node.\n"
	if adapter.typescript {
		baselineInfo = "The baseline loads the original TypeScript export with Node's native type stripping.\n"
	}
	return assessmentExperiment{
		baselineName: "baseline-info.txt", baseline: []byte(baselineInfo),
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
