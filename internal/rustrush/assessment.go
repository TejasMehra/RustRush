package rustrush

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type AssessmentOptions struct {
	Project, Workload, Input, Target, Output string
	Generator                                string
	AI                                       AssessmentAIConfig
	AuthorizeSourceTransmission              func(AssessmentAIDisclosure) error
	Timeout                                  time.Duration
	Repetitions                              int
	AllowExecute                             bool
	IncludeGoVendor                          bool
}

type AssessmentFunction struct {
	Path              string  `json:"path"`
	Line              int     `json:"line"`
	Function          string  `json:"function"`
	Calls             int     `json:"calls"`
	ExclusiveSeconds  float64 `json:"exclusive_seconds"`
	CumulativeSeconds float64 `json:"cumulative_seconds"`
}

type AssessmentProfile struct {
	DurationSeconds float64              `json:"duration_seconds"`
	Functions       []AssessmentFunction `json:"functions"`
	Method          string               `json:"method,omitempty"`
}

type AssessmentReport struct {
	SchemaVersion       string              `json:"schema_version"`
	Language            string              `json:"language"`
	Workload            string              `json:"workload"`
	Input               string              `json:"input_fixture"`
	Profile             AssessmentProfile   `json:"profile"`
	Target              *AssessmentFunction `json:"target,omitempty"`
	HotspotShare        *float64            `json:"observed_hotspot_fraction,omitempty"`
	UpperBound          *float64            `json:"theoretical_workload_upper_bound,omitempty"`
	Skipped             []string            `json:"skipped"`
	Correctness         string              `json:"correctness"`
	Cases               int                 `json:"correctness_cases"`
	RepresentativeCases int                 `json:"representative_cases,omitempty"`
	GeneratedCases      int                 `json:"generated_cases,omitempty"`
	Measurements        []Measurement       `json:"measurements,omitempty"`
	Verdict             Verdict             `json:"verdict"`
	Recommendation      string              `json:"recommendation"`
	Reason              string              `json:"reason"`
	Limitations         []string            `json:"limitations"`
	PreExtractedFields  bool                `json:"-"`
	GeneratedRust       string              `json:"-"`
	GenerationMethod    string              `json:"generation_method,omitempty"`
	GoVendor            bool                `json:"go_vendor,omitempty"`
}

type assessmentAdapter interface {
	language() string
	image() string
	includesSource(string) bool
	limitations() []string
	setup(string) error
	profile(context.Context, *assessmentRuntime, string, string) (AssessmentProfile, error)
	translate(context.Context, *assessmentRuntime, AssessmentFunction) (string, string, error)
	prepare(AssessmentFunction, string, string) (assessmentExperiment, error)
}

type assessmentExperiment struct {
	baseline, candidate, input []byte
	baselineName               string
	baselineCommand            []string
	cases                      int
	batch                      int
	ready                      bool
	representatives            int
	varied                     bool
	text                       bool
	incomparableReason         string
	limitations                []string
}

func assessmentAdapterFor(workload, target string) (assessmentAdapter, error) {
	switch strings.ToLower(filepath.Ext(workload)) {
	case ".py":
		return &pythonAssessmentAdapter{}, nil
	case ".go":
		return &goAssessmentAdapter{selection: target}, nil
	case ".js", ".cjs":
		return &javascriptAssessmentAdapter{selection: target}, nil
	case ".ts", ".cts":
		return &javascriptAssessmentAdapter{selection: target, typescript: true}, nil
	case ".mjs", ".mts":
		return nil, errors.New("automatic assessment of ES modules is not implemented; select a compatible CommonJS module with --workload")
	default:
		return nil, errors.New("select a supported Python, Go, CommonJS JavaScript or TypeScript source file with --workload")
	}
}

func assessmentRelativePath(value, label string) (string, error) {
	if value == "" || strings.HasPrefix(value, "/") || filepath.IsAbs(value) || strings.ContainsAny(value, "\\\x00\r\n") {
		return "", fmt.Errorf("%s must be a relative path inside the project", label)
	}
	for _, character := range value {
		if !(character >= 'a' && character <= 'z' || character >= 'A' && character <= 'Z' ||
			character >= '0' && character <= '9' || strings.ContainsRune("/._-", character)) {
			return "", fmt.Errorf("%s must use ASCII letters, digits, slash, dot, underscore or hyphen", label)
		}
	}
	clean := filepath.Clean(value)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%s must be a relative path inside the project", label)
	}
	for _, part := range strings.Split(clean, string(filepath.Separator)) {
		if sensitiveFilename(part) || skippedDirectory(part) {
			return "", fmt.Errorf("%s is in an excluded path", label)
		}
	}
	return clean, nil
}

