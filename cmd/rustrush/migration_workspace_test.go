package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrationWorkspaceIsExplicitAndProtectsExistingFiles(t *testing.T) {
	root := t.TempDir()
	workspace := filepath.Join(root, "experiment")
	if err := createMigrationWorkspace(workspace); err != nil {
		t.Fatal(err)
	}
	candidate, err := os.ReadFile(filepath.Join(workspace, "candidate.rs"))
	if err != nil || !strings.Contains(string(candidate), "compile_error!") {
		t.Fatalf("placeholder must not compile: %q, %v", candidate, err)
	}
	readme := filepath.Join(workspace, "README.md")
	if err := os.WriteFile(readme, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := createMigrationWorkspace(workspace); err == nil {
		t.Fatal("existing workspace was accepted")
	}
	data, err := os.ReadFile(readme)
	if err != nil || string(data) != "keep" {
		t.Fatalf("existing file changed: %q, %v", data, err)
	}
	if err := guide([]string{"--json", "--workspace", filepath.Join(root, "other")}); err == nil {
		t.Fatal("JSON plus workspace should fail without writing")
	}
	if _, err := os.Stat(filepath.Join(root, "other")); !os.IsNotExist(err) {
		t.Fatalf("unexpected workspace write: %v", err)
	}
}
