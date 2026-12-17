package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/TejasMehra/RustRush/internal/rustrush"
	"golang.org/x/term"
)

func assess(args []string) error {
	if len(args) > 0 && args[0] == "demo" {
		return assessDemo(args[1:])
	}
	return assessProject(args, "")
}

func assessProject(args []string, demoLanguage string) error {
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		args = append(append([]string{}, args[1:]...), args[0])
	}
	flags := flag.NewFlagSet("assess", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Profile a selected Python workload, Go, JavaScript or TypeScript function in isolated containers.")
		fmt.Fprintln(flags.Output(), "Requires supported JSON input cases, local toolchain images, and explicit execution consent.")
		fmt.Fprintln(flags.Output(), "Usage: rustrush assess [path] --workload SOURCE --input FIXTURE.json [--function PATH:NAME] --allow-execute")
		fmt.Fprintln(flags.Output(), "       rustrush assess demo [--language python|python-records|python-record-count|python-record-total|go|javascript|typescript] --allow-execute")
		fmt.Fprintln(flags.Output(), "Supports integer arrays, bounded Python/JavaScript/TypeScript records and restricted Python text operations; Go, JavaScript and TypeScript require an explicit function.")
		fmt.Fprintln(flags.Output(), "See https://github.com/TejasMehra/RustRush#automatic-assessment for exact restrictions.")
		flags.PrintDefaults()
	}
	workload := flags.String("workload", "", "Python workload script, Go source, JavaScript or TypeScript module relative to the project")
	input := flags.String("input", "", "supported JSON input fixture, relative to the project")
	target := flags.String("function", "", "profiled function as relative/path:Name (required for Go, JavaScript and TypeScript)")
	output := flags.String("out", "rustrush-assessment", "new directory for the assessment report and generated Rust")
	timeout := flags.Duration("timeout", 60*time.Second, "maximum time per container operation")
	repetitions := flags.Int("repetitions", rustrush.DefaultRepetitions, "paired benchmark repetitions (3 to 100)")
	allow := flags.Bool("allow-execute", false, "consent to execute the selected project workload in Docker")
	includeGoVendor := flags.Bool("include-go-vendor", false, "include reviewed Go vendor source and modules.txt for offline builds")
	generator := flags.String("generator", "deterministic", "candidate generation: deterministic, ai, or auto (AI supports narrow integer-array functions and Python text stripping)")
	aiProvider := flags.String("ai-provider", "", "explicit AI provider: openai-compatible")
	aiModel := flags.String("ai-model", "", "explicit AI model name")
	aiBaseURL := flags.String("ai-base-url", "", "AI provider base URL (HTTPS or HTTP loopback IP)")
	aiKeyEnv := flags.String("ai-key-env", "", "environment variable containing the AI API key, if required")
	aiTimeout := flags.Duration("ai-timeout", 30*time.Second, "maximum duration per AI provider request")
	aiMaxResponse := flags.Int64("ai-max-response-bytes", 256<<10, "maximum AI provider response size in bytes")
	aiAttempts := flags.Int("ai-attempts", 1, "maximum AI candidate generation attempts (1 to 3)")
	allowSource := flags.Bool("allow-source-transmission", false, "separately consent to transmitting the selected function to the configured AI provider")
	shareSafeHTML := flags.Bool("share-safe-html", false, "write an HTML summary without paths, source, input values or provider configuration")
	jsonOutput := flags.Bool("json", false, "write the assessment as JSON on stdout")
	verbose := flags.Bool("verbose", false, "show per-function profiling diagnostics")
	help, err := parseFlags(flags, args)
	if err != nil || help {
		return err
	}
	if flags.NArg() > 1 {
		return errors.New("assess accepts at most one project path")
	}
	project := "."
	if flags.NArg() == 1 {
		project = flags.Arg(0)
	}
	if *workload == "" && *target != "" {
		path, _, ok := strings.Cut(*target, ":")
		if ok && (strings.HasSuffix(path, ".go") || strings.HasSuffix(path, ".js") || strings.HasSuffix(path, ".cjs") || strings.HasSuffix(path, ".ts") || strings.HasSuffix(path, ".cts")) {
			*workload = path
			fmt.Fprintf(os.Stderr, "Using %s from the selected function; review it before consenting.\n", path)
		}
	}
	var detected rustrush.QuickstartDetection
	var discovery rustrush.AssessmentDiscovery
	if *workload == "" {
		var detectErr error
		detected, detectErr = rustrush.DetectQuickstartProject(project)
		if detectErr != nil {
			return fmt.Errorf("detect assessment project: %w", detectErr)
		}
		discovery, detectErr = rustrush.DiscoverAssessmentProject(project)
		if detectErr != nil {
			return fmt.Errorf("discover assessment sources: %w", detectErr)
		}
		if len(discovery.Languages) > 0 {
			fmt.Fprintf(os.Stderr, "Detected source languages: %s.\n", strings.Join(discovery.Languages, ", "))
		}
		if len(discovery.Frameworks) > 0 {
			fmt.Fprintf(os.Stderr, "Framework evidence: %s (not a compatibility guarantee).\n", strings.Join(discovery.Frameworks, ", "))
		}
		if discovery.Truncated {
			fmt.Fprintln(os.Stderr, "Project scan reached its limits; some sources may be missing.")
		}
		if len(discovery.Tests) > 0 {
			fmt.Fprintf(os.Stderr, "Possible tests: %s. Test data may not represent production workloads.\n", strings.Join(discovery.Tests, ", "))
		}
		if len(detected.BaselineLanguages) == 1 && detected.BaselineLanguages[0] == "python" &&
			len(detected.PythonEntrypoints) == 1 && len(discovery.Languages) == 1 &&
			discovery.Languages[0] == "Python" && len(discovery.Sources) == 1 &&
			discovery.Sources[0].Path == detected.PythonEntrypoints[0] && !discovery.Truncated {
			*workload = detected.PythonEntrypoints[0]
			fmt.Fprintf(os.Stderr, "Detected Python entry point %s; review it before consenting.\n", *workload)
		}
	}
	interactive := term.IsTerminal(int(os.Stdin.Fd()))
	reader := bufio.NewReader(os.Stdin)
	ask := func(prompt string) (string, error) {
		fmt.Fprint(os.Stderr, prompt)
		line, readErr := reader.ReadString('\n')
		if readErr != nil && !(errors.Is(readErr, io.EOF) && len(line) > 0) {
			return "", fmt.Errorf("read assessment response: %w", readErr)
		}
		return strings.TrimSpace(line), nil
	}
	if *workload == "" && interactive {
		if len(discovery.Sources) > 0 {
			fmt.Fprintln(os.Stderr, "Possible sources (static hints, not confirmed compatible):")
			for index, source := range discovery.Sources {
				name := source.Path
				if source.Function != "" && *target == "" {
					name += ":" + source.Function
				}
				fmt.Fprintf(os.Stderr, "  %d. %s (%s)\n", index+1, name, source.Language)
			}
		}
		sources := append(append([]string{}, detected.PythonEntrypoints...), detected.NodeEntrypoints...)
		if len(sources) > 0 {
			fmt.Fprintf(os.Stderr, "Possible entry points (select only a representative workload): %s\n", strings.Join(sources, ", "))
		}
		*workload, err = ask("Choose a source number or enter a Python script, Go source, JavaScript or TypeScript module path: ")
		if err != nil {
			return err
		}
		if index, parseErr := strconv.Atoi(*workload); parseErr == nil {
			if index < 1 || index > len(discovery.Sources) {
				return errors.New("source number is outside the suggested range; rerun and choose a listed number or enter a path")
			}
			source := discovery.Sources[index-1]
			*workload = source.Path
			if source.Function != "" {
				*target = source.Path + ":" + source.Function
			}
		}
	}
	if *input == "" && interactive {
		fmt.Fprintln(os.Stderr, "Choose representative JSON inputs for the selected function; do not use sensitive production data. See the assessment guide for supported shapes.")
		fixtures, detectErr := assessmentFixtureSuggestions(project)
		if detectErr != nil {
			return detectErr
		}
		if len(fixtures) > 0 {
			fmt.Fprintf(os.Stderr, "Possible fixtures (verify they represent the selected function): %s\n", strings.Join(fixtures, ", "))
		}
		*input, err = ask("Representative JSON fixture, relative to the project: ")
		if err != nil {
			return err
		}
	}
	if (strings.HasSuffix(*workload, ".go") || strings.HasSuffix(*workload, ".js") || strings.HasSuffix(*workload, ".cjs") || strings.HasSuffix(*workload, ".ts") || strings.HasSuffix(*workload, ".cts")) && *target == "" && interactive {
		*target, err = ask("Function as relative/path:Name: ")
		if err != nil {
			return err
		}
	}
	if *workload == "" || *input == "" {
		return errors.New("select a representative source and fixture: rustrush assess . --workload SOURCE --input FIXTURE.json --allow-execute")
	}
	if !*allow && interactive {
		answer, readErr := ask(fmt.Sprintf("Profile %q and run generated candidates in network-disabled Docker containers? Type yes to consent: ", *workload))
		if readErr != nil {
			return readErr
		}
		*allow = strings.EqualFold(answer, "yes")
	}
	if !*allow {
		return errors.New("review the selected project workload and add --allow-execute to consent")
	}
	if _, err := os.Lstat(*output); err == nil {
		return fmt.Errorf("assessment output %q already exists; choose a new --out directory", *output)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect assessment output: %w", err)
	}
	fmt.Fprintln(os.Stderr, "Checking the selected workload and fixture; if supported, profiling and Rust validation run in isolated containers. This may take a few minutes.")
	disclose := func(details rustrush.AssessmentAIDisclosure) error {
		fmt.Fprintf(os.Stderr, "AI source transmission: provider %s; endpoint %s; function %s in %s; approximately %d source bytes. Retries may resend this source and the model's previous candidate; fixture values are not sent.\n",
			details.Provider, details.Endpoint, details.Function, details.File, details.Bytes)
		if !*allowSource && interactive {
			answer, readErr := ask("Send this function source to the configured provider? Type yes to consent: ")
			if readErr != nil {
				return readErr
			}
			*allowSource = strings.EqualFold(answer, "yes")
		}
		if !*allowSource {
			return errors.New("source transmission was not authorized; use --allow-source-transmission only after reviewing the provider and selected function")
		}
		return nil
	}
	report, err := rustrush.RunAssessment(context.Background(), rustrush.AssessmentOptions{
		Project: project, Workload: *workload, Input: *input, Target: *target,
		Output: *output, Timeout: *timeout, Repetitions: *repetitions, AllowExecute: *allow, IncludeGoVendor: *includeGoVendor,
		Generator: *generator,
		AI: rustrush.AssessmentAIConfig{
			Provider: *aiProvider, Model: *aiModel, BaseURL: *aiBaseURL, APIKeyEnv: *aiKeyEnv,
			Timeout: *aiTimeout, MaxResponseBytes: *aiMaxResponse, MaxAttempts: *aiAttempts,
		},
		AuthorizeSourceTransmission: disclose,
	})
	if err != nil {
		return err
	}
	if err := writeAssessment(*output, report, demoLanguage); err != nil {
		return err
	}
	if *shareSafeHTML {
		if err := writeShareSafeAssessmentHTML(*output, report); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "Share-safe HTML: %s\n", filepath.Join(*output, "assessment.html"))
	}
	if *jsonOutput {
		return rustrush.WriteJSON(os.Stdout, report)
	}
	renderAssessment(os.Stdout, report)
	if *verbose {
		fmt.Printf("Profiled application functions (%s):\n", report.Profile.Method)
		for _, function := range report.Profile.Functions {
			if report.Profile.Method == "sampled_cpu" {
				fmt.Printf("  %s:%d %s: %.6fs sampled CPU (call counts unavailable)\n", function.Path, function.Line, function.Function, function.ExclusiveSeconds)
			} else {
				fmt.Printf("  %s:%d %s: %d calls, %.6fs exclusive, %.6fs cumulative\n", function.Path, function.Line, function.Function, function.Calls, function.ExclusiveSeconds, function.CumulativeSeconds)
			}
		}
	}
	fmt.Printf("\nReports: %s\n", filepath.Join(*output, "assessment.md"))
	return nil
}

