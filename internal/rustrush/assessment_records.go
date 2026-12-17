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

type recordField struct {
	text  string
	isStr bool
	guard bool
	isInt bool
}

func assessmentRecordInput(fixture, key, match string, missingOK bool, guard *string, notEqual bool, mode string) (assessmentInput, error) {
	if mode != "filter" && mode != "js_filter" && mode != "any" && mode != "all" && mode != "sum" && mode != "sum_amount" {
		return assessmentInput{}, errors.New("unsupported record assessment mode")
	}
	data, err := os.ReadFile(fixture)
	if err != nil {
		return assessmentInput{}, fmt.Errorf("read snapshotted input fixture: %w", err)
	}
	if len(data) > 16<<10 || !utf8.Valid(data) || !validJSONUnicode(data) {
		return assessmentInput{}, errors.New("record fixture must be valid UTF-8 JSON with paired Unicode surrogates and at most 16 KiB")
	}
	var rows []json.RawMessage
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&rows); err != nil || rows == nil {
		return assessmentInput{}, errors.New("record fixture must be an array of records or an array of record arrays")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return assessmentInput{}, errors.New("record fixture must contain one JSON array")
	}
	cases := [][]json.RawMessage{rows}
	if len(rows) > 0 && len(bytes.TrimSpace(rows[0])) > 0 && bytes.TrimSpace(rows[0])[0] == '[' {
		cases = nil
		for _, raw := range rows {
			var row []json.RawMessage
			if err := json.Unmarshal(raw, &row); err != nil || row == nil {
				return assessmentInput{}, errors.New("all representative cases must be arrays of records")
			}
			cases = append(cases, row)
		}
	}
	if len(cases) > 10 {
		return assessmentInput{}, errors.New("record fixture must contain at most 10 representative cases")
	}
	representatives := len(cases)
	totalBytes, totalRecords := 0, 0
	haveSelected, haveRejected := false, false
	fields := make([][]recordField, len(cases))
	for i, row := range cases {
		if len(row) > 1000 {
			return assessmentInput{}, errors.New("each record case must contain at most 1000 records")
		}
		rowAny, rowAll := false, true
		for _, raw := range row {
			totalBytes += len(raw)
			totalRecords++
			var record map[string]json.RawMessage
			if err := json.Unmarshal(raw, &record); err != nil || record == nil {
				return assessmentInput{}, errors.New("each record must be a JSON object")
			}
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.UseNumber()
			if err := validateRecordValue(dec, 0, mode == "js_filter"); err != nil {
				return assessmentInput{}, err
			}
			guardPresent := true
			if guard != nil {
				_, guardPresent = record[*guard]
			}
			field, ok := record[key]
			if !ok && !missingOK && guardPresent {
				return assessmentInput{}, fmt.Errorf("every record must contain the filter key %q", key)
			}
			field = bytes.TrimSpace(field)
			var text string
			isString := len(field) > 0 && field[0] == '"'
			if isString {
				if err := json.Unmarshal(field, &text); err != nil {
					return assessmentInput{}, errors.New("invalid string filter value")
				}
			}
			isInt := false
			if mode == "sum_amount" {
				number, err := strconv.ParseInt(string(field), 10, 64)
				if err != nil {
					return assessmentInput{}, fmt.Errorf("record amount %q must be a signed 64-bit JSON integer", key)
				}
				text, isInt = string(field), true
				haveSelected = haveSelected || number != 0
				haveRejected = haveRejected || number == 0
			}
			fields[i] = append(fields[i], recordField{text, isString, guardPresent, isInt})
			selected := guardPresent && ((isString && text == match) != notEqual)
			rowAny = rowAny || selected
			rowAll = rowAll && selected
			if mode == "filter" || mode == "js_filter" || mode == "sum" {
				haveSelected = haveSelected || selected
				haveRejected = haveRejected || !selected
			}
		}
		if mode == "any" || mode == "all" {
			result := rowAny
			if mode == "all" {
				result = rowAll
			}
			haveSelected = haveSelected || result
			haveRejected = haveRejected || !result
		}
	}
	if totalBytes > 2048 {
		return assessmentInput{}, errors.New("representative records must total at most 2048 JSON bytes; reduce the fixture")
	}
	generated := []any{match, match + "-", "雪"}
	if mode == "sum_amount" {
		generated = []any{int64(0), int64(1), int64(-1)}
	} else if missingOK {
		generated[2] = nil
	}
	for _, field := range generated {
		record := map[string]any{key: field}
		if guard != nil && *guard != key {
			record[*guard] = true
		}
		if key != "rr_payload" {
			number := json.Number("9007199254740993")
			if mode == "js_filter" {
				number = json.Number("9007199254740991")
			}
			record["rr_payload"] = map[string]any{"enabled": true, "note": nil, "items": []any{"é", number}}
		}
		raw, err := json.Marshal(record)
		if err != nil {
			return assessmentInput{}, fmt.Errorf("encode generated record: %w", err)
		}
		totalBytes += len(raw)
		cases = append(cases, []json.RawMessage{raw})
		fieldText, isString := field.(string)
		isInt := false
		if number, ok := field.(int64); ok {
			fieldText, isInt = strconv.FormatInt(number, 10), true
		}
		fields = append(fields, []recordField{{fieldText, isString, true, isInt}})
	}
	last := []json.RawMessage{}
	lastFields := []recordField{}
	if guard != nil && *guard != key {
		raw, err := json.Marshal(map[string]any{key: match})
		if err != nil {
			return assessmentInput{}, fmt.Errorf("encode generated guard case: %w", err)
		}
		totalBytes += len(raw)
		last = append(last, raw)
		lastFields = append(lastFields, recordField{match, true, false, false})
	}
	if missingOK && (guard == nil || *guard != key) {
		record := map[string]any{}
		if guard != nil {
			record[*guard] = true
		}
		raw, err := json.Marshal(record)
		if err != nil {
			return assessmentInput{}, fmt.Errorf("encode generated missing-field case: %w", err)
		}
		totalBytes += len(raw)
		last = append(last, raw)
		lastFields = append(lastFields, recordField{"", false, true, false})
	}
	cases[len(cases)-1] = append(cases[len(cases)-1], last...)
	fields[len(fields)-1] = append(fields[len(fields)-1], lastFields...)
	if mode == "sum" {
		cases = append(cases, []json.RawMessage{cases[representatives][0], cases[representatives][0]})
		fields = append(fields, []recordField{fields[representatives][0], fields[representatives][0]})
		totalBytes += 2 * len(cases[representatives][0])
	}
	if mode == "sum_amount" {
		raw, err := json.Marshal(map[string]any{key: int64(9223372036854775807)})
		if err != nil {
			return assessmentInput{}, fmt.Errorf("encode generated amount case: %w", err)
		}
		cases = append(cases, []json.RawMessage{raw, raw})
		fields = append(fields, []recordField{{"9223372036854775807", false, true, true}, {"9223372036854775807", false, true, true}})
		totalBytes += 2 * len(raw)
	}
	cases = append(cases, []json.RawMessage{})
	fields = append(fields, []recordField{})
	outputRecords := totalRecords
	for _, row := range cases[representatives:] {
		outputRecords += len(row)
	}
	if 2*totalBytes+2*outputRecords+len(cases) > maxWorkloadOutputBytes {
		return assessmentInput{}, errors.New("record fixture and generated cases exceed the bounded output size")
	}
	batch := min(2_000_000, max(100, 4_000_000/max(1, totalRecords)))
	var input strings.Builder
	fmt.Fprintln(&input, len(cases))
	for i, row := range cases {
		fmt.Fprintln(&input, len(row))
		for j, record := range row {
			fmt.Fprintln(&input, "x"+hex.EncodeToString(record))
			field := fields[i][j]
			if field.isInt {
				fmt.Fprintln(&input, "i"+field.text)
			} else if field.isStr {
				fmt.Fprintln(&input, "x"+hex.EncodeToString([]byte(field.text)))
			} else {
				fmt.Fprintln(&input, "n")
			}
			if field.guard {
				fmt.Fprintln(&input, "1")
			} else {
				fmt.Fprintln(&input, "0")
			}
		}
	}
	return assessmentInput{data: []byte(input.String()), batch: batch, cases: len(cases), representatives: representatives, varied: haveSelected && haveRejected}, nil
}

