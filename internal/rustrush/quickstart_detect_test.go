package rustrush

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestDetectQuickstartProjectMarkersAndEntrypoints(t *testing.T) {
	root := t.TempDir()
	writeQuickstartFile(t, root, "go.mod", "module example.com/project\n")
	writeQuickstartFile(t, root, "main.go", "package main\nfunc main() {}\n")
	writeQuickstartFile(t, root, "cmd/main.go", "package main\nfunc main() {}\n")
	writeQuickstartFile(t, root, "pyproject.toml", "[project]\nname = 'project'\n")
	writeQuickstartFile(t, root, "requirements.txt", "")
	writeQuickstartFile(t, root, "main.py", "")
	writeQuickstartFile(t, root, "app.py", "")
	writeQuickstartFile(t, root, "package.json", "{}")
	writeQuickstartFile(t, root, "index.js", "")
	writeQuickstartFile(t, root, "main.js", "")
	writeQuickstartFile(t, root, "server.js", "")
	writeQuickstartFile(t, root, "other.py", "")
	writeQuickstartFile(t, root, "other.js", "")

	got, err := DetectQuickstartProject(root)
	if err != nil {
		t.Fatal(err)
	}
	want := QuickstartDetection{
		BaselineLanguages: []string{"go", "nodejs", "python"},
		GoEntrypoints:     []string{".", "cmd"},
		PythonEntrypoints: []string{"app.py", "main.py"},
		NodeEntrypoints:   []string{"index.js", "main.js", "server.js"},
		RustCandidates:    []string{},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("DetectQuickstartProject() = %#v, want %#v", got, want)
	}
}

func TestDetectQuickstartProjectUsesMarkersAndConventionalEntrypointsSeparately(t *testing.T) {
	root := t.TempDir()
	writeQuickstartFile(t, root, "main.py", "")
	writeQuickstartFile(t, root, "server.js", "")
	writeQuickstartFile(t, root, "main.go", "package main\nfunc {\n")
	writeQuickstartFile(t, root, "cmd/main.go", "package main\nfunc main() {}\n")

	got, err := DetectQuickstartProject(root)
	if err != nil {
		t.Fatal(err)
	}
	want := QuickstartDetection{
		BaselineLanguages: []string{"nodejs", "python"},
		GoEntrypoints:     []string{"cmd"},
		PythonEntrypoints: []string{"main.py"},
		NodeEntrypoints:   []string{"server.js"},
		RustCandidates:    []string{},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("DetectQuickstartProject() = %#v, want %#v", got, want)
	}
}

func TestDetectQuickstartProjectFindsMixedAndAmbiguousRustCandidates(t *testing.T) {
	root := t.TempDir()
	writeQuickstartFile(t, root, "go.mod", "module example.com/project\n")
	writeQuickstartFile(t, root, "package.json", "{}")
	writeQuickstartFile(t, root, "Cargo.toml", "[package]\n")
	writeQuickstartFile(t, root, "candidate.rs", "fn main() {}\n")
	writeQuickstartFile(t, root, "candidate/Cargo.toml", "[package]\n")
	writeQuickstartFile(t, root, "candidate/candidate.rs", "fn main() {}\n")
	writeQuickstartFile(t, root, "rust/candidate.rs", "fn main() {}\n")
	writeQuickstartFile(t, root, "elsewhere/Cargo.toml", "[package]\n")

	got, err := DetectQuickstartProject(root)
	if err != nil {
		t.Fatal(err)
	}
	want := QuickstartDetection{
		BaselineLanguages: []string{"go", "nodejs"},
		GoEntrypoints:     []string{},
		PythonEntrypoints: []string{},
		NodeEntrypoints:   []string{},
		RustCandidates:    []string{".", "candidate", "candidate.rs", "rust/candidate.rs"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("DetectQuickstartProject() = %#v, want %#v", got, want)
	}
}

func TestDetectQuickstartProjectEmptyAndInvalidRoot(t *testing.T) {
	empty := t.TempDir()
	got, err := DetectQuickstartProject(empty)
	if err != nil {
		t.Fatal(err)
	}
	want := QuickstartDetection{
		BaselineLanguages: []string{},
		GoEntrypoints:     []string{},
		PythonEntrypoints: []string{},
		NodeEntrypoints:   []string{},
		RustCandidates:    []string{},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("DetectQuickstartProject() = %#v, want %#v", got, want)
	}

	file := filepath.Join(empty, "file")
	if err := os.WriteFile(file, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := DetectQuickstartProject(file); err == nil {
		t.Fatal("DetectQuickstartProject() succeeded for a file root")
	}
	if _, err := DetectQuickstartProject(filepath.Join(empty, "missing")); err == nil {
		t.Fatal("DetectQuickstartProject() succeeded for a missing root")
	}
}

func TestDetectQuickstartProjectDoesNotGuessGoEntrypointOrFollowDirectorySymlinks(t *testing.T) {
	root := t.TempDir()
	writeQuickstartFile(t, root, "go.mod", "module example.com/project\n")
	writeQuickstartFile(t, root, "main.go", "package main\nfunc helper() {}\n")
	outside := t.TempDir()
	writeQuickstartFile(t, outside, "main.go", "package main\nfunc main() {}\n")
	if err := os.Symlink(outside, filepath.Join(root, "cmd")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	got, err := DetectQuickstartProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.GoEntrypoints) != 0 {
		t.Fatalf("guessed entrypoint or followed directory symlink: %v", got.GoEntrypoints)
	}
}

func writeQuickstartFile(t *testing.T, root, relative, contents string) {
	t.Helper()
	path := filepath.Join(root, relative)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}
