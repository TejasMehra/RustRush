package rustrush

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"
)

// workloadOutputKey preserves exact bytes by default. JSON mode ignores
// whitespace and object key order, but retains the spelling of numbers.
func workloadOutputKey(output []byte, mode string) (string, error) {
	switch mode {
	case "exact":
	case "json":
		if !utf8.Valid(output) {
			return "", errors.New("JSON output is not valid UTF-8")
		}
		decoder := json.NewDecoder(bytes.NewReader(output))
		decoder.UseNumber()
		value, err := readWorkloadJSON(decoder, 0)
		if err != nil {
			return "", fmt.Errorf("invalid JSON output: %w", err)
		}
		if _, err := decoder.Token(); err != io.EOF {
			if err == nil {
				err = errors.New("multiple JSON values")
			}
			return "", fmt.Errorf("invalid JSON output: %w", err)
		}
		output, err = json.Marshal(value)
		if err != nil {
			return "", fmt.Errorf("normalize JSON output: %w", err)
		}
	default:
		return "", fmt.Errorf("unsupported output comparison %q", mode)
	}
	return "base64:" + base64.StdEncoding.EncodeToString(output), nil
}

func readWorkloadJSON(decoder *json.Decoder, depth int) (any, error) {
	if depth > 100 {
		return nil, errors.New("JSON nesting exceeds 100 levels")
	}
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	delimiter, compound := token.(json.Delim)
	if !compound {
		return token, nil
	}
	switch delimiter {
	case '{':
		object := make(map[string]any)
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			key, ok := keyToken.(string)
			if !ok {
				return nil, errors.New("object key is not a string")
			}
			if _, duplicate := object[key]; duplicate {
				return nil, fmt.Errorf("duplicate object key %q", key)
			}
			value, err := readWorkloadJSON(decoder, depth+1)
			if err != nil {
				return nil, err
			}
			object[key] = value
		}
		if _, err := decoder.Token(); err != nil {
			return nil, err
		}
		return object, nil
	case '[':
		array := make([]any, 0)
		for decoder.More() {
			value, err := readWorkloadJSON(decoder, depth+1)
			if err != nil {
				return nil, err
			}
			array = append(array, value)
		}
		if _, err := decoder.Token(); err != nil {
			return nil, err
		}
		return array, nil
	default:
		return nil, fmt.Errorf("unexpected JSON delimiter %q", delimiter)
	}
}