func validateRecordValue(decoder *json.Decoder, depth int, safeNumbers bool) error {
	if depth > 16 {
		return errors.New("JSON record nesting must not exceed 16 levels")
	}
	value, err := decoder.Token()
	if err != nil {
		return fmt.Errorf("invalid JSON record: %w", err)
	}
	switch value := value.(type) {
	case nil, bool, string:
		return nil
	case json.Number:
		text := string(value)
		if strings.ContainsAny(text, ".eE") || len(text) > 128 {
			return errors.New("record numbers must be integers of at most 128 digits; floating-point values are unsupported")
		}
		if safeNumbers {
			n, err := strconv.ParseInt(text, 10, 64)
			if err != nil || n < -9007199254740991 || n > 9007199254740991 {
				return errors.New("JavaScript and TypeScript record numbers must be safe integers")
			}
		}
	case json.Delim:
		if value != '{' && value != '[' {
			return errors.New("invalid JSON record container")
		}
		seen := map[string]bool{}
		for decoder.More() {
			if value == '{' {
				token, err := decoder.Token()
				name, ok := token.(string)
				if err != nil || !ok {
					return errors.New("invalid JSON record key")
				}
				if seen[name] {
					return errors.New("duplicate JSON object keys are unsupported")
				}
				seen[name] = true
			}
			if err := validateRecordValue(decoder, depth+1, safeNumbers); err != nil {
				return err
			}
		}
		end, err := decoder.Token()
		if err != nil || value == '{' && end != json.Delim('}') || value == '[' && end != json.Delim(']') {
			return errors.New("invalid JSON record container")
		}
	default:
		return errors.New("unsupported JSON record value")
	}
	return nil
}

