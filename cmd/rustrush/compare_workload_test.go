package main

import (
	"strings"
	"testing"
)

func TestCompareWorkloadValidation(t *testing.T) {
	for _, args := range [][]string{
		{"--baseline-run", "not-json"},
		{"--baseline-run", `["program",1]`},
		{"--candidate-run", "null"},
	} {
		if err := compareWorkload(args); err == nil || !strings.Contains(err.Error(), "JSON array") {
			t.Errorf("malformed command %v: %v", args, err)
		}
	}
	if err := compareWorkload(nil); err == nil || !strings.Contains(err.Error(), "--allow-execute") {
		t.Fatalf("expected consent error, got %v", err)
	}
	if err := run([]string{"compare", "--help"}); err != nil {
		t.Fatalf("compare help failed: %v", err)
	}
}
