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
	if err := snapshotAssessmentProject(root, dst, filepath.Join("data", "input.json"), pythonAssessmentAdapter{}.includesSource, false); err != nil {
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

		if err := snapshotAssessmentProject(root, t.TempDir(), "", pythonAssessmentAdapter{}.includesSource, false); err == nil {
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
		if err := snapshotAssessmentProject(root, t.TempDir(), "", pythonAssessmentAdapter{}.includesSource, false); err == nil {
			t.Fatal("snapshot accepted a hardlink")
		}
	})
	t.Run("size", func(t *testing.T) {
		root := t.TempDir()
		writeTestFile(t, filepath.Join(root, "app.py"), strings.Repeat("x", maxSourceFileBytes+1))
		if err := snapshotAssessmentProject(root, t.TempDir(), "", pythonAssessmentAdapter{}.includesSource, false); err == nil {
			t.Fatal("snapshot accepted an oversized source")
		}
	})
}

func TestAssessmentSnapshotGoVendorRequiresOptIn(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "go.mod"), "module example.com/project\n")
	writeTestFile(t, filepath.Join(root, "vendor", "modules.txt"), "# module\n")
	writeTestFile(t, filepath.Join(root, "vendor", "example.com", "dep", "dep.go"), "package dep\n")
	writeTestFile(t, filepath.Join(root, "vendor", "example.com", "dep", "dep_test.go"), "package dep\n")
	writeTestFile(t, filepath.Join(root, "vendor", "example.com", "dep", "private.json"), "not copied")
	writeTestFile(t, filepath.Join(root, "vendor", "example.com", "dep", "secret.go"), "not copied")
	for _, include := range []bool{false, true} {
		dst := t.TempDir()
		if err := snapshotAssessmentProject(root, dst, "", (&goAssessmentAdapter{}).includesSource, include); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{"vendor/modules.txt", "vendor/example.com/dep/dep.go"} {
			_, err := os.Stat(filepath.Join(dst, filepath.FromSlash(path)))
			if (err == nil) != include {
				t.Fatalf("include=%v, %s: %v", include, path, err)
			}
		}
		for _, path := range []string{"vendor/example.com/dep/dep_test.go", "vendor/example.com/dep/private.json", "vendor/example.com/dep/secret.go"} {
			if _, err := os.Stat(filepath.Join(dst, filepath.FromSlash(path))); !os.IsNotExist(err) {
				t.Fatalf("included excluded file %s: %v", path, err)
			}
		}
	}
}