func validJSONUnicode(data []byte) bool {
	inString := false
	for i := 0; i < len(data); i++ {
		switch data[i] {
		case '"':
			inString = !inString
		case '\\':
			if !inString || i+1 >= len(data) {
				continue
			}
			i++
			if data[i] != 'u' || i+4 >= len(data) {
				continue
			}
			code, err := strconv.ParseUint(string(data[i+1:i+5]), 16, 16)
			if err != nil {
				return false
			}
			i += 4
			if code >= 0xDC00 && code <= 0xDFFF {
				return false
			}
			if code >= 0xD800 && code <= 0xDBFF {
				if i+6 >= len(data) || data[i+1] != '\\' || data[i+2] != 'u' {
					return false
				}
				low, err := strconv.ParseUint(string(data[i+3:i+7]), 16, 16)
				if err != nil || low < 0xDC00 || low > 0xDFFF {
					return false
				}
				i += 6
			}
		}
	}
	return true
}

func preparePythonRecordFilter(target AssessmentFunction, source, fixture, module, key, value string, missingOK bool, guard *string, notEqual bool, mode string) (assessmentExperiment, error) {
	input, err := assessmentRecordInput(fixture, key, value, missingOK, guard, notEqual, mode)
	if err != nil {
		return assessmentExperiment{}, err
	}
	checks := ""
	compare := `actual.len() != expected.len() || !actual.iter().zip(&expected).all(|(a, b)| std::ptr::eq(*a, *b))`
	output := `println!("{}", expected.iter().map(|record| record.encoded.as_str()).collect::<Vec<_>>().join(","));`
	resultChecks := `if type(expected) is not list or any(id(item) not in encodings for item in expected):
        raise TypeError("expected a list of unchanged input records")
`
	resultOutput := `print(",".join(encodings[id(item)] for item in expected))`
	limitations := []string{
		"Record correctness compares the ordered sequence of unchanged input records; it does not support transformations or new records.",
	}
	if mode == "any" || mode == "all" || mode == "sum" || mode == "sum_amount" {
		builtin := mode
		if mode == "sum_amount" {
			builtin = "sum"
		}
		checks = fmt.Sprintf(`if function.__globals__.get(%q, original_%s) is not original_%s or function.__builtins__.get(%q) is not original_%s:
    raise ValueError("the selected function shadows the built-in %s")
`, builtin, builtin, builtin, builtin, builtin, builtin)
		compare = "actual != expected"
		if mode == "sum" || mode == "sum_amount" {
			output = `println!("{}", expected);`
			resultChecks = `if type(expected) is not int:
        raise TypeError("expected an integer result")
`
			resultOutput = `print(expected)`
			limitations = []string{"Record summation supports only an unshadowed sum generator over the documented count or signed 64-bit amount domain."}
		} else {
			output = `println!("{}", if expected { 1 } else { 0 });`
			resultChecks = `if type(expected) is not bool:
        raise TypeError("expected a boolean result")
`
			resultOutput = `print(1 if expected else 0)`
			limitations = []string{"Record validation supports only an unshadowed any/all generator over the documented predicate."}
		}
	}
	baseline := fmt.Sprintf(pythonRecordBaseline, strconv.Quote(module), strconv.Quote(target.Function),
		strconv.Quote("/rr/src/"+target.Path), target.Line, checks, resultChecks, input.batch, resultOutput)
	return assessmentExperiment{
		baselineName: "baseline.py", baseline: []byte(baseline),
		baselineCommand: []string{"python3", "-I", "-B", "/rr/tools/baseline.py"},
		candidate:       []byte(source + fmt.Sprintf(assessmentRecordRustMain, compare, input.batch, compare, output)),
		input:           input.data, batch: input.batch, cases: input.cases, representatives: input.representatives, varied: input.varied, ready: true,
		incomparableReason: "The Rust candidate receives pre-extracted fields while Python performs dictionary lookups; these component measurements are not equivalent, so no performance conclusion is available.",
		limitations: append([]string{
			"Record predicates compare a selected field with a string literal, and amount sums require signed 64-bit integers; a missing subscript key is rejected unless a preceding membership guard excludes the record.",
			"JSON is decoded before measurement; the Rust candidate receives the selected field and carries each unchanged record as opaque JSON. JSON parsing is excluded, while result checking and output encoding remain timed.",
		}, limitations...),
	}, nil
}

