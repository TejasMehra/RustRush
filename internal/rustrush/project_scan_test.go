package rustrush

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrationScanEntryAndByteLimits(t *testing.T) {
	t.Run("entry limit", func(t *testing.T) {
		root := t.TempDir()
		for i := 0; i <= maxScanEntries; i++ {
			path := filepath.Join(root, fmt.Sprintf("%05d.txt", i))
			file, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := file.Close(); err != nil {
				t.Fatal(err)
			}
		}
		result, err := Analyze(root)
		if err != nil || !result.Truncated || result.FilesInspected != 0 {
			t.Fatalf("entry limit not reported: %+v, %v", result, err)
		}
	})
	t.Run("byte limit", func(t *testing.T) {
		root := t.TempDir()
		contents := []byte(strings.Repeat("x", maxSourceFileBytes))
		for i := 0; i < maxScanBytes/maxSourceFileBytes+1; i++ {
			if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("%02d.py", i)), contents, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		result, err := Analyze(root)
		if err != nil || !result.Truncated || result.FilesInspected != maxScanBytes/maxSourceFileBytes {
			t.Fatalf("byte limit not reported: %+v, %v", result, err)
		}
	})
}
