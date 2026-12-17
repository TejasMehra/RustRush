//go:build darwin || linux

package rustrush

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/sys/unix"
)

// snapshotAssessmentProject copies adapter-selected sources and the selected fixture.
// Directory-relative opens prevent symlink swaps from escaping the project.
func snapshotAssessmentProject(root, destination, fixture string, includesSource func(string) bool, includeGoVendor bool) error {
	fd, err := unix.Open(root, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("open assessment project: %w", err)
	}
	dir := os.NewFile(uintptr(fd), "project")
	defer dir.Close()

	count, total := 0, int64(0)
	var walk func(*os.File, string, int) error
	walk = func(parent *os.File, relative string, depth int) error {
		entries, err := parent.ReadDir(maxScanEntries - count + 1)
		if err != nil && err != io.EOF {
			return fmt.Errorf("read project directory: %w", err)
		}
		if len(entries) > maxScanEntries-count {
			return fmt.Errorf("assessment project exceeds %d entries", maxScanEntries)
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, entry := range entries {
			count++
			if count > maxScanEntries {
				return fmt.Errorf("assessment project exceeds %d entries", maxScanEntries)
			}
			name := entry.Name()
			if sensitiveFilename(name) {
				continue
			}
			path := filepath.Join(relative, name)
			if entry.IsDir() {
				if skippedDirectory(name) && !(includeGoVendor && path == "vendor") {
					continue
				}
				if depth >= maxScanDepth {
					return fmt.Errorf("assessment project exceeds depth %d", maxScanDepth)
				}
				childFD, err := unix.Openat(int(parent.Fd()), name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
				if err != nil {
					return fmt.Errorf("open project directory %s: %w", filepath.ToSlash(path), err)
				}
				child := os.NewFile(uintptr(childFD), name)
				err = walk(child, path, depth+1)
				closeErr := child.Close()
				if err != nil {
					return err
				}
				if closeErr != nil {
					return fmt.Errorf("close project directory: %w", closeErr)
				}
				continue
			}
			inVendor := includeGoVendor && strings.HasPrefix(path, "vendor"+string(filepath.Separator))
			include := includesSource(path) || filepath.Clean(path) == fixture
			if inVendor {
				include = path == filepath.Join("vendor", "modules.txt") ||
					strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go")
			}
			if !include {
				continue
			}
			fileFD, err := unix.Openat(int(parent.Fd()), name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
			if err != nil {
				return fmt.Errorf("open project file %s: %w", filepath.ToSlash(path), err)
			}
			file := os.NewFile(uintptr(fileFD), name)
			var stat unix.Stat_t
			statErr := unix.Fstat(fileFD, &stat)
			if statErr != nil || stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Nlink != 1 {
				file.Close()
				return fmt.Errorf("project file %s must be a regular, non-hardlinked file", filepath.ToSlash(path))
			}
			remaining := int64(maxScanBytes) - total
			limit := min(int64(maxSourceFileBytes), remaining)
			data, readErr := io.ReadAll(io.LimitReader(file, limit+1))
			closeErr := file.Close()
			if readErr != nil {
				return fmt.Errorf("read project file %s: %w", filepath.ToSlash(path), readErr)
			}
			if closeErr != nil {
				return fmt.Errorf("close project file %s: %w", filepath.ToSlash(path), closeErr)
			}
			if int64(len(data)) > limit {
				return fmt.Errorf("project file %s exceeds assessment size limits", filepath.ToSlash(path))
			}
			total += int64(len(data))
			target := filepath.Join(destination, path)
			if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
				return fmt.Errorf("create snapshot directory: %w", err)
			}
			if err := os.WriteFile(target, data, 0o600); err != nil {
				return fmt.Errorf("write project snapshot: %w", err)
			}
		}
		return nil
	}
	return walk(dir, "", 1)
}
