package rustrush

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type AssessmentAIConfig struct {
	Provider         string
	Model            string
	BaseURL          string
	APIKeyEnv        string
	Timeout          time.Duration
	MaxResponseBytes int64
	MaxAttempts      int
}

type AssessmentAIDisclosure struct {
	Provider string
	Endpoint string
	Function string
	File     string
	Bytes    int
}

type assessmentAIIntermediate struct {
	Function            string   `json:"function"`
	InputType           string   `json:"input_type"`
	OutputType          string   `json:"output_type"`
	Helpers             []string `json:"helpers"`
	Assumptions         []string `json:"assumptions"`
	UnsupportedBehavior []string `json:"unsupported_behavior"`
	Builtins            []string `json:"-"`
}

func parseAssessmentAIIntermediate(content string) (assessmentAIIntermediate, error) {
	return parseAssessmentAIIntermediateContract(content, "list[int]", "int")
}

func parseAssessmentAIIntermediateContract(content, inputType, outputType string) (assessmentAIIntermediate, error) {
	var candidate assessmentAIIntermediate
	decoder := json.NewDecoder(bytes.NewBufferString(content))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&candidate); err != nil {
		return candidate, errors.New("AI returned an invalid structured candidate")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return candidate, errors.New("AI returned trailing candidate data")
	}
	if candidate.InputType != inputType || candidate.OutputType != outputType ||
		candidate.Helpers == nil || len(candidate.Helpers) != 0 ||
		candidate.Assumptions == nil || candidate.UnsupportedBehavior == nil ||
		len(candidate.Assumptions) > 16 || len(candidate.UnsupportedBehavior) > 16 ||
		len(candidate.Function) > assessmentAIMaxSourceBytes {
		return candidate, errors.New("AI returned an unsupported candidate contract")
	}
	for _, description := range append(candidate.Assumptions, candidate.UnsupportedBehavior...) {
		if len(description) == 0 || len(description) > 512 || strings.IndexFunc(description, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' ||
				r >= '0' && r <= '9' || strings.ContainsRune(" .,;:()_-+=", r))
		}) >= 0 {
			return candidate, errors.New("AI returned an invalid candidate description")
		}
	}
	return candidate, nil
}

