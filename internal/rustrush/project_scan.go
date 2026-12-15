package rustrush

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	maxScanEntries = 10000
	maxScanBytes   = 16 << 20
	maxScanDepth   = 12
)

type scanSummary struct {
	entries   int
	bytes     int64
	truncated bool
}

// scanProject visits source files in lexical order without following symlinks.
func scanProject(root string, visit func(string, string, []byte)) (scanSummary, error) {
	var summary scanSummary
	visitEntry := func(path string, entry fs.DirEntry) error {
		summary.entries++
		if summary.entries > maxScanEntries {
			summary.truncated = true
			return fs.SkipAll
		}
		if sensitiveFilename(entry.Name()) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return fmt.Errorf("resolve source location: %w", err)
		}
		depth := strings.Count(rel, string(filepath.Separator)) + 1
		if entry.IsDir() {
			if skippedDirectory(entry.Name()) {
				return filepath.SkipDir
			}
			if depth >= maxScanDepth {
				summary.truncated = true
				return filepath.SkipDir
			}
			return nil
		}
		if depth > maxScanDepth || entry.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		language := languageFor(path)
		if language == "" && !projectMarker(entry.Name()) {
			return nil
		}

		info, err := entry.Info()
		if err != nil {
			return fmt.Errorf("inspect source metadata: %w", err)
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		switch entry.Name() {
		case "go.sum", "package-lock.json", "yarn.lock", "pnpm-lock.yaml", "Cargo.toml":
			visit(filepath.ToSlash(rel), language, nil)
			return nil
		}
		if info.Size() < 0 || info.Size() > maxSourceFileBytes {
			summary.truncated = true
			return nil
		}
		if summary.bytes+info.Size() > maxScanBytes {
			summary.truncated = true
			return fs.SkipAll
		}
		file, err := os.Open(path)
		if err != nil {
			return fmt.Errorf("open source file %s: %w", filepath.ToSlash(rel), err)
		}
		limit := min(int64(maxSourceFileBytes+1), int64(maxScanBytes)-summary.bytes)
		contents, readErr := io.ReadAll(io.LimitReader(file, limit))
		closeErr := file.Close()
		if readErr != nil {
			return fmt.Errorf("read source file %s: %w", filepath.ToSlash(rel), readErr)
		}
		if closeErr != nil {
			return fmt.Errorf("close source file %s: %w", filepath.ToSlash(rel), closeErr)
		}
		summary.bytes += int64(len(contents))
		if len(contents) > maxSourceFileBytes || summary.bytes > maxScanBytes {
			summary.truncated = true
			return fs.SkipAll
		}
		if bytes.IndexByte(contents, 0) >= 0 {
			return nil
		}
		visit(filepath.ToSlash(rel), language, contents)
		return nil
	}
	var walk func(string) error
	walk = func(path string) error {
		directory, err := os.Open(path)
		if err != nil {
			return fmt.Errorf("open project directory: %w", err)
		}
		remaining := maxScanEntries - summary.entries
		entries, readErr := directory.ReadDir(remaining + 1)
		closeErr := directory.Close()
		if readErr != nil && readErr != io.EOF {
			return fmt.Errorf("read project directory: %w", readErr)
		}
		if closeErr != nil {
			return fmt.Errorf("close project directory: %w", closeErr)
		}
		if len(entries) > remaining {
			summary.truncated = true
			return fs.SkipAll
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, entry := range entries {
			entryPath := filepath.Join(path, entry.Name())
			err := visitEntry(entryPath, entry)
			if err == fs.SkipAll {
				return err
			}
			if err != nil && err != filepath.SkipDir {
				return err
			}
			if err != filepath.SkipDir && entry.IsDir() {
				if err := walk(entryPath); err != nil {
					return err
				}
			}
		}
		return nil
	}
	err := walk(root)
	if err == fs.SkipAll {
		err = nil
	}
	return summary, err
}

func projectMarker(name string) bool {
	switch name {
	case "go.mod", "go.sum", "package.json", "package-lock.json", "yarn.lock", "pnpm-lock.yaml", "pyproject.toml", "requirements.txt", "setup.py", "Cargo.toml":
		return true
	default:
		return false
	}
}