func assessmentFixtureSuggestions(project string) ([]string, error) {
	var candidates []string
	for _, directory := range []string{".", "data", "fixtures", "testdata"} {
		info, err := os.Lstat(filepath.Join(project, directory))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("inspect fixture directory %q: %w", directory, err)
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		for _, name := range []string{"input.json", "inputs.json", "fixture.json", "fixtures.json"} {
			relative := filepath.Join(directory, name)
			info, err := os.Lstat(filepath.Join(project, relative))
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("inspect possible fixture %q: %w", relative, err)
			}
			if info.Mode().IsRegular() {
				candidates = append(candidates, filepath.ToSlash(relative))
			}
		}
	}
	return candidates, nil
}

func renderAssessment(output io.Writer, report rustrush.AssessmentReport) {
	fmt.Fprintf(output, "RustRush migration assessment (%s)\nWorkload: %s\nProfiled functions: %d\n", report.Language, report.Workload, len(report.Profile.Functions))
	if report.GeneratedRust != "" {
		fmt.Fprintln(output, "Rust candidate: automatically generated (candidate.rs)")
		if report.GenerationMethod != "" {
			fmt.Fprintf(output, "Generation method: %s\n", report.GenerationMethod)
		}
	} else {
		fmt.Fprintln(output, "Rust candidate: not generated")
	}
	if report.RepresentativeCases > 0 {
		fmt.Fprintf(output, "Inputs: %d user-provided, %d generated cases\n", report.RepresentativeCases, report.GeneratedCases)
	}
	if report.Target != nil {
		fmt.Fprintf(output, "Selected: %s:%d %s\n", report.Target.Path, report.Target.Line, report.Target.Function)
		if report.Profile.Method == "sampled_cpu" {
			fmt.Fprintf(output, "Observed sampled CPU time: %.6fs (not a wall-clock share)\n", report.Target.ExclusiveSeconds)
		} else {
			fmt.Fprintf(output, "Observed exclusive profile time: %.6fs (workload wall time %.6fs)\n", report.Target.ExclusiveSeconds, report.Profile.DurationSeconds)
		}
		if report.HotspotShare != nil {
			fmt.Fprintf(output, "Observed profile share: %.1f%% (instrumented wall time)\n", *report.HotspotShare*100)
		}
		if report.UpperBound != nil {
			fmt.Fprintf(output, "Theoretical workload upper bound: %.2fx if this hotspot took no time; excludes integration overhead.\n", *report.UpperBound)
		}
	}
	fmt.Fprintf(output, "Correctness: %s (%d cases)\nRecommendation: %s\n%s\n", report.Correctness, report.Cases, report.Recommendation, report.Reason)
	for _, measurement := range report.Measurements {
		fmt.Fprintf(output, "%s: %s", measurement.Name, measurement.Status)
		if measurement.Status == "measured" {
			fmt.Fprintf(output, ", median %.3f ms", float64(measurement.MedianNS)/1e6)
		}
		fmt.Fprintln(output)
	}
	if !report.PreExtractedFields && report.Correctness == "PASSED" && len(report.Measurements) == 2 &&
		report.Measurements[0].Status == "measured" && report.Measurements[1].Status == "measured" &&
		report.Measurements[0].MedianNS > 0 && report.Measurements[1].MedianNS > 0 {
		fmt.Fprintf(output, "Observed component ratio (original / Rust): %.2fx", float64(report.Measurements[0].MedianNS)/float64(report.Measurements[1].MedianNS))
		if report.Verdict == rustrush.VerdictInconclusive {
			fmt.Fprint(output, " (inconclusive; not a validated speedup)")
		}
		fmt.Fprintln(output)
	}
	for _, skip := range report.Skipped {
		fmt.Fprintf(output, "Skipped: %s\n", skip)
	}
	fmt.Fprintln(output, "The generated candidate is not integrated into your application; no production speedup is established.")
	fmt.Fprintln(output, "Next: review the generated Rust and report, then test representative application workloads before deciding.")
}