// RunAssessment profiles only the selected workload and never falls back to
// host execution. All input paths are relative to the selected project.
func RunAssessment(ctx context.Context, options AssessmentOptions) (report AssessmentReport, err error) {
	if !options.AllowExecute {
		return report, errors.New("assessment executes the selected project workload in Docker; review it and add --allow-execute")
	}
	if options.Timeout <= 0 || options.Repetitions < 3 || options.Repetitions > 100 {
		return report, errors.New("timeout must be positive and repetitions must be between 3 and 100")
	}
	workload, err := assessmentRelativePath(options.Workload, "workload")
	if err != nil {
		return report, err
	}
	fixture, err := assessmentRelativePath(options.Input, "input fixture")
	if err != nil {
		return report, err
	}
	adapter, err := assessmentAdapterFor(workload, options.Target)
	if err != nil {
		return report, err
	}
	if options.IncludeGoVendor && adapter.language() != "go" {
		return report, errors.New("--include-go-vendor is only supported for Go assessment")
	}
	if goAdapter, ok := adapter.(*goAssessmentAdapter); ok {
		goAdapter.vendor = options.IncludeGoVendor
	}
	mode := options.Generator
	if mode == "" {
		mode = "deterministic"
	}
	if mode != "deterministic" && mode != "ai" && mode != "auto" {
		return report, errors.New("generator must be deterministic, ai, or auto")
	}
	var provider assessmentAIProvider
	if mode != "deterministic" {
		if options.Target == "" {
			return report, errors.New("AI generation requires an explicit --function selection")
		}
		if options.AI.BaseURL != "" || mode == "ai" {
			if options.AI.Provider != "openai-compatible" {
				return report, errors.New("AI provider must be explicitly configured as openai-compatible")
			}
			if options.AI.MaxAttempts < 1 || options.AI.MaxAttempts > 3 {
				return report, errors.New("AI maximum generation attempts must be between 1 and 3")
			}
			provider, err = newOpenAICompatibleAssessmentProvider(assessmentAIProviderConfig{
				BaseURL: options.AI.BaseURL, Model: options.AI.Model, APIKeyEnv: options.AI.APIKeyEnv,
				Timeout: options.AI.Timeout, MaxResponseBytes: options.AI.MaxResponseBytes,
			})
			if err != nil {
				return report, err
			}
		}
	}
	root, err := filepath.Abs(options.Project)
	if err != nil {
		return report, fmt.Errorf("resolve project: %w", err)
	}
	temporary, err := os.MkdirTemp("", "rustrush-assessment-*")
	if err != nil {
		return report, fmt.Errorf("create assessment workspace: %w", err)
	}
	defer func() {
		if cleanupErr := os.RemoveAll(temporary); cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("remove assessment workspace: %w", cleanupErr))
		}
	}()
	snapshot := filepath.Join(temporary, "project")
	if err := os.Mkdir(snapshot, 0o700); err != nil {
		return report, err
	}
	if err := snapshotAssessmentProject(root, snapshot, fixture, adapter.includesSource, options.IncludeGoVendor); err != nil {
		return report, err
	}
	if options.IncludeGoVendor {
		if info, statErr := os.Lstat(filepath.Join(snapshot, "vendor", "modules.txt")); statErr != nil || !info.Mode().IsRegular() {
			return report, errors.New("--include-go-vendor requires a reviewed vendor/modules.txt in the project root; prepare vendored dependencies separately")
		}
	}
	for _, item := range []struct{ path, label string }{{workload, "workload"}, {fixture, "input fixture"}} {
		info, statErr := os.Lstat(filepath.Join(snapshot, item.path))
		if statErr != nil || !info.Mode().IsRegular() {
			return report, fmt.Errorf("%s was not found as a regular included file in the project snapshot", item.label)
		}
	}
	runtime, err := newAssessmentRuntime(ctx, temporary, snapshot, adapter.image(), options.Timeout)
	if err != nil {
		return report, err
	}
	if err := adapter.setup(runtime.tools); err != nil {
		return report, err
	}
	profile, err := adapter.profile(ctx, runtime, workload, filepath.Join(snapshot, fixture))
	if err != nil {
		return report, err
	}
	filtered := make([]AssessmentFunction, 0, len(profile.Functions))
	discarded := 0
	for _, function := range profile.Functions {
		path, pathErr := assessmentRelativePath(function.Path, "profiled source")
		if pathErr != nil || len(function.Function) > 256 || strings.ContainsAny(function.Function, "\x00\r\n") {
			discarded++
			continue
		}
		info, statErr := os.Lstat(filepath.Join(snapshot, path))
		if statErr != nil || !info.Mode().IsRegular() {
			discarded++
			continue
		}
		function.Path = filepath.ToSlash(path)
		filtered = append(filtered, function)
	}
	profile.Functions = filtered
	report = AssessmentReport{
		SchemaVersion: "assessment-1.0", Language: adapter.language(), Workload: filepath.ToSlash(workload), Input: filepath.ToSlash(fixture),
		GoVendor: options.IncludeGoVendor,
		Profile:  profile, Skipped: []string{}, Correctness: "NOT_RUN", Verdict: VerdictInconclusive,
		Reason: "No supported profiled function was selected.", Recommendation: "Inconclusive",
		Limitations: []string{
			"An isolated comparison is not an integrated or production performance measurement.",
			"Matching test cases do not prove equivalence for all inputs.",
			"Application-level impact is not estimated because integration overhead and timing comparability are unknown.",
			"Benchmark samples include output handling and repeated calls, not only individual function execution.",
			"Any sample shorter than 10 ms makes the performance verdict inconclusive.",
			"Containers share the host kernel and are not a complete security boundary.",
		},
	}
	if options.IncludeGoVendor {
		report.Limitations = append(report.Limitations, "Reviewed Go vendor source and modules.txt were included; other vendor files and network access are unavailable.")
	} else {
		report.Limitations = append(report.Limitations, "Only adapter-selected source files and the explicitly selected fixture are snapshotted; other dependencies and data are unavailable.")
	}
	report.Limitations = append(report.Limitations, adapter.limitations()...)
	if discarded > 0 {
		report.Limitations = append(report.Limitations, fmt.Sprintf("%d profiler locations were excluded because they were not valid snapshot files.", discarded))
	}
	for _, target := range profile.Functions {
		if options.Target != "" && filepath.ToSlash(target.Path)+":"+target.Function != options.Target {
			continue
		}
		if _, pathErr := assessmentRelativePath(target.Path, "profiled source"); pathErr != nil {
			report.Skipped = append(report.Skipped, "A profiled source path was outside the supported project snapshot.")
			continue
		}
		var code, reason string
		var aiCandidate *assessmentAIIntermediate
		if mode != "ai" {
			var translateErr error
			code, reason, translateErr = adapter.translate(ctx, runtime, target)
			if translateErr != nil {
				return report, translateErr
			}
		}
		method := "deterministic"
		if mode == "ai" || mode == "auto" && reason != "" {
			if provider == nil {
				reason += "; AI fallback is not configured"
			} else {
				validate := func(source string, builtins []string) (string, error) {
					if pythonAdapter, ok := adapter.(*pythonAssessmentAdapter); ok {
						pythonAdapter.originalBuiltins = builtins
					}
					experiment, err := adapter.prepare(target, source, filepath.Join(snapshot, fixture))
					if err != nil {
						return "", err
					}
					return runtime.validateAIDevelopment(ctx, experiment)
				}
				code, reason, aiCandidate, err = assessmentAIGenerateForLanguage(ctx, runtime, adapter, target, options.AI, provider, options.AuthorizeSourceTransmission, validate)
				if err != nil {
					return report, err
				}
				method = "ai-assisted"
			}
		}
		if reason != "" {
			report.Skipped = append(report.Skipped, fmt.Sprintf("%s:%d %s: %s", target.Path, target.Line, target.Function, reason))
			continue
		}
		report.Target = &target
		report.GenerationMethod = method
		if method == "ai-assisted" {
			report.Limitations = append(report.Limitations, "AI proposed a restricted intermediate; RustRush generated and validated the Rust candidate. Model output is not evidence of correctness.")
			report.Limitations = append(report.Limitations, "Two synthetic development cases are distinct from final validation cases; only generic development failures can be sent for bounded repair.")
			for _, assumption := range aiCandidate.Assumptions {
				report.Limitations = append(report.Limitations, "AI assumption: "+assumption)
			}
			for _, unsupported := range aiCandidate.UnsupportedBehavior {
				report.Limitations = append(report.Limitations, "AI unsupported behavior: "+unsupported)
			}
		}
		if profile.Method == "instrumented_wall" {
			report.HotspotShare, report.UpperBound = assessmentProfileImpact(target.ExclusiveSeconds, profile.DurationSeconds)
		}
		experiment, err := adapter.prepare(target, code, filepath.Join(snapshot, fixture))
		if err != nil {
			return report, err
		}
		report.GeneratedRust = string(experiment.candidate)
		report, err = runtime.compare(ctx, report, experiment, options)
		if err == nil && report.Correctness == "PASSED" && aiCandidate != nil && (len(aiCandidate.Assumptions) > 0 || len(aiCandidate.UnsupportedBehavior) > 0) {
			report.Verdict = VerdictInconclusive
			report.Recommendation = "Inconclusive"
			report.Reason = "The AI candidate declares assumptions or unsupported behavior; validate them before drawing a performance conclusion."
		}
		return report, err
	}
	if options.Target != "" && report.Target == nil {
		report.Reason = "The requested function was not profiled or is unsupported."
		if profile.Method == "sampled_cpu" {
			report.Reason = "The selected function had insufficient CPU samples; the profile may be too short or the function may have been inlined."
		}
	}
	return report, nil
}

func assessmentProfileImpact(exclusive, duration float64) (*float64, *float64) {
	if duration <= 0 || exclusive < 0 || exclusive > duration {
		return nil, nil
	}
	share := exclusive / duration
	if share == 1 {
		return &share, nil
	}
	bound := 1 / (1 - share)
	return &share, &bound
}
