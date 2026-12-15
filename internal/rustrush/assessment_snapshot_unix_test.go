//go:build darwin || linux

package rustrush

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAssessmentSnapshotSelectsSourcesAndFixture(t *testing.T) {
	root, dst := t.TempDir(), t.TempDir()
	writeTestFile(t, filepath.Join(root, "app", "service.py"), "def work(): return 1\n")
	writeTestFile(t, filepath.Join(root, "data", "input.json"), "[1,2]\n")
	writeTestFile(t, filepath.Join(root, "data", "other.json"), "not copied")
	writeTestFile(t, filepath.Join(root, "secrets", "hidden.py"), "not copied")
	writeTestFile(t, filepath.Join(root, "node_modules", "hidden.py"), "not copied")
	if err := snapshotAssessmentProject(root, dst, filepath.Join("data", "input.json"), pythonAssessmentAdapter{}.includesSource); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"app/service.py", "data/input.json"} {
		if _, err := os.Stat(filepath.Join(dst, filepath.FromSlash(path))); err != nil {
			t.Fatalf("missing snapshot file %s: %v", path, err)
		}
	}
	for _, path := range []string{"data/other.json", "secrets/hidden.py", "node_modules/hidden.py"} {
		if _, err := os.Stat(filepath.Join(dst, filepath.FromSlash(path))); !os.IsNotExist(err) {
			t.Fatalf("unexpected snapshot file %s: %v", path, err)
		}
	}
}

func TestAssessmentSnapshotRejectsLinksAndOversizedFiles(t *testing.T) {
	t.Run("symlink", func(t *testing.T) {
		root, outside := t.TempDir(), t.TempDir()
		writeTestFile(t, filepath.Join(outside, "outside.py"), "private")
		if err := os.Symlink(filepath.Join(outside, "outside.py"), filepath.Join(root, "app.py")); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		if err := snapshotAssessmentProject(root, t.TempDir(), "", pythonAssessmentAdapter{}.includesSource); err == nil {
			t.Fatal("snapshot followed a symlink")
		}
	})
	t.Run("hardlink", func(t *testing.T) {
		root, outside := t.TempDir(), t.TempDir()
		source := filepath.Join(outside, "outside.py")
		writeTestFile(t, source, "private")
		if err := os.Link(source, filepath.Join(root, "app.py")); err != nil {
			t.Skipf("hardlinks unavailable: %v", err)
		}
		if err := snapshotAssessmentProject(root, t.TempDir(), "", pythonAssessmentAdapter{}.includesSource); err == nil {
			t.Fatal("snapshot accepted a hardlink")
		}
	})
	t.Run("size", func(t *testing.T) {
		root := t.TempDir()
		writeTestFile(t, filepath.Join(root, "app.py"), strings.Repeat("x", maxSourceFileBytes+1))
		if err := snapshotAssessmentProject(root, t.TempDir(), "", pythonAssessmentAdapter{}.includesSource); err == nil {
			t.Fatal("snapshot accepted an oversized source")
		}
	})
}
