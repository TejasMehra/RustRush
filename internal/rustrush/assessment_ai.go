package rustrush

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	var candidate assessmentAIIntermediate
	decoder := json.NewDecoder(bytes.NewBufferString(content))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&candidate); err != nil {
		return candidate, errors.New("AI returned an invalid structured candidate")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return candidate, errors.New("AI returned trailing candidate data")
	}
	if candidate.InputType != "list[int]" || candidate.OutputType != "int" ||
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

func assessmentAIGeneratePython(ctx context.Context, runtime *assessmentRuntime, target AssessmentFunction,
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
	request := assessmentAIGenerationRequest{Language: "python", Function: target.Function, Source: extracted.Source}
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
