package main

import (
	"fmt"
	"os"
	"path/filepath"
)

func createMigrationWorkspace(path string) error {
	if err := os.Mkdir(path, 0o700); err != nil {
		return fmt.Errorf("create new migration workspace %q (existing paths are never overwritten): %w", path, err)
	}
	files := []struct{ name, contents string }{
		{"README.md", `# Migration experiment (incomplete)

This directory is a starting point, not benchmark evidence. No application
code was copied, translated, or executed. The Rust placeholder deliberately
does not compile.

1. Profile representative traffic. Choose one operation or endpoint and record
   where CPU time, allocations, database waits, and external requests occur.
2. Record representative, non-sensitive inputs and expected outputs, including
   errors and edge cases. Keep secrets out of the workspace and reports.
3. Write a baseline adapter for the chosen operation and an equivalent Rust
   implementation. Preserve behavior; do not benchmark the placeholder.
4. For an executable operation run ` + "`rustrush init`" + ` in a suitable project
   directory. For an HTTP endpoint use ` + "`rustrush http init`" + `. Supply and
   review the actual paths, commands, fixtures, and comparison settings.
5. After reviewing the configuration, run ` + "`rustrush compare --allow-execute`" + `
   or ` + "`rustrush http compare --allow-execute`" + `. These commands execute
   the code you provide. Docker and the required local images are needed.
6. Check correctness, measurement warnings, and repeated representative runs.
   Matching one fixture is not proof of equivalence; inconclusive results do
   not establish a speedup or predict production performance.
`},
		{"candidate.rs", "// INCOMPLETE: implement the same behavior as your baseline before benchmarking.\ncompile_error!(\"replace this placeholder with an equivalent Rust implementation\");\n"},
	}
	for _, file := range files {
		target := filepath.Join(path, file.name)
		f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return fmt.Errorf("create %s; workspace may be incomplete: %w", target, err)
		}
		_, writeErr := f.WriteString(file.contents)
		closeErr := f.Close()
		if writeErr != nil {
			return fmt.Errorf("write %s; workspace may be incomplete: %w", target, writeErr)
		}
		if closeErr != nil {
			return fmt.Errorf("close %s; workspace may be incomplete: %w", target, closeErr)
		}
	}
	return nil
}
