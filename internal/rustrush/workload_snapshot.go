package rustrush

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func snapshotWorkloadDirectory(source, destination string) error {
	rel, err := filepath.Rel(source, destination)
	if err != nil {
		return fmt.Errorf("inspect project snapshot path: %w", err)
	}
	if rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
		return fmt.Errorf("temporary directory must not be inside the supplied project")
	}
	files, total := 0, int64(0)
	err = filepath.WalkDir(source, func(sourcePath string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(source, sourcePath)
		if err != nil {
			return err
		}
		target := filepath.Join(destination, relative)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("project contains an unsupported non-regular file or symlink: %s", relative)
		}
		files++
		if files > maxCopyFiles {
			return fmt.Errorf("project exceeds the %d-file snapshot limit", maxCopyFiles)
		}
		data, mode, err := readWorkloadFileLimit(sourcePath, "project file", maxCopyBytes-total)
		if err != nil {
			return fmt.Errorf("%s: %w", relative, err)
		}
		total += int64(len(data))
		if err := os.WriteFile(target, data, 0o600|(mode.Perm()&0o100)); err != nil {
			return fmt.Errorf("write project snapshot %s: %w", relative, err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("snapshot project: %w", err)
	}
	return nil
}
