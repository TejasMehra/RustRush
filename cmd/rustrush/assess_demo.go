package main

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/TejasMehra/RustRush/examples"
	"github.com/TejasMehra/RustRush/internal/rustrush"
)

func assessDemo(args []string) (err error) {
	flags := flag.NewFlagSet("assess demo", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Run an embedded synthetic automatic assessment in isolated Docker containers.")
		fmt.Fprintln(flags.Output(), "Requires local rust:1, golang:1.24, and the selected language image; images are not downloaded.")
		fmt.Fprintln(flags.Output(), "Usage: rustrush assess demo [--language python|python-records|python-record-count|python-record-total|go|javascript|typescript] --allow-execute")
		flags.PrintDefaults()
	}
	language := flags.String("language", "python", "example: python, python-records, python-record-count, python-record-total, go, javascript, or typescript")
	output := flags.String("out", "rustrush-assessment", "new report directory (default: first available rustrush-assessment[-N])")
	timeout := flags.Duration("timeout", 60*time.Second, "maximum time per container operation")
	repetitions := flags.Int("repetitions", rustrush.DefaultRepetitions, "paired benchmark repetitions (3 to 100)")
	allow := flags.Bool("allow-execute", false, "consent to execute the example in Docker")
	shareSafeHTML := flags.Bool("share-safe-html", false, "write an HTML summary without paths, source, input values or provider configuration")
	jsonOutput := flags.Bool("json", false, "write the assessment as JSON on stdout")
	verbose := flags.Bool("verbose", false, "show per-function profiling diagnostics")
	help, err := parseFlags(flags, args)
	if err != nil || help {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("assess demo accepts no project path")
	}
	outputExplicit := false
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "out" {
			outputExplicit = true
		}
	})
	if !outputExplicit {
		*output, err = nextAssessmentDemoOutput(*output)
		if err != nil {
			return err
		}
	}
	type demo struct{ directory, workload, target, image string }
	demos := map[string]demo{
		"python":              {"assessment-invoices", "workload.py", "app/invoices.py:invoice_total", "python:3"},
		"python-records":      {"assessment-records", "workload.py", "app/transactions.py:settled_transactions", "python:3"},
		"python-record-count": {"assessment-records", "workload.py", "app/transactions.py:pending_transaction_count", "python:3"},
		"python-record-total": {"assessment-records", "workload.py", "app/transactions.py:total_amount_cents", "python:3"},
		"go":                  {"", "invoice/total.go", "invoice/total.go:Total", ""},
		"javascript":          {"assessment-javascript", "invoice/total.js", "invoice/total.js:total", "node:22"},
		"typescript":          {"assessment-typescript", "invoice/total.ts", "invoice/total.ts:total", "node:22"},
	}
	selected, ok := demos[*language]
	if !ok {
		return fmt.Errorf("unsupported demo language %q; choose python, python-records, python-record-count, python-record-total, go, javascript, or typescript", *language)
	}
	images := "rust:1, golang:1.24"
	if selected.image != "" {
		images += " and " + selected.image
	}
	fmt.Fprintf(os.Stderr, "Synthetic %s example; not a production benchmark. Requires local Docker images %s; RustRush does not pull images.\n", *language, images)
	temporary, err := os.MkdirTemp("", "rustrush-assessment-demo-*")
	if err != nil {
		return fmt.Errorf("create demo workspace: %w", err)
	}
	defer func() {
		if cleanupErr := os.RemoveAll(temporary); cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("remove demo workspace: %w", cleanupErr))
		}
	}()
	if *language == "go" {
		if err := os.Mkdir(filepath.Join(temporary, "invoice"), 0o700); err != nil {
			return fmt.Errorf("prepare Go demo: %w", err)
		}
		if err := os.Mkdir(filepath.Join(temporary, "data"), 0o700); err != nil {
			return fmt.Errorf("prepare Go demo: %w", err)
		}
		for path, content := range map[string]string{
			"go.mod":            "module example.com/rustrush-demo\n\ngo 1.22\n",
			"invoice/total.go":  "package invoice\n\nfunc Total(values []int64) int64 {\n\tvar total int64\n\tfor _, value := range values {\n\t\tif value > 0 {\n\t\t\ttotal += value * 3\n\t\t}\n\t}\n\treturn total\n}\n",
			"data/amounts.json": "[120, -40, 200, 30]\n",
		} {
			if err := os.WriteFile(filepath.Join(temporary, filepath.FromSlash(path)), []byte(content), 0o600); err != nil {
				return fmt.Errorf("prepare Go demo: %w", err)
			}
		}
	} else {
		tree, err := fs.Sub(examples.AssessmentDemos, selected.directory)
		if err != nil {
			return fmt.Errorf("open embedded demo: %w", err)
		}
		err = fs.WalkDir(tree, ".", func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			destination := filepath.Join(temporary, filepath.FromSlash(path))
			if entry.IsDir() {
				return os.MkdirAll(destination, 0o700)
			}
			data, readErr := fs.ReadFile(tree, path)
			if readErr != nil {
				return readErr
			}
			return os.WriteFile(destination, data, 0o600)
		})
		if err != nil {
			return fmt.Errorf("prepare embedded demo: %w", err)
		}
	}
	projectArgs := []string{temporary, "--workload", selected.workload, "--input", "data/amounts.json",
		"--function", selected.target, "--out", *output, "--timeout", timeout.String(),
		"--repetitions", strconv.Itoa(*repetitions)}
	if *allow {
		projectArgs = append(projectArgs, "--allow-execute")
	}
	if *shareSafeHTML {
		projectArgs = append(projectArgs, "--share-safe-html")
	}
	if *jsonOutput {
		projectArgs = append(projectArgs, "--json")
	}
	if *verbose {
		projectArgs = append(projectArgs, "--verbose")
	}
	return assessProject(projectArgs, strings.ToLower(*language))
}

func nextAssessmentDemoOutput(base string) (string, error) {
	for i := 1; i <= 10000; i++ {
		path := base
		if i > 1 {
			path += "-" + strconv.Itoa(i)
		}
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			return path, nil
		} else if err != nil {
			return "", fmt.Errorf("inspect demo output %q: %w", path, err)
		}
	}
	return "", fmt.Errorf("no available demo output directory; choose one with --out")
}