const pythonRecordBaseline = `import contextlib, importlib, json, os, sys
original_any = any
original_all = all
original_sum = sum
sys.path.insert(0, "/rr/src")
with open(os.devnull, "w") as sink, contextlib.redirect_stdout(sink), contextlib.redirect_stderr(sink):
    module = importlib.import_module(%s)
function = getattr(module, %s)
if not hasattr(function, "__code__") or function.__code__.co_filename != %s or function.__code__.co_firstlineno != %d:
    raise ValueError("imported function does not match the profiled function")
%s
tokens = iter(sys.stdin.read().split())
count = int(next(tokens))
cases = []
for _ in range(count):
    size = int(next(tokens))
    values, encodings = [], {}
    for _ in range(size):
        raw = next(tokens)
        next(tokens)
        next(tokens)
        value = json.loads(bytes.fromhex(raw[1:]))
        values.append(value)
        encodings[id(value)] = raw
    expected = function(values)
    %s
    for _ in range(100):
        if function(values) != expected:
            raise ValueError("nondeterministic output during warm-up")
    cases.append((values, encodings, expected))
os.write(3, b"R")
if os.read(4, 1) != b"S":
    raise ValueError("measurement synchronization failed")
for values, encodings, expected in cases:
    for _ in range(%d):
        if function(values) != expected:
            raise ValueError("nondeterministic output")
    %s
`

const assessmentRecordRustMain = `
struct Record { encoded: String, field: Option<Vec<u8>>, guard: bool, amount: i64 }
` + assessmentRustDecodeHex + `
fn run() -> Result<(), Box<dyn std::error::Error>> {
    use std::io::{self, Read, Write};
    let mut input = String::new();
    io::stdin().read_to_string(&mut input)?;
    let mut tokens = input.split_whitespace();
    let count: usize = tokens.next().ok_or("missing count")?.parse()?;
    let mut cases = Vec::with_capacity(count);
    for _ in 0..count {
        let size: usize = tokens.next().ok_or("missing size")?.parse()?;
        let mut records = Vec::with_capacity(size);
        for _ in 0..size {
            let encoded = tokens.next().ok_or("missing record")?.to_owned();
            let field_token = tokens.next().ok_or("missing field")?;
            let amount = if let Some(value) = field_token.strip_prefix('i') { value.parse()? } else { 0 };
            let field = if field_token == "n" || field_token.starts_with('i') { None } else { Some(decode(field_token)?) };
            let guard = match tokens.next().ok_or("missing guard")? {
                "0" => false, "1" => true, _ => return Err("invalid guard".into()),
            };
            records.push(Record { encoded, field, guard, amount });
        }
        cases.push(records);
    }
    let mut expected_results = Vec::with_capacity(count);
    for records in &cases {
        let expected = candidate(std::hint::black_box(records));
        for _ in 0..100 {
            let actual = candidate(std::hint::black_box(records));
            if %s { return Err("nondeterministic output during warm-up".into()); }
        }
        expected_results.push(expected);
    }
    let mut ready = std::fs::OpenOptions::new().write(true).open("/dev/fd/3")?;
    let mut start = std::fs::File::open("/dev/fd/4")?;
    ready.write_all(b"R")?;
    let mut signal = [0];
    start.read_exact(&mut signal)?;
    if signal != *b"S" { return Err("invalid measurement signal".into()); }
    for (records, expected) in cases.iter().zip(expected_results) {
        for _ in 0..%d {
            let actual = candidate(std::hint::black_box(records));
            if %s {
                return Err("nondeterministic output".into());
            }
        }
        %s
    }
    Ok(())
}
fn main() {
    if run().is_err() { eprintln!("candidate failed"); std::process::exit(1); }
}
`

const assessmentRustDecodeHex = `
fn decode(token: &str) -> Result<Vec<u8>, Box<dyn std::error::Error>> {
    let bytes = token.strip_prefix('x').ok_or("invalid token")?.as_bytes();
    if bytes.len() %% 2 != 0 { return Err("invalid hex".into()); }
    let mut result = Vec::with_capacity(bytes.len() / 2);
    for pair in bytes.chunks_exact(2) {
        let text = std::str::from_utf8(pair)?;
        result.push(u8::from_str_radix(text, 16)?);
    }
    Ok(result)
}
`
