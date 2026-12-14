package rustrush

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
)

type QuickstartDetection struct {
	BaselineLanguages []string
	GoEntrypoints     []string
	PythonEntrypoints []string
	NodeEntrypoints   []string
	RustCandidates    []string
}

// DetectQuickstartProject inspects only conventional root files and direct
// candidate directories. It never executes project code or follows detected
// symlinks.
func DetectQuickstartProject(root string) (QuickstartDetection, error) {
	result := QuickstartDetection{
		BaselineLanguages: []string{},
		GoEntrypoints:     []string{},
		PythonEntrypoints: []string{},
		NodeEntrypoints:   []string{},
		RustCandidates:    []string{},
	}

	absolute, err := filepath.Abs(root)
	if err != nil {
		return QuickstartDetection{}, fmt.Errorf("resolve project path: %w", err)
	}
	info, err := os.Lstat(absolute)
	if err != nil {
		return QuickstartDetection{}, fmt.Errorf("inspect project path: %w", err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return QuickstartDetection{}, fmt.Errorf("project path %q is not a directory", root)
	}

	languages := map[string]bool{}
	for _, marker := range []struct {
		file, language string
	}{
		{"go.mod", "go"},
		{"pyproject.toml", "python"},
		{"requirements.txt", "python"},
		{"package.json", "nodejs"},
	} {
		exists, err := quickstartRegularFile(absolute, marker.file)
		if err != nil {
			return QuickstartDetection{}, err
		}
		if exists {
			languages[marker.language] = true
		}
	}
	for _, entry := range []struct {
		file, directory string
	}{
		{"main.go", "."},
		{filepath.Join("cmd", "main.go"), "cmd"},
	} {
		if entry.directory != "." {
			directory, err := quickstartDirectory(absolute, entry.directory)
			if err != nil {
				return QuickstartDetection{}, err
			}
			if !directory {
				continue
			}
		}
		mainPackage, err := quickstartGoMain(absolute, entry.file)
		if err != nil {
			return QuickstartDetection{}, err
		}
		if mainPackage {
			result.GoEntrypoints = append(result.GoEntrypoints, entry.directory)
		}
	}

	for _, file := range []string{"main.py", "app.py"} {
		exists, err := quickstartRegularFile(absolute, file)
		if err != nil {
			return QuickstartDetection{}, err
		}
		if exists {
			result.PythonEntrypoints = append(result.PythonEntrypoints, file)
			languages["python"] = true
		}
	}
	for _, file := range []string{"index.js", "main.js", "server.js"} {
		exists, err := quickstartRegularFile(absolute, file)
		if err != nil {
			return QuickstartDetection{}, err
		}
		if exists {
			result.NodeEntrypoints = append(result.NodeEntrypoints, file)
			languages["nodejs"] = true
		}
	}
	result.BaselineLanguages = result.BaselineLanguages[:0]
	for language := range languages {
		result.BaselineLanguages = append(result.BaselineLanguages, language)
	}

	rootCargo, err := quickstartRegularFile(absolute, "Cargo.toml")
	if err != nil {
		return QuickstartDetection{}, err
	}
	if rootCargo {
		result.RustCandidates = append(result.RustCandidates, ".")
	}
	rootCandidate, err := quickstartRegularFile(absolute, "candidate.rs")
	if err != nil {
		return QuickstartDetection{}, err
	}
	if rootCandidate {
		result.RustCandidates = append(result.RustCandidates, "candidate.rs")
	}
	for _, directory := range []string{"candidate", "rust"} {
		isDirectory, err := quickstartDirectory(absolute, directory)
		if err != nil {
			return QuickstartDetection{}, err
		}
		if !isDirectory {
			continue
		}
		cargo, err := quickstartRegularFile(absolute, filepath.Join(directory, "Cargo.toml"))
		if err != nil {
			return QuickstartDetection{}, err
		}
		if cargo {
			result.RustCandidates = append(result.RustCandidates, directory)
			continue
		}
		candidate, err := quickstartRegularFile(absolute, filepath.Join(directory, "candidate.rs"))
		if err != nil {
			return QuickstartDetection{}, err
		}
		if candidate {
			result.RustCandidates = append(result.RustCandidates, filepath.ToSlash(filepath.Join(directory, "candidate.rs")))
		}
	}

	sort.Strings(result.BaselineLanguages)
	sort.Strings(result.GoEntrypoints)
	sort.Strings(result.PythonEntrypoints)
	sort.Strings(result.NodeEntrypoints)
	sort.Strings(result.RustCandidates)
	return result, nil
}

func quickstartRegularFile(root, relative string) (bool, error) {
	path := filepath.Join(root, relative)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("inspect %s: %w", relative, err)
	}
	return info.Mode().IsRegular(), nil
}

func quickstartDirectory(root, relative string) (bool, error) {
	path := filepath.Join(root, relative)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("inspect %s: %w", relative, err)
	}
	return info.IsDir() && info.Mode()&os.ModeSymlink == 0, nil
}

func quickstartGoMain(root, relative string) (bool, error) {
	exists, err := quickstartRegularFile(root, relative)
	if err != nil || !exists {
		return false, err
	}
	path := filepath.Join(root, relative)
	source, err := os.ReadFile(path)
	if err != nil {
		return false, fmt.Errorf("read %s: %w", relative, err)
	}
	file, err := parser.ParseFile(token.NewFileSet(), path, source, 0)
	if err != nil {
		return false, nil
	}
	if file.Name.Name != "main" {
		return false, nil
	}
	for _, decl := range file.Decls {
		function, ok := decl.(*ast.FuncDecl)
		if ok && function.Recv == nil && function.Name.Name == "main" &&
			function.Type.Params.NumFields() == 0 &&
			(function.Type.Results == nil || function.Type.Results.NumFields() == 0) {
			return true, nil
		}
	}
	return false, nil
}
