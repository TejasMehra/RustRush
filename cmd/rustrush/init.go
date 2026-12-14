package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/TejasMehra/RustRush/internal/rustrush"
	"golang.org/x/term"
)

type initOptions struct {
	language, baseline, candidate, input                     string
	baselineBuild, baselineRun, candidateBuild, candidateRun string
	inputMode, comparison                                    string
	force                                                    bool
	provided                                                 map[string]bool
}

func initProjectCommand(args []string) error {
	var options initOptions
	flags := flag.NewFlagSet("init", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Create rustrush.json without building or running project code.")
		fmt.Fprintln(flags.Output(), "Build and run commands are JSON arrays of arguments, not shell commands.")
		flags.PrintDefaults()
	}
	flags.StringVar(&options.language, "baseline-language", "", "baseline language: go, python, or nodejs")
	flags.StringVar(&options.baseline, "baseline", "", "baseline project directory or source file")
	flags.StringVar(&options.candidate, "candidate", "", "equivalent Rust project directory or source file")
	flags.StringVar(&options.input, "input", "", "representative input file")
	flags.StringVar(&options.baselineBuild, "baseline-build", "", "baseline build command as JSON array; empty means no build")
	flags.StringVar(&options.baselineRun, "baseline-run", "", "baseline run command as JSON array")
	flags.StringVar(&options.candidateBuild, "candidate-build", "", "candidate build command as JSON array; empty means no build")
	flags.StringVar(&options.candidateRun, "candidate-run", "", "candidate run command as JSON array")
	flags.StringVar(&options.inputMode, "input-mode", "stdin", "deliver input via stdin or file")
	flags.StringVar(&options.comparison, "comparison", "exact", "compare exact bytes or JSON")
	flags.BoolVar(&options.force, "force", false, "explicitly confirm replacement of an existing rustrush.json")
	help, err := parseFlags(flags, args)
	if err != nil || help {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("init does not accept positional arguments")
	}
	options.provided = make(map[string]bool)
	flags.Visit(func(item *flag.Flag) { options.provided[item.Name] = true })
	return initProject(".", options, os.Stdin, os.Stdout, term.IsTerminal(int(os.Stdin.Fd())))
}

