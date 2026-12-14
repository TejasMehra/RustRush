package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/TejasMehra/RustRush/internal/rustrush"
)

func compareWorkload(args []string) error {
	flags := flag.NewFlagSet("compare", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Compare your own programs in isolated containers, or use: rustrush compare <report-a.json> <report-b.json>")
		fmt.Fprintln(flags.Output(), "Commands are JSON arrays of arguments; no implicit shell is used.")
		fmt.Fprintln(flags.Output(), "Quickstart: rustrush init, then rustrush compare --allow-execute")
		fmt.Fprintln(flags.Output(), "Profile: rustrush compare --config rustrush.json --allow-execute [--out results] [--verbose]")
		fmt.Fprintln(flags.Output(), "Paths inside containers: /rr/src (project), /rr/out (build output), /rr/input/input.json (input).")
		fmt.Fprintln(flags.Output(), "Example (POSIX shell):")
		fmt.Fprintln(flags.Output(), `  rustrush compare --baseline-language python --baseline ./baseline.py --candidate ./candidate.rs --input ./input.json --allow-execute \`)
		fmt.Fprintln(flags.Output(), `    --baseline-run '["python3","baseline.py"]' --candidate-build '["rustc","candidate.rs","-o","/rr/out/app"]' --candidate-run '["/rr/out/app"]'`)
		flags.PrintDefaults()
	}
	config := flags.String("config", "", "versioned JSON workload profile")
	language := flags.String("baseline-language", "go", "baseline language: go, python, or nodejs")
	baseline := flags.String("baseline", "", "baseline project directory or single source file")
	candidate := flags.String("candidate", "", "Rust candidate project directory or single source file")
	input := flags.String("input", "", "input file, snapshotted for both programs")
	baselineBuild := flags.String("baseline-build", "", "optional baseline build command as a JSON argument array")
	candidateBuild := flags.String("candidate-build", "", "optional Rust build command as a JSON argument array")
	baselineRun := flags.String("baseline-run", "", "baseline run command as a JSON argument array")
	candidateRun := flags.String("candidate-run", "", "Rust run command as a JSON argument array")
	baselineDir := flags.String("baseline-workdir", ".", "baseline working directory relative to project")
	candidateDir := flags.String("candidate-workdir", ".", "candidate working directory relative to project")
	baselineImage := flags.String("baseline-image", "", "preinstalled local baseline image (never pulled)")
	candidateImage := flags.String("candidate-image", "", "preinstalled local Rust image (never pulled)")
	inputMode := flags.String("input-mode", "stdin", "deliver input on stdin or as file (stdin or file)")
	comparison := flags.String("comparison", "exact", "compare exact stdout bytes or JSON (exact or json)")
	repetitions := flags.Int("repetitions", rustrush.DefaultRepetitions, "paired repetitions (3 to 100)")
	timeout := flags.Duration("timeout", 30*time.Second, "maximum time per build or invocation")
	outDir := flags.String("out", "results", "directory for JSON, Markdown, and SVG reports")
	allow := flags.Bool("allow-execute", false, "consent to build and execute supplied programs")
	verbose := flags.Bool("verbose", false, "print the complete technical report")
	help, err := parseFlags(flags, args)
	if err != nil || help {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("workload compare does not accept positional arguments")
	}
	configSpecified, directFlags := false, false
	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "config":
			configSpecified = true
		case "allow-execute", "out", "verbose":
		default:
			directFlags = true
		}
	})
	if configSpecified || !directFlags {
		if *config == "" {
			if configSpecified {
				return errors.New("--config path must not be empty")
			}
			*config = "rustrush.json"
			if _, err := os.Lstat(*config); err != nil {
				if os.IsNotExist(err) {
					return errors.New("no rustrush.json found; run `rustrush init` to create one, or use `rustrush compare --config PATH --allow-execute`")
				}
				return fmt.Errorf("inspect rustrush.json: %w", err)
			}
		}
		var invalid string
		flags.Visit(func(f *flag.Flag) {
			if f.Name != "config" && f.Name != "allow-execute" && f.Name != "out" && f.Name != "verbose" {
				invalid = f.Name
			}
		})
		if invalid != "" {
			return fmt.Errorf("--%s cannot be combined with --config; only --out, --verbose and --allow-execute are allowed", invalid)
		}
		if !*allow {
			if configSpecified {
				return fmt.Errorf("review the configured programs, then run `rustrush compare --config %q --allow-execute`", *config)
			}
			return errors.New("review the configured programs, then run `rustrush compare --allow-execute`")
		}
		profile, err := rustrush.LoadWorkloadProfile(*config)
		if err != nil {
			return fmt.Errorf("invalid configuration %q: %w; fix the profile and retry", *config, err)
		}
		profile.Options.AllowExecute = *allow
		flags.Visit(func(f *flag.Flag) {
			if f.Name == "out" {
				profile.Output = *outDir
			}
		})
		profile.Output, err = rustrush.ValidateProfileOutput(profile.Output)
		if err != nil {
			return err
		}
		report, err := rustrush.RunOwnWorkload(context.Background(), profile.Options)
		if err != nil {
			return err
		}
		report.Assumptions["profile_version"] = "1"
		report.Assumptions["baseline_path"] = profile.Options.Baseline
		report.Assumptions["candidate_path"] = profile.Options.Candidate
		report.Assumptions["input_path"] = profile.Options.Input
		report.Assumptions["report_output_path"] = profile.Output
		report.Assumptions["timeout"] = profile.Options.Timeout.String()
		report.Assumptions["requested_repetitions"] = fmt.Sprint(profile.Options.Repetitions)
		return finishWorkloadComparison(report, profile.Output, *verbose)
	}
	parseCommand := func(label, text string) ([]string, error) {
		if text == "" {
			return nil, nil
		}
		var command []string
		if err := json.Unmarshal([]byte(text), &command); err != nil || command == nil {
			return nil, fmt.Errorf("%s must be a JSON array of strings", label)
		}
		return command, nil
	}
	baseBuild, err := parseCommand("--baseline-build", *baselineBuild)
	if err != nil {
		return err
	}
	rustBuild, err := parseCommand("--candidate-build", *candidateBuild)
	if err != nil {
		return err
	}
	baseRun, err := parseCommand("--baseline-run", *baselineRun)
	if err != nil {
		return err
	}
	rustRun, err := parseCommand("--candidate-run", *candidateRun)
	if err != nil {
		return err
	}
	report, err := rustrush.RunOwnWorkload(context.Background(), rustrush.OwnWorkloadOptions{
		BaselineLanguage: *language, Baseline: *baseline, Candidate: *candidate, Input: *input,
		BaselineBuild: baseBuild, CandidateBuild: rustBuild, BaselineRun: baseRun, CandidateRun: rustRun,
		BaselineWorkdir: *baselineDir, CandidateWorkdir: *candidateDir,
		BaselineImage: *baselineImage, CandidateImage: *candidateImage,
		InputMode: *inputMode, Comparison: *comparison, Repetitions: *repetitions, Timeout: *timeout, AllowExecute: *allow,
	})
	if err != nil {
		return err
	}
	return finishWorkloadComparison(report, *outDir, *verbose)
}

func finishWorkloadComparison(report rustrush.Report, outDir string, verbose bool) error {
	if err := rustrush.WriteReport(outDir, report); err != nil {
		return err
	}
	printBenchmarkResult(os.Stdout, report, outDir, verbose)
	for _, measurement := range report.Measurements {
		if measurement.Status == "timed_out" {
			return errors.New("comparison timed out; increase the profile's timeout (for example, \"timeout\": \"90s\"), or use --timeout 90s for a flag-based comparison")
		}
	}
	if report.Correctness == "FAILED" {
		return errors.New("program outputs did not match; check that both implementations handle the same input and inspect the report")
	}
	if report.Correctness != "PASSED_FOR_CHECKSUM" {
		return errors.New("comparison could not establish correctness; inspect the build or execution errors in the report")
	}
	for _, measurement := range report.Measurements {
		if measurement.Status != "measured" {
			return errors.New("comparison did not complete all measurements; see the report")
		}
	}
	return nil
}