func assessmentAIGeneratePython(ctx context.Context, runtime *assessmentRuntime, adapter *pythonAssessmentAdapter, target AssessmentFunction,
	config AssessmentAIConfig, provider assessmentAIProvider, disclose func(AssessmentAIDisclosure) error,
	validate func(string, []string) (string, error)) (string, string, *assessmentAIIntermediate, error) {
	result, err := runtime.run(ctx, "python:3", []string{
		"python3", "-I", "-B", "/rr/tools/helper.py", "ai-source",
		"/rr/src/" + filepath.ToSlash(target.Path), target.Function, strconv.Itoa(target.Line),
	}, nil, false, 128<<10)
	if err != nil {
		return "", "", nil, fmt.Errorf("extract selected Python function for AI generation: %w", err)
	}
	var extracted struct {
		Source      string   `json:"source"`
		Unsupported string   `json:"unsupported"`
		Builtins    []string `json:"builtins"`
		InputType   string   `json:"input_type"`
	}
	if err := json.Unmarshal(result.Stdout, &extracted); err != nil {
		return "", "", nil, errors.New("AI source extractor returned malformed output")
	}
	if extracted.Unsupported != "" {
		return "", extracted.Unsupported, nil, nil
	}
	if extracted.Source == "" || len(extracted.Source) > assessmentAIMaxSourceBytes {
		return "", "", nil, errors.New("AI source extractor returned invalid source")
	}
	outputType, translator := "int", "ai-translate"
	if extracted.InputType == "str" {
		outputType, translator = "str", "ai-translate-text"
		adapter.textMode, adapter.textChars = true, nil
	} else if extracted.InputType != "list[int]" {
		return "", "", nil, errors.New("AI source extractor returned an invalid input type")
	}
	allowedBuiltins := map[string]bool{"sum": true, "min": true, "max": true, "abs": true, "range": true, "len": true, "enumerate": true}
	for _, name := range extracted.Builtins {
		if !allowedBuiltins[name] {
			return "", "", nil, errors.New("AI source extractor returned an invalid built-in")
		}
	}
	if disclose == nil {
		return "", "", nil, errors.New("AI source transmission requires an explicit disclosure and consent callback")
	}
	if err := disclose(AssessmentAIDisclosure{
		Provider: config.Provider, Endpoint: config.BaseURL, Function: target.Function,
		File: target.Path, Bytes: len(extracted.Source),
	}); err != nil {
		return "", "", nil, err
	}
	request := assessmentAIGenerationRequest{Language: "python", Function: target.Function, Source: extracted.Source, InputType: extracted.InputType}
	for attempt := 0; attempt < config.MaxAttempts; attempt++ {
		content, err := provider.generate(ctx, request, true)
		if err != nil {
			return "", "", nil, err
		}
		candidate, err := parseAssessmentAIIntermediateContract(content, extracted.InputType, outputType)
		if err != nil {
			request.Feedback = "The previous response did not match the requested structured contract."
			continue
		}
		if candidate.Function == "" {
			reason := "AI could not represent the selected function using the supported intermediate"
			if len(candidate.UnsupportedBehavior) > 0 {
				reason += ": " + strings.Join(candidate.UnsupportedBehavior, "; ")
			}
			return "", reason, nil, nil
		}
		translated, err := runtime.run(ctx, "python:3", []string{
			"python3", "-I", "-B", "/rr/tools/helper.py", translator,
		}, []byte(candidate.Function), false, 128<<10)
		if err != nil {
			detail := strings.TrimSpace(string(translated.Stderr))
			if detail != "" {
				return "", "", nil, fmt.Errorf("validate AI intermediate in isolated container: %s: %w", firstLine(detail, nil), err)
			}
			return "", "", nil, fmt.Errorf("validate AI intermediate in isolated container: %w", err)
		}
		var output struct {
			Source      string `json:"source"`
			Unsupported string `json:"unsupported"`
		}
		if err := json.Unmarshal(translated.Stdout, &output); err != nil {
			return "", "", nil, errors.New("AI intermediate validator returned malformed output")
		}
		if output.Unsupported != "" || output.Source == "" {
			request.Feedback = "The previous function was not accepted by the restricted intermediate validator."
			request.PreviousCandidate = candidate.Function
			continue
		}
		candidate.Builtins = extracted.Builtins
		feedback, err := validate(output.Source, candidate.Builtins)
		if err != nil {
			return "", "", nil, err
		}
		if feedback != "" {
			request.Feedback = feedback
			request.PreviousCandidate = candidate.Function
			continue
		}
		return output.Source, "", &candidate, nil
	}
	return "", "AI did not produce a candidate that passed development validation within the configured attempt limit", nil, nil
}

