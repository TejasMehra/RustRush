package rustrush

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
)

var assessmentIdentifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func assessmentIntegerInput(fixture string) ([]byte, int, error) {
	data, err := os.ReadFile(fixture)
	if err != nil {
		return nil, 0, fmt.Errorf("read snapshotted input fixture: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var values []any
	if err := decoder.Decode(&values); err != nil || values == nil {
		return nil, 0, errors.New("input fixture must be a JSON array of integers")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, 0, errors.New("input fixture must contain one JSON array")
	}
	if len(values) > 1000 {
		return nil, 0, errors.New("input fixture must contain at most 1000 integers")
	}
	parsed := make([]int64, len(values))
	for i, value := range values {
		number, ok := value.(json.Number)
		if !ok {
			return nil, 0, errors.New("fixture values must be JSON integers, not strings or other types")
		}
		parsed[i], err = strconv.ParseInt(string(number), 10, 64)
		if err != nil || parsed[i] < -1_000_000 || parsed[i] > 1_000_000 {
			return nil, 0, errors.New("fixture values must be integers between -1000000 and 1000000")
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
	return []byte(input.String()), batch, nil
}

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
%s
    Ok(())
}
fn main() {
    if run().is_err() {
        eprintln!("candidate failed");
        std::process::exit(1);
    }
}
`
