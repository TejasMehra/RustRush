package rustrush

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"
)

const pythonTextWhitespace = "\x09\x0a\x0b\x0c\x0d\x1c\x1d\x1e\x1f\x20\u0085\u00a0\u1680\u2000\u2001\u2002\u2003\u2004\u2005\u2006\u2007\u2008\u2009\u200a\u2028\u2029\u202f\u205f\u3000"

func assessmentTextInput(fixture string, chars *string) (assessmentInput, error) {
	data, err := os.ReadFile(fixture)
	if err != nil {
		return assessmentInput{}, fmt.Errorf("read snapshotted input fixture: %w", err)
	}
	if len(data) > 16<<10 || !utf8.Valid(data) || !validJSONUnicode(data) {
		return assessmentInput{}, errors.New("text fixture must be valid UTF-8 JSON with paired Unicode surrogates and at most 16 KiB")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	var value any
	if err := decoder.Decode(&value); err != nil {
		return assessmentInput{}, errors.New("text fixture must be a JSON string or array of strings")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return assessmentInput{}, errors.New("text fixture must contain one JSON value")
	}
	var cases []string
	switch value := value.(type) {
	case string:
		cases = append(cases, value)
	case []any:
		for _, item := range value {
			text, ok := item.(string)
			if !ok {
				return assessmentInput{}, errors.New("text fixture cases must all be strings")
			}
			cases = append(cases, text)
		}
	default:
		return assessmentInput{}, errors.New("text fixture must be a JSON string or array of strings")
	}
	if len(cases) == 0 || len(cases) > 10 {
		return assessmentInput{}, errors.New("text fixture must contain between one and ten cases")
	}
	representatives := len(cases)
	total := 0
	varied := false
	for _, text := range cases {
		total += len(text)
		varied = varied || text != cases[0]
	}
	if total > 2048 {
		return assessmentInput{}, errors.New("representative text must total at most 2048 UTF-8 bytes")
	}
	cases = append(cases, "", pythonTextWhitespace+"snow"+pythonTextWhitespace, "\u200btext\u200b", "\x1ctext\x1f")
	if chars != nil {
		cases = append(cases, *chars+"text"+*chars)
	}
	var input strings.Builder
	fmt.Fprintln(&input, len(cases))
	for _, text := range cases {
		fmt.Fprintln(&input, "x"+hex.EncodeToString([]byte(text)))
	}
	return assessmentInput{
		data: []byte(input.String()), batch: min(100_000, max(100, 1_000_000/max(1, total))),
		cases: len(cases), representatives: representatives, varied: varied,
	}, nil
}

func preparePythonText(target AssessmentFunction, source, fixture, module string, chars *string) (assessmentExperiment, error) {
	input, err := assessmentTextInput(fixture, chars)
	if err != nil {
		return assessmentExperiment{}, err
	}
	whitespaceCheck := ""
	if chars == nil {
		whitespaceCheck = fmt.Sprintf(`if any(char.isspace() != (char in %s) for char in value):
        raise ValueError("Python runtime whitespace differs from the supported Unicode set")`, strconv.Quote(pythonTextWhitespace))
	}
	baseline := fmt.Sprintf(pythonTextBaseline, strconv.Quote(module), strconv.Quote(target.Function),
		strconv.Quote("/rr/src/"+target.Path), target.Line, whitespaceCheck, input.batch)
	return assessmentExperiment{
		baselineName: "baseline.py", baseline: []byte(baseline),
		baselineCommand: []string{"python3", "-I", "-B", "/rr/tools/baseline.py"},
		candidate:       []byte(source + fmt.Sprintf(assessmentTextRustMain, input.batch)),
		input:           input.data, batch: input.batch, cases: input.cases, representatives: input.representatives, varied: input.varied, text: true,
		limitations: []string{
			"Text assessment supports only one strip, lstrip or rstrip call, optionally with a literal character set.",
			"Default whitespace is checked against the Python runtime for the tested characters; isolated process samples include startup and input handling.",
		},
	}, nil
}

const pythonTextBaseline = `import contextlib, importlib, os, sys
sys.path.insert(0, "/rr/src")
with open(os.devnull, "w") as sink, contextlib.redirect_stdout(sink), contextlib.redirect_stderr(sink):
    module = importlib.import_module(%s)
function = getattr(module, %s)
if not hasattr(function, "__code__") or function.__code__.co_filename != %s or function.__code__.co_firstlineno != %d:
    raise ValueError("imported function does not match the profiled function")
tokens = iter(sys.stdin.read().split())
count = int(next(tokens))
for _ in range(count):
    value = bytes.fromhex(next(tokens)[1:]).decode("utf-8")
    %s
    expected = function(value)
    if type(expected) is not str:
        raise TypeError("expected a string result")
    for _ in range(%d):
        if function(value) != expected:
            raise ValueError("nondeterministic output")
    print("x" + expected.encode("utf-8").hex())
`

const assessmentTextRustMain = assessmentRustDecodeHex + `
fn run() -> Result<(), Box<dyn std::error::Error>> {
    use std::io::{self, Read};
    let mut input = String::new();
    io::stdin().read_to_string(&mut input)?;
    let mut tokens = input.split_whitespace();
    let count: usize = tokens.next().ok_or("missing count")?.parse()?;
    for _ in 0..count {
        let value = String::from_utf8(decode(tokens.next().ok_or("missing text")?)?)?;
        let expected = candidate(std::hint::black_box(&value));
        for _ in 0..%d {
            if candidate(std::hint::black_box(&value)) != expected {
                return Err("nondeterministic output".into());
            }
        }
        print!("x");
        for byte in expected.as_bytes() { print!("{:02x}", byte); }
        println!();
    }
    Ok(())
}
fn main() {
    if run().is_err() { eprintln!("candidate failed"); std::process::exit(1); }
}
`
