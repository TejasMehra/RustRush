package rustrush

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type workloadConfigSide struct {
	Path    string   `json:"path"`
	Image   string   `json:"image"`
	Workdir string   `json:"workdir"`
	Build   []string `json:"build"`
	Run     []string `json:"run"`
}

type workloadConfigFile struct {
	Version          int                `json:"version"`
	BaselineLanguage string             `json:"baseline_language"`
	Baseline         workloadConfigSide `json:"baseline"`
	Candidate        workloadConfigSide `json:"candidate"`
	Input            string             `json:"input"`
	InputMode        string             `json:"input_mode"`
	Comparison       string             `json:"comparison"`
	Repetitions      *int               `json:"repetitions"`
	Timeout          string             `json:"timeout"`
	Output           string             `json:"output"`
}

// WorkloadProfile is the validated, resolved configuration for a comparison.
type WorkloadProfile struct {
	Options OwnWorkloadOptions
	Output  string
}

// LoadWorkloadProfile resolves profile paths relative to the file, without
// contacting Docker or granting permission to execute programs.
func LoadWorkloadProfile(filename string) (WorkloadProfile, error) {
	return loadWorkloadProfile(filename, true)
}

// ValidateWorkloadProfileForSetup validates the profile without traversing
// project directories; the full snapshot checks still run before execution.
func ValidateWorkloadProfileForSetup(filename string) (WorkloadProfile, error) {
	return loadWorkloadProfile(filename, false)
}

