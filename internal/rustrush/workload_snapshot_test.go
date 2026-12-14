package rustrush

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSnapshotWorkloadDirectory(t *testing.T) {
	root := t.TempDir()
	source, dest := filepath.Join(root, "source"), filepath.Join(root, "snapshot")
	writeTestFile(t, filepath.Join(source, "nested", "input"), "original")
	if err := snapshotWorkloadDirectory(source, dest); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "nested", "input"), []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(source, "nested", "input"))
	if err != nil || string(data) != "original" {
		t.Fatalf("original changed: %q, %v", data, err)
	}
	if err := snapshotWorkloadDirectory(source, filepath.Join(source, "snapshot")); err == nil {
		t.Fatal("snapshot inside source was accepted")
	}
}

func TestSnapshotWorkloadRejectsSymlink(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	writeTestFile(t, filepath.Join(source, "file"), "data")
	if err := os.Symlink(filepath.Join(source, "file"), filepath.Join(source, "link")); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	if err := snapshotWorkloadDirectory(source, filepath.Join(root, "snapshot")); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("project symlink was accepted: %v", err)
	}
}

func TestSnapshotWorkloadRejectsOversizeProject(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	writeTestFile(t, filepath.Join(source, "large"), "")
	file, err := os.OpenFile(filepath.Join(source, "large"), os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(maxCopyBytes + 1); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := snapshotWorkloadDirectory(source, filepath.Join(root, "snapshot")); err == nil || !strings.Contains(err.Error(), "limit") {
		t.Fatalf("oversize project was accepted: %v", err)
	}
}
