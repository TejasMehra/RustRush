package rustrush

import (
	"errors"
	"fmt"
	"io"
	"os"
)

func readWorkloadFile(path, label string) ([]byte, os.FileMode, error) {
	return readWorkloadFileLimit(path, label, maxSourceFileBytes)
}

func readWorkloadFileLimit(path, label string, limit int64) ([]byte, os.FileMode, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, 0, fmt.Errorf("inspect %s: %w", label, err)
	}
	if !info.Mode().IsRegular() {
		return nil, 0, fmt.Errorf("%s must be a regular file, not a symlink", label)
	}
	if info.Size() < 0 || info.Size() > limit {
		return nil, 0, fmt.Errorf("%s exceeds the %d byte limit", label, limit)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, 0, fmt.Errorf("open %s: %w", label, err)
	}
	opened, statErr := file.Stat()
	if statErr != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		closeErr := file.Close()
		return nil, 0, errors.Join(fmt.Errorf("%s changed while it was being opened", label), statErr, closeErr)
	}
	data, readErr := io.ReadAll(io.LimitReader(file, limit+1))
	closeErr := file.Close()
	if readErr != nil || closeErr != nil {
		return nil, 0, fmt.Errorf("read %s: %w", label, errors.Join(readErr, closeErr))
	}
	if int64(len(data)) > limit {
		return nil, 0, fmt.Errorf("%s exceeds the %d byte limit", label, limit)
	}
	return data, info.Mode(), nil
}