func loadWorkloadProfile(filename string, validateProjectFiles bool) (WorkloadProfile, error) {
	var result WorkloadProfile
	absolute, err := filepath.Abs(filename)
	if err != nil {
		return result, fmt.Errorf("resolve config: %w", err)
	}
	data, _, err := readWorkloadFile(absolute, "config")
	if err != nil {
		return result, err
	}
	if _, err := workloadOutputKey(data, "json"); err != nil {
		return result, fmt.Errorf("invalid config: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var config workloadConfigFile
	if err := decoder.Decode(&config); err != nil {
		return result, fmt.Errorf("invalid config: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return result, errors.New("config must contain exactly one JSON object")
	}
	// Null is not a meaningful value for any profile field.
	var values any
	if err := json.Unmarshal(data, &values); err != nil {
		return result, fmt.Errorf("invalid config: %w", err)
	}
	if containsConfigNull(values) {
		return result, errors.New("config must not contain null values")
	}
	object, ok := values.(map[string]any)
	if !ok {
		return result, errors.New("config must be a JSON object")
	}
	if err := validateProfileKeys(object, "config", []string{"version", "baseline_language", "baseline", "candidate", "input", "input_mode", "comparison", "repetitions", "timeout", "output"}); err != nil {
		return result, err
	}
	for _, field := range []string{"baseline", "candidate"} {
		if side, ok := object[field].(map[string]any); ok {
			if err := validateProfileKeys(side, field, []string{"path", "image", "workdir", "build", "run"}); err != nil {
				return result, err
			}
		}
	}
	for _, field := range []string{"timeout", "input_mode", "comparison", "output"} {
		if value, present := object[field]; present && value == "" {
			return result, fmt.Errorf("%s must not be empty", field)
		}
	}
	if config.Version != 1 {
		return result, fmt.Errorf("unsupported config version %d; expected 1", config.Version)
	}
	language := normalizeBaselineLanguage(config.BaselineLanguage)
	if language != "go" && language != "python" && language != "nodejs" {
		return result, errors.New("baseline_language must be go, python, or nodejs")
	}
	baseDir := filepath.Dir(absolute)
	resolve := func(value, label string) (string, error) {
		if value == "" || strings.ContainsRune(value, 0) {
			return "", fmt.Errorf("%s path is required", label)
		}
		if !filepath.IsAbs(value) {
			value = filepath.Join(baseDir, value)
		}
		return filepath.Abs(value)
	}
	baseline, err := resolve(config.Baseline.Path, "baseline")
	if err != nil {
		return result, err
	}
	candidate, err := resolve(config.Candidate.Path, "candidate")
	if err != nil {
		return result, err
	}
	input, err := resolve(config.Input, "input")
	if err != nil {
		return result, err
	}
	if _, _, err := workloadProject(baseline, "baseline"); err != nil {
		return result, err
	}
	if _, _, err := workloadProject(candidate, "candidate"); err != nil {
		return result, err
	}
	for _, project := range []string{baseline, candidate} {
		info, err := os.Lstat(project)
		if err != nil {
			return result, err
		}
		if !info.IsDir() {
			if _, _, err := readWorkloadFile(project, "project file"); err != nil {
				return result, err
			}
			continue
		}
		if !validateProjectFiles {
			continue
		}
		files, bytes := 0, int64(0)
		err = filepath.WalkDir(project, func(name string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				return nil
			}
			if !entry.Type().IsRegular() {
				return fmt.Errorf("project contains an unsupported non-regular file or symlink: %s", name)
			}
			files++
			if files > maxCopyFiles {
				return fmt.Errorf("project exceeds the %d-file snapshot limit", maxCopyFiles)
			}
			data, _, err := readWorkloadFileLimit(name, "project file", maxCopyBytes-bytes)
			if err != nil {
				return err
			}
			bytes += int64(len(data))
			if files > maxCopyFiles || bytes > maxCopyBytes {
				return fmt.Errorf("project exceeds the %d-file or %d-byte snapshot limit", maxCopyFiles, maxCopyBytes)
			}
			return nil
		})
		if err != nil {
			return result, fmt.Errorf("validate project: %w", err)
		}
	}
	if _, _, err := readWorkloadFile(input, "input"); err != nil {
		return result, err
	}
	workdir := func(project, value, label string) (string, error) {
		info, err := os.Stat(project)
		if err != nil {
			return "", err
		}
		root := project
		if !info.IsDir() {
			root = filepath.Dir(project)
		}
		if value == "" {
			return ".", nil
		}
		directory, err := resolve(value, label+" workdir")
		if err != nil {
			return "", err
		}
		relative, err := filepath.Rel(root, directory)
		if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("%s workdir must be inside its project", label)
		}
		if !info.IsDir() && relative != "." {
			return "", fmt.Errorf("%s single-file project workdir must be its parent directory", label)
		}
		// Reject symlinks in the path, as project snapshots reject them too.
		current := root
		if relative != "." {
			for _, component := range strings.Split(relative, string(filepath.Separator)) {
				current = filepath.Join(current, component)
				part, statErr := os.Lstat(current)
				if statErr != nil || !part.IsDir() {
					return "", fmt.Errorf("%s workdir must be an existing directory without symlinks", label)
				}
			}
		}
		return filepath.ToSlash(relative), nil
	}
	baseWorkdir, err := workdir(baseline, config.Baseline.Workdir, "baseline")
	if err != nil {
		return result, err
	}
	candidateWorkdir, err := workdir(candidate, config.Candidate.Workdir, "candidate")
	if err != nil {
		return result, err
	}
	for _, command := range []struct {
		name     string
		args     []string
		required bool
	}{
		{"baseline build", config.Baseline.Build, false}, {"candidate build", config.Candidate.Build, false},
		{"baseline run", config.Baseline.Run, true}, {"candidate run", config.Candidate.Run, true},
	} {
		if command.args != nil && len(command.args) == 0 {
			return result, fmt.Errorf("%s must not be an empty array; omit an optional build command", command.name)
		}
		if err := validateWorkloadCommand(command.args, command.name, command.required); err != nil {
			return result, err
		}
	}
	for label, image := range map[string]string{"baseline": config.Baseline.Image, "candidate": config.Candidate.Image} {
		if image != "" && !imagePattern.MatchString(image) {
			return result, fmt.Errorf("invalid %s image %q", label, image)
		}
	}
	if config.InputMode == "" {
		config.InputMode = "stdin"
	}
	if config.InputMode != "stdin" && config.InputMode != "file" {
		return result, errors.New("input_mode must be stdin or file")
	}
	if config.Comparison == "" {
		config.Comparison = "exact"
	}
	if config.Comparison != "exact" && config.Comparison != "json" {
		return result, errors.New("comparison must be exact or json")
	}
	repetitions := DefaultRepetitions
	if config.Repetitions != nil {
		repetitions = *config.Repetitions
	}
	if repetitions < 3 || repetitions > 100 {
		return result, errors.New("repetitions must be 3 to 100")
	}
	timeout := 30 * time.Second
	if config.Timeout != "" {
		timeout, err = time.ParseDuration(config.Timeout)
		if err != nil || timeout <= 0 {
			return result, errors.New("timeout must be a positive duration such as 30s")
		}
	}
	if config.Output == "" {
		config.Output = "results"
	}
	output, err := resolve(config.Output, "output")
	if err != nil {
		return result, err
	}
	if _, err := ValidateProfileOutput(output); err != nil {
		return result, err
	}
	result.Options = OwnWorkloadOptions{
		BaselineLanguage: language, Baseline: baseline, Candidate: candidate, Input: input,
		BaselineImage: config.Baseline.Image, CandidateImage: config.Candidate.Image,
		BaselineBuild: config.Baseline.Build, CandidateBuild: config.Candidate.Build,
		BaselineRun: config.Baseline.Run, CandidateRun: config.Candidate.Run,
		BaselineWorkdir: baseWorkdir, CandidateWorkdir: candidateWorkdir,
		InputMode: config.InputMode, Comparison: config.Comparison, Repetitions: repetitions, Timeout: timeout,
	}
	result.Output = output
	return result, nil
}

func validateProfileKeys(object map[string]any, label string, allowed []string) error {
	for key := range object {
		found := false
		for _, name := range allowed {
			if key == name {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("unknown %s field %q", label, key)
		}
	}
	return nil
}

// ValidateProfileOutput resolves the report destination before running Docker.
func ValidateProfileOutput(output string) (string, error) {
	if output == "" || strings.ContainsRune(output, 0) {
		return "", errors.New("output path is required")
	}
	absolute, err := filepath.Abs(output)
	if err != nil {
		return "", fmt.Errorf("resolve output: %w", err)
	}
	for current := absolute; ; current = filepath.Dir(current) {
		info, statErr := os.Stat(current)
		if statErr == nil {
			if !info.IsDir() {
				return "", errors.New("output path or an existing parent must be a directory")
			}
			break
		}
		if !os.IsNotExist(statErr) {
			return "", fmt.Errorf("inspect output: %w", statErr)
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", fmt.Errorf("output has no existing parent directory")
		}
	}
	return absolute, nil
}

func containsConfigNull(value any) bool {
	if value == nil {
		return true
	}
	switch value := value.(type) {
	case map[string]any:
		for _, child := range value {
			if containsConfigNull(child) {
				return true
			}
		}
	case []any:
		for _, child := range value {
			if containsConfigNull(child) {
				return true
			}
		}
	}
	return false
}
