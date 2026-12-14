package rustrush

import (
	"archive/tar"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	httpArtifactBytes = 512 << 20
	httpArtifactFiles = 10000
)

// extractHTTPArtifacts accepts only bounded regular files and directories from
// the trusted archiver. The destination is a private, newly created directory.
func extractHTTPArtifacts(input io.Reader, destination string) error {
	archive := tar.NewReader(io.LimitReader(input, httpArtifactBytes+32<<20))
	var total int64
	files := 0
	for {
		header, err := archive.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read build artifact archive: %w", err)
		}
		name := header.Name
		if name == "." || name == "./" {
			if header.Typeflag != tar.TypeDir {
				return errors.New("invalid build artifact root")
			}
			continue
		}
		clean := path.Clean(name)
		if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") ||
			strings.HasPrefix(clean, "/") || strings.ContainsAny(name, "\\\x00") {
			return errors.New("unsafe path in build artifact archive")
		}
		files++
		if files > httpArtifactFiles {
			return errors.New("build artifacts exceed the file limit")
		}
		target := filepath.Join(destination, filepath.FromSlash(clean))
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o700); err != nil {
				return fmt.Errorf("create artifact directory: %w", err)
			}
		case tar.TypeReg, tar.TypeRegA:
			if header.Size < 0 || header.Size > httpArtifactBytes-total {
				return errors.New("build artifacts exceed the file or byte limit")
			}
			total += header.Size
			if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
				return fmt.Errorf("create artifact parent: %w", err)
			}
			mode := os.FileMode(0o600)
			if header.Mode&0o111 != 0 {
				mode |= 0o100
			}
			file, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
			if err != nil {
				return fmt.Errorf("create artifact: %w", err)
			}
			_, copyErr := io.CopyN(file, archive, header.Size)
			closeErr := file.Close()
			if err := errors.Join(copyErr, closeErr); err != nil {
				return fmt.Errorf("copy build artifact: %w", err)
			}
		default:
			return errors.New("build artifacts must not contain links or special files")
		}
	}
}
