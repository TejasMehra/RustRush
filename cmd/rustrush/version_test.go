package main

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
)

func TestVersionCommands(t *testing.T) {
	oldVersion, oldCommit, oldDate := version, commit, buildDate
	version, commit, buildDate = "v1.2.3", "abc123", "2026-01-02T03:04:05Z"
	defer func() { version, commit, buildDate = oldVersion, oldCommit, oldDate }()

	for _, command := range []string{"version", "--version"} {
		t.Run(command, func(t *testing.T) {
			reader, writer, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			oldStdout := os.Stdout
			os.Stdout = writer
			err = run([]string{command})
			os.Stdout = oldStdout
			writer.Close()
			output, readErr := io.ReadAll(reader)
			reader.Close()
			if err != nil || readErr != nil {
				t.Fatalf("run error: %v, read error: %v", err, readErr)
			}
			if want := "rustrush v1.2.3 (commit: abc123, built: 2026-01-02T03:04:05Z)\n"; string(output) != want {
				t.Fatalf("got %q, want %q", output, want)
			}
			if err := run([]string{command, "extra"}); err == nil || !strings.Contains(err.Error(), "takes no arguments") {
				t.Fatalf("expected argument error, got %v", err)
			}
		})
	}
}

func TestDefaultVersion(t *testing.T) {
	var out bytes.Buffer
	printVersion(&out)
	if got, want := out.String(), "rustrush dev (commit: unknown, built: unknown)\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestUsageExplainsOwnProjectWorkflow(t *testing.T) {
	var out bytes.Buffer
	printUsage(&out)
	for _, text := range []string{"synthetic", "equivalent Rust candidate", "rustrush init", "rustrush compare --allow-execute", "require Docker", "comparing saved reports does not"} {
		if !strings.Contains(out.String(), text) {
			t.Errorf("help missing %q", text)
		}
	}
}