func assessmentAIGenerateForLanguage(ctx context.Context, runtime *assessmentRuntime, adapter assessmentAdapter,
	target AssessmentFunction, config AssessmentAIConfig, provider assessmentAIProvider,
	disclose func(AssessmentAIDisclosure) error, validate func(string, []string) (string, error)) (string, string, *assessmentAIIntermediate, error) {
	if javascriptAdapter, ok := adapter.(*javascriptAssessmentAdapter); ok && javascriptAdapter.record != nil {
		return "", "", nil, errors.New("AI generation does not support JavaScript or TypeScript record filters")
	}
	if pythonAdapter, ok := adapter.(*pythonAssessmentAdapter); ok {
		return assessmentAIGeneratePython(ctx, runtime, pythonAdapter, target, config, provider, disclose, validate)
	}
	if err := os.WriteFile(filepath.Join(runtime.tools, "helper.py"), assessmentPythonHelper, 0o600); err != nil {
		return "", "", nil, fmt.Errorf("prepare cross-language AI intermediate validator: %w", err)
	}
	source, err := assessmentAIOriginalSource(runtime.project, adapter, target)
	if err != nil {
		return "", "", nil, err
	}
	if disclose == nil {
		return "", "", nil, errors.New("AI source transmission requires an explicit disclosure and consent callback")
	}
	if err := disclose(AssessmentAIDisclosure{
		Provider: config.Provider, Endpoint: config.BaseURL, Function: target.Function,
		File: target.Path, Bytes: len(source),
	}); err != nil {
		return "", "", nil, err
	}
	request := assessmentAIGenerationRequest{Language: adapter.language(), Function: target.Function, Source: source}
	for attempt := 0; attempt < config.MaxAttempts; attempt++ {
		content, err := provider.generate(ctx, request, true)
		if err != nil {
			return "", "", nil, err
		}
		candidate, err := parseAssessmentAIIntermediate(content)
		if err != nil {
			request.Feedback = "The previous response did not match the requested structured contract."
			continue
		}
		if candidate.Function == "" {
			reason := "AI could not represent the selected function using the supported intermediate"
			if len(candidate.UnsupportedBehavior) > 0 {
				reason += ": " + strings.Join(candidate.UnsupportedBehavior, "; ")
			}
			return "", reason, nil, nil
		}
		translated, err := runtime.run(ctx, "python:3", []string{
			"python3", "-I", "-B", "/rr/tools/helper.py", "ai-translate",
		}, []byte(candidate.Function), false, 128<<10)
		if err != nil {
			return "", "", nil, fmt.Errorf("validate AI intermediate in isolated container: %w", err)
		}
		var output struct {
			Source      string `json:"source"`
			Unsupported string `json:"unsupported"`
		}
		if err := json.Unmarshal(translated.Stdout, &output); err != nil {
			return "", "", nil, errors.New("AI intermediate validator returned malformed output")
		}
		if output.Unsupported != "" || output.Source == "" {
			request.Feedback = "The previous function was not accepted by the restricted intermediate validator."
			request.PreviousCandidate = candidate.Function
			continue
		}
		feedback, err := validate(output.Source, nil)
		if err != nil {
			return "", "", nil, err
		}
		if feedback != "" {
			request.Feedback = feedback
			request.PreviousCandidate = candidate.Function
			continue
		}
		return output.Source, "", &candidate, nil
	}
	return "", "AI did not produce a candidate that passed development validation within the configured attempt limit", nil, nil
}

func assessmentAIOriginalSource(project string, adapter assessmentAdapter, target AssessmentFunction) (string, error) {
	switch typed := adapter.(type) {
	case *javascriptAssessmentAdapter:
		if typed.source == "" || len(typed.source) > assessmentAIMaxSourceBytes {
			return "", errors.New("AI source extractor returned invalid source")
		}
		return typed.source, nil
	case *goAssessmentAdapter:
		data, err := os.ReadFile(filepath.Join(project, filepath.FromSlash(target.Path)))
		if err != nil {
			return "", fmt.Errorf("read selected Go source for AI generation: %w", err)
		}
		fileSet := token.NewFileSet()
		file, err := parser.ParseFile(fileSet, target.Path, data, parser.ParseComments)
		if err != nil {
			return "", fmt.Errorf("parse selected Go source for AI generation: %w", err)
		}
		for _, declaration := range file.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || function.Name.Name != target.Function {
				continue
			}
			start := fileSet.Position(function.Pos()).Offset
			end := fileSet.Position(function.End()).Offset
			if start < 0 || end < start || end > len(data) || end-start > assessmentAIMaxSourceBytes {
				return "", errors.New("AI source extractor returned invalid source")
			}
			return string(data[start:end]), nil
		}
		return "", errors.New("AI source extractor could not find the selected Go function")
	default:
		return "", fmt.Errorf("AI source extraction is not implemented for %s", adapter.language())
	}
}
