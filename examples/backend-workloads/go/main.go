package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
)

type record struct {
	id       int64
	active   bool
	price    int64
	quantity int64
}

func parseRecord(body string) (record, error) {
	var result record
	fields := strings.Split(body, ",")
	if len(fields) != 4 {
		return result, errors.New("record must contain id, active, unit_price_cents, and quantity")
	}
	names := []string{"id", "active", "unit_price_cents", "quantity"}
	values := make([]string, len(fields))
	for i, field := range fields {
		pair := strings.SplitN(field, ":", 2)
		if len(pair) != 2 || pair[0] != `"`+names[i]+`"` {
			return result, fmt.Errorf("record field %d is invalid", i+1)
		}
		values[i] = pair[1]
	}
	var err error
	if result.id, err = parseInteger(values[0]); err != nil {
		return result, errors.New("id must be an integer")
	}
	if values[1] != "true" && values[1] != "false" {
		return result, errors.New("active must be a boolean")
	}
	result.active = values[1] == "true"
	if result.price, err = parseInteger(values[2]); err != nil {
		return result, errors.New("unit_price_cents must be an integer")
	}
	if result.quantity, err = parseInteger(values[3]); err != nil {
		return result, errors.New("quantity must be an integer")
	}
	if result.id <= 0 || result.id > 1_000_000_000 || result.price < 0 || result.price > 1_000_000 ||
		result.quantity < 0 || result.quantity > 10_000 {
		return result, errors.New("record values are outside the supported range")
	}
	return result, nil
}

func parseInteger(text string) (int64, error) {
	value, err := strconv.ParseInt(text, 10, 64)
	if err != nil || strconv.FormatInt(value, 10) != text {
		return 0, errors.New("not a canonical decimal integer")
	}
	return value, nil
}

func parseRecords(input string) ([]record, error) {
	input = strings.TrimSpace(input)
	const prefix, suffix = `{"records":[`, `]}`
	if !strings.HasPrefix(input, prefix) || !strings.HasSuffix(input, suffix) {
		return nil, errors.New("input is not a records fixture")
	}
	body := strings.TrimSuffix(strings.TrimPrefix(input, prefix), suffix)
	if body == "" {
		return nil, errors.New("records must not be empty")
	}
	parts := strings.Split(body, "},{")
	if len(parts) > 1000 {
		return nil, errors.New("records must contain at most 1000 entries")
	}
	records := make([]record, 0, len(parts))
	for i, part := range parts {
		if i == 0 {
			part = strings.TrimPrefix(part, "{")
		}
		if i == len(parts)-1 {
			part = strings.TrimSuffix(part, "}")
		}
		item, err := parseRecord(part)
		if err != nil {
			return nil, fmt.Errorf("record %d: %w", i+1, err)
		}
		records = append(records, item)
	}
	return records, nil
}

func parseRequest(input string) (record, error) {
	input = strings.TrimSpace(input)
	const prefix, suffix = `{"request":{`, `}}`
	if !strings.HasPrefix(input, prefix) || !strings.HasSuffix(input, suffix) {
		return record{}, errors.New("input is not an API request fixture")
	}
	return parseRecord(strings.TrimSuffix(strings.TrimPrefix(input, prefix), suffix))
}

func run(inputPath string, iterations uint64) (string, error) {
	data, err := os.ReadFile(inputPath)
	if err != nil {
		return "", fmt.Errorf("read input: %w", err)
	}
	input := string(data)
	var output string
	switch {
	case strings.HasPrefix(input, `{"records":[`):
		for i := uint64(0); i < iterations; i++ {
			records, err := parseRecords(input)
			if err != nil {
				return "", err
			}
			active, units, gross := 0, int64(0), int64(0)
			for _, item := range records {
				if item.active {
					active++
					units += item.quantity
					gross += item.price * item.quantity
				}
			}
			output = fmt.Sprintf(`{"records":%d,"active":%d,"units":%d,"gross_cents":%d}`, len(records), active, units, gross)
		}
	case strings.HasPrefix(input, `{"request":{`):
		for i := uint64(0); i < iterations; i++ {
			item, err := parseRequest(input)
			if err != nil {
				return "", err
			}
			amount := int64(0)
			if item.active {
				amount = item.price * item.quantity
			}
			output = fmt.Sprintf(`{"id":%d,"accepted":%t,"amount_cents":%d}`, item.id, item.active, amount)
		}
	default:
		for i := uint64(0); i < iterations; i++ {
			if i > 0 {
				data, err = os.ReadFile(inputPath)
				if err != nil {
					return "", fmt.Errorf("read input: %w", err)
				}
			}
			hash := uint64(14695981039346656037)
			for _, value := range data {
				hash ^= uint64(value)
				hash *= 1099511628211
			}
			output = fmt.Sprintf(`{"bytes":%d,"fnv1a64":"%016x"}`, len(data), hash)
		}
	}
	return output, nil
}

func main() {
	input := flag.String("input", "", "workload fixture")
	iterations := flag.Uint64("iterations", 0, "number of operations")
	flag.Parse()
	if *input == "" || *iterations == 0 {
		fmt.Fprintln(os.Stderr, "--input and positive --iterations are required")
		os.Exit(2)
	}
	output, err := run(*input, *iterations)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(output)
}
