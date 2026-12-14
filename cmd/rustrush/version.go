package main

import (
	"fmt"
	"io"
)

// Set these with -ldflags when building a release.
var (
	version   = "dev"
	commit    = "unknown"
	buildDate = "unknown"
)

func printVersion(w io.Writer) {
	fmt.Fprintf(w, "rustrush %s (commit: %s, built: %s)\n", version, commit, buildDate)
}
