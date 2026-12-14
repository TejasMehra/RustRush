package rustrush

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestExtractHTTPArtifacts(t *testing.T) {
	makeArchive := func(header *tar.Header, data string) []byte {
		var buffer bytes.Buffer
		writer := tar.NewWriter(&buffer)
		if err := writer.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		return buffer.Bytes()
	}
	for _, tc := range []struct {
		name    string
		header  *tar.Header
		data    string
		wantErr bool
	}{
		{"normal", &tar.Header{Name: "bin/app", Mode: 0o755, Size: 3}, "app", false},
		{"traversal", &tar.Header{Name: "../bad", Mode: 0o600, Size: 1}, "x", true},
		{"absolute", &tar.Header{Name: "/bad", Mode: 0o600, Size: 1}, "x", true},
		{"symlink", &tar.Header{Name: "link", Typeflag: tar.TypeSymlink, Linkname: "/etc"}, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			err := extractHTTPArtifacts(bytes.NewReader(makeArchive(tc.header, tc.data)), root)
			if (err != nil) != tc.wantErr {
				t.Fatalf("got %v, want error %v", err, tc.wantErr)
			}
			if !tc.wantErr {
				content, err := os.ReadFile(filepath.Join(root, "bin", "app"))
				if err != nil || string(content) != tc.data {
					t.Fatalf("artifact %q, error %v", content, err)
				}
			}
		})
	}
}
