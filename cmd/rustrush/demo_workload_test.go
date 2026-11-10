package main

import (
	"strings"
	"testing"
)

func TestDemoRejectsUnsupportedWorkload(t *testing.T) {
	err := demo([]string{"--workload", "unknown"})
	if err == nil || !strings.Contains(err.Error(), "unsupported workload") {
		t.Fatalf("unexpected result for an unsupported workload: %v", err)
	}
}

func TestDemoBaselineLanguageIsLimitedToBundledWorkloads(t *testing.T) {
	err := demo([]string{"--workload", "cpu", "--baseline-language", "python"})
	if err == nil || !strings.Contains(err.Error(), "--baseline-language is only available") {
		t.Fatalf("unexpected result for baseline-language with legacy workload: %v", err)
	}
}

func TestDemoRejectsUnsupportedBundledBaselineLanguage(t *testing.T) {
	err := demo([]string{"--workload", "backend-api", "--baseline-language", "ruby"})
	if err == nil || !strings.Contains(err.Error(), "unsupported baseline language") {
		t.Fatalf("unexpected result for unsupported bundled baseline language: %v", err)
	}
}