func initProject(root string, options initOptions, input io.Reader, output io.Writer, interactive bool) (err error) {
	root, err = filepath.Abs(root)
	if err != nil {
		return fmt.Errorf("resolve project directory: %w", err)
	}
	detection, err := rustrush.DetectQuickstartProject(root)
	if err != nil {
		return fmt.Errorf("inspect project: %w", err)
	}
	configPath := filepath.Join(root, "rustrush.json")
	existing, err := os.Lstat(configPath)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("inspect existing configuration: %w", err)
	}
	if err == nil && !existing.Mode().IsRegular() {
		return errors.New("rustrush.json exists but is not a regular file; refusing to replace it")
	}
	reader := bufio.NewReader(input)
	ask := func(label, flagName, current, defaultValue string, required bool) (string, error) {
		if options.provided[flagName] {
			if required && strings.TrimSpace(current) == "" {
				return "", fmt.Errorf("--%s must not be empty", flagName)
			}
			return current, nil
		}
		if !interactive {
			if defaultValue != "" || !required {
				return defaultValue, nil
			}
			return "", fmt.Errorf("non-interactive setup needs --%s; provide it or run `rustrush init` in a terminal", flagName)
		}
		prompt := label
		if defaultValue != "" {
			prompt += " [" + defaultValue + "]"
		}
		if _, err := fmt.Fprint(output, prompt+": "); err != nil {
			return "", fmt.Errorf("write setup prompt: %w", err)
		}
		line, readErr := reader.ReadString('\n')
		if readErr != nil && !(errors.Is(readErr, io.EOF) && len(line) > 0) {
			return "", fmt.Errorf("read %s: %w", label, readErr)
		}
		value := strings.TrimSpace(line)
		if value == "" {
			value = defaultValue
		}
		if required && value == "" {
			return "", fmt.Errorf("%s is required; run `rustrush init` again", label)
		}
		return value, nil
	}
	if existing != nil && !options.force {
		if !interactive {
			return errors.New("rustrush.json already exists; it was not changed (use --force to explicitly replace it)")
		}
		confirmation, err := ask("Replace existing rustrush.json? Type yes to confirm", "confirm", "", "", false)
		if err != nil {
			return err
		}
		if !strings.EqualFold(confirmation, "yes") {
			return errors.New("existing rustrush.json was not changed")
		}
	}
	if _, err := fmt.Fprintln(output, "RustRush compares programs you provide; it does not translate code or run it during setup."); err != nil {
		return fmt.Errorf("write setup introduction: %w", err)
	}
	if _, err := fmt.Fprintln(output, "A single-file project copies only that file; choose a directory if it needs sibling files."); err != nil {
		return fmt.Errorf("write setup guidance: %w", err)
	}
	if len(detection.BaselineLanguages) > 1 {
		if _, err := fmt.Fprintf(output, "Multiple baseline languages detected: %s. Choose one explicitly.\n", strings.Join(detection.BaselineLanguages, ", ")); err != nil {
			return fmt.Errorf("write project detection: %w", err)
		}
	}
	defaultLanguage := ""
	if len(detection.BaselineLanguages) == 1 {
		defaultLanguage = detection.BaselineLanguages[0]
	}
	language, err := ask("Baseline language (go, python, nodejs)", "baseline-language", options.language, defaultLanguage, true)
	if err != nil {
		if len(detection.BaselineLanguages) > 1 {
			return fmt.Errorf("multiple baseline languages detected (%s): %w", strings.Join(detection.BaselineLanguages, ", "), err)
		}
		return fmt.Errorf("no unambiguous supported baseline detected: %w", err)
	}
	language = strings.ToLower(strings.TrimSpace(language))
	if language != "go" && language != "python" && language != "nodejs" {
		return errors.New("unsupported baseline language; choose go, python, or nodejs")
	}
	var baselineDefault string
	switch language {
	case "go":
		if len(detection.GoEntrypoints) == 1 && detection.GoEntrypoints[0] == "." {
			baselineDefault = "."
		}
	case "python":
		if len(detection.PythonEntrypoints) == 1 {
			baselineDefault = detection.PythonEntrypoints[0]
		}
	case "nodejs":
		if len(detection.NodeEntrypoints) == 1 {
			baselineDefault = detection.NodeEntrypoints[0]
		}
	}
	baseline, err := ask("Baseline project directory or file", "baseline", options.baseline, baselineDefault, true)
	if err != nil {
		return err
	}
	candidateDefault := ""
	if len(detection.RustCandidates) == 1 {
		candidateDefault = detection.RustCandidates[0]
	}
	if candidateDefault == "" && !options.provided["candidate"] {
		message := "Provide an equivalent Rust implementation; RustRush does not generate or translate one."
		if len(detection.RustCandidates) > 1 {
			message = "Multiple Rust candidates detected: " + strings.Join(detection.RustCandidates, ", ") + ". Choose one explicitly."
		}
		if _, err := fmt.Fprintln(output, message); err != nil {
			return fmt.Errorf("write candidate guidance: %w", err)
		}
	}
	candidate, err := ask("Equivalent Rust project directory or file", "candidate", options.candidate, candidateDefault, true)
	if err != nil {
		return err
	}
	inputPath, err := ask("Representative input file", "input", options.input, "", true)
	if err != nil {
		return err
	}
	inputMode, err := ask("Input mode (stdin or file)", "input-mode", options.inputMode, "stdin", true)
	if err != nil {
		return err
	}
	comparison := options.comparison
	if options.provided["comparison"] && strings.TrimSpace(comparison) == "" {
		return errors.New("--comparison must not be empty; choose exact or json")
	}
	if comparison == "" {
		comparison = "exact"
	}

	baseBuildDefault, baseRunDefault := "", ""
	switch {
	case language == "go" && baseline == "." && baselineDefault == ".":
		baseBuildDefault = `["go","build","-o","/rr/out/baseline","."]`
		baseRunDefault = `["/rr/out/baseline"]`
	case language == "python" && strings.EqualFold(filepath.Ext(baseline), ".py"):
		data, _ := json.Marshal([]string{"python3", filepath.Base(baseline)})
		baseRunDefault = string(data)
	case language == "nodejs" && (strings.EqualFold(filepath.Ext(baseline), ".js") || strings.EqualFold(filepath.Ext(baseline), ".cjs") || strings.EqualFold(filepath.Ext(baseline), ".mjs")):
		data, _ := json.Marshal([]string{"node", filepath.Base(baseline)})
		baseRunDefault = string(data)
	}
	candidateBuildDefault, candidateRunDefault := "", ""
	if strings.EqualFold(filepath.Ext(candidate), ".rs") {
		data, _ := json.Marshal([]string{"rustc", "--edition=2021", "-C", "opt-level=3", filepath.Base(candidate), "-o", "/rr/out/candidate"})
		candidateBuildDefault = string(data)
		candidateRunDefault = `["/rr/out/candidate"]`
	}
	if inputMode == "file" {
		baseRunDefault, candidateRunDefault = "", ""
		if _, err := fmt.Fprintln(output, "File input is available at /rr/input/input.json; include the appropriate arguments in both run commands."); err != nil {
			return fmt.Errorf("write input guidance: %w", err)
		}
	}
	baseBuild, err := ask("Baseline build command as JSON array (blank for none)", "baseline-build", options.baselineBuild, baseBuildDefault, false)
	if err != nil {
		return err
	}
	baseRun, err := ask("Baseline run command as JSON array", "baseline-run", options.baselineRun, baseRunDefault, true)
	if err != nil {
		return err
	}
	candidateBuild, err := ask("Rust build command as JSON array (blank for none)", "candidate-build", options.candidateBuild, candidateBuildDefault, false)
	if err != nil {
		return err
	}
	candidateRun, err := ask("Rust run command as JSON array", "candidate-run", options.candidateRun, candidateRunDefault, true)
	if err != nil {
		return err
	}
	parseCommand := func(label, value string, required bool) ([]string, error) {
		if value == "" && !required {
			return nil, nil
		}
		var command []string
		if err := json.Unmarshal([]byte(value), &command); err != nil || len(command) == 0 {
			return nil, fmt.Errorf("%s must be a nonempty JSON array of strings, for example [\"python3\",\"main.py\"]", label)
		}
		return command, nil
	}
	baseBuildArgs, err := parseCommand("baseline build", baseBuild, false)
	if err != nil {
		return err
	}
	baseRunArgs, err := parseCommand("baseline run", baseRun, true)
	if err != nil {
		return err
	}
	candidateBuildArgs, err := parseCommand("Rust build", candidateBuild, false)
	if err != nil {
		return err
	}
	candidateRunArgs, err := parseCommand("Rust run", candidateRun, true)
	if err != nil {
		return err
	}
	type side struct {
		Path  string   `json:"path"`
		Build []string `json:"build,omitempty"`
		Run   []string `json:"run"`
	}
	profile := struct {
		Version          int    `json:"version"`
		BaselineLanguage string `json:"baseline_language"`
		Baseline         side   `json:"baseline"`
		Candidate        side   `json:"candidate"`
		Input            string `json:"input"`
		InputMode        string `json:"input_mode"`
		Comparison       string `json:"comparison"`
	}{1, language, side{baseline, baseBuildArgs, baseRunArgs}, side{candidate, candidateBuildArgs, candidateRunArgs}, inputPath, inputMode, comparison}
	data, err := json.MarshalIndent(profile, "", "  ")
	if err != nil {
		return fmt.Errorf("encode configuration: %w", err)
	}
	data = append(data, '\n')
	temp, err := os.CreateTemp(root, ".rustrush-init-*.json")
	if err != nil {
		return fmt.Errorf("create temporary configuration: %w", err)
	}
	tempPath := temp.Name()
	defer func() {
		if removeErr := os.Remove(tempPath); removeErr != nil && !os.IsNotExist(removeErr) {
			err = errors.Join(err, fmt.Errorf("remove temporary configuration: %w", removeErr))
		}
	}()
	_, writeErr := temp.Write(data)
	closeErr := temp.Close()
	if writeErr != nil || closeErr != nil {
		return fmt.Errorf("write temporary configuration: %w", errors.Join(writeErr, closeErr))
	}
	if _, err := rustrush.ValidateWorkloadProfileForSetup(tempPath); err != nil {
		return fmt.Errorf("invalid configuration: %w; check your paths and commands and run `rustrush init` again", err)
	}
	if existing == nil {
		file, err := os.OpenFile(configPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return fmt.Errorf("create rustrush.json without overwriting: %w", err)
		}
		_, writeErr := file.Write(data)
		closeErr := file.Close()
		if writeErr != nil || closeErr != nil {
			removeErr := os.Remove(configPath)
			return fmt.Errorf("write rustrush.json: %w", errors.Join(writeErr, closeErr, removeErr))
		}
	} else {
		current, err := os.Lstat(configPath)
		if err != nil || !os.SameFile(existing, current) {
			return errors.New("rustrush.json changed during setup; refusing to replace it")
		}
		if err := os.Rename(tempPath, configPath); err != nil {
			return fmt.Errorf("replace rustrush.json: %w", err)
		}
	}
	_, err = fmt.Fprintln(output, "Created rustrush.json. Review the commands and ensure both programs implement the same operation.")
	if err == nil {
		_, err = fmt.Fprintln(output, "Project directories are copied for the comparison; use minimal directories without secrets or unnecessary files.")
	}
	if err == nil {
		_, err = fmt.Fprintln(output, "Next: rustrush compare --allow-execute")
	}
	if err != nil {
		return fmt.Errorf("write setup instructions: %w", err)
	}
	return nil
}