func writeAssessment(directory string, report rustrush.AssessmentReport, demoLanguage string) error {
	if err := os.Mkdir(directory, 0o700); err != nil {
		return fmt.Errorf("create new assessment directory: %w", err)
	}
	write := func(name string, content func(io.Writer) error) error {
		path := filepath.Join(directory, name)
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return fmt.Errorf("create assessment file: %w", err)
		}
		writeErr := content(file)
		closeErr := file.Close()
		if writeErr != nil {
			return fmt.Errorf("write assessment file: %w", writeErr)
		}
		if closeErr != nil {
			return fmt.Errorf("close assessment file: %w", closeErr)
		}
		return nil
	}
	if err := write("assessment.json", func(w io.Writer) error { return rustrush.WriteJSON(w, report) }); err != nil {
		return err
	}
	if err := write("assessment.md", func(w io.Writer) error {
		renderAssessment(w, report)
		fmt.Fprintln(w, "\nLimitations:")
		for _, limitation := range report.Limitations {
			fmt.Fprintf(w, "- %s\n", limitation)
		}
		if report.GenerationMethod == "ai-assisted" {
			function := ""
			if report.Target != nil {
				function = " --function " + report.Target.Path + ":" + report.Target.Function
			}
			fmt.Fprintf(w, "\nTo repeat, configure your provider again: `rustrush assess --workload %s --input %s%s --generator ai --ai-provider openai-compatible --ai-base-url YOUR_PROVIDER_URL --ai-model YOUR_MODEL --out NEW_REPORT_DIRECTORY --allow-execute`. Review and separately authorize source transmission; model output may vary. Add --ai-key-env if required.\n", report.Workload, report.Input, function)
		} else if demoLanguage != "" {
			fmt.Fprintf(w, "\nRepeat this synthetic demo with `rustrush assess demo --language %s --out NEW_REPORT_DIRECTORY --allow-execute`.\n", demoLanguage)
		} else {
			function := ""
			if report.Target != nil {
				function = " --function " + report.Target.Path + ":" + report.Target.Function
			}
			vendor := ""
			if report.GoVendor {
				vendor = " --include-go-vendor"
			}
			fmt.Fprintf(w, "\nRepeat from the project directory with `rustrush assess --workload %s --input %s%s%s --out NEW_REPORT_DIRECTORY --allow-execute`. Choose a new output directory and review the paths before running; do not share sensitive fixtures.\n", report.Workload, report.Input, function, vendor)
		}
		return nil
	}); err != nil {
		return err
	}
	if report.GeneratedRust != "" {
		if err := write("candidate.rs", func(w io.Writer) error {
			_, err := io.WriteString(w, report.GeneratedRust)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}
