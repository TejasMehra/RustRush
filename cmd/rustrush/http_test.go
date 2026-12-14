package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHTTPCommandConsentAndMissingConfig(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.json")
	if err := httpCompare([]string{"--config", missing}); err == nil ||
		!strings.Contains(err.Error(), "--allow-execute") ||
		!strings.Contains(err.Error(), "--config") {
		t.Fatalf("missing explicit consent guidance: %v", err)
	}
	if err := httpCompare([]string{"--config", missing, "--allow-execute"}); err == nil ||
		!strings.Contains(err.Error(), "invalid HTTP configuration") {
		t.Fatalf("missing explicit configuration error: %v", err)
	}
	if err := httpCommand([]string{"--help"}); err != nil {
		t.Fatal(err)
	}
	if err := httpCommand([]string{"invalid"}); err == nil {
		t.Fatal("unknown HTTP subcommand must fail")
	}
}

func TestHTTPCommandDefaultConfigMissing(t *testing.T) {
	root := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(old); err != nil {
			t.Error(err)
		}
	})
	if err := httpCompare([]string{"--allow-execute"}); err == nil ||
		!strings.Contains(err.Error(), "rustrush http init") {
		t.Fatalf("missing configuration guidance: %v", err)
	}
	if err := os.WriteFile("rustrush.http.json", []byte("not JSON"), 0o600); err != nil {
		t.Fatal(err)
	}
	err = httpCompare([]string{"--config", "explicit-missing.json", "--allow-execute"})
	if err == nil || !strings.Contains(err.Error(), "explicit-missing.json") {
		t.Fatalf("explicit config must take precedence: %v", err)
	}
}
