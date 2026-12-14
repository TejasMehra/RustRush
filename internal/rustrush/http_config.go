package rustrush

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const HTTPConfigFilename = "rustrush.http.json"

// HTTPSide describes a project and its container commands. Port is the
// application's listening port inside its container.
type HTTPSide struct {
	Path          string   `json:"path"`
	Image         string   `json:"image,omitempty"`
	Build         []string `json:"build,omitempty"`
	Run           []string `json:"run"`
	Port          int      `json:"port"`
	ReadinessPath string   `json:"readiness_path"`
}

// HTTPRequest can contain credentials. Never include it, its headers, body or
// query string in a report or diagnostic without redaction.
type HTTPRequest struct {
	Method          string            `json:"method"`
	Path            string            `json:"path"`
	Headers         map[string]string `json:"headers,omitempty"`
	BodyFile        string            `json:"body_file,omitempty"`
	ExpectedStatus  int               `json:"expected_status"`
	Comparison      string            `json:"comparison"`
	RequiredHeaders map[string]string `json:"required_headers,omitempty"`
}

// HTTPProfile is a validated configuration with filesystem paths resolved
// relative to the configuration file.
type HTTPProfile struct {
	Version          int
	BaselineLanguage string
	Baseline         HTTPSide
	Candidate        HTTPSide
	Request          HTTPRequest
	Warmup           time.Duration
	Duration         time.Duration
	Repetitions      int
	Concurrency      []int
	StartupTimeout   time.Duration
	RequestTimeout   time.Duration
	CPUs             string
	Memory           string
	GeneratorCPUs    string
	GeneratorMemory  string
	Output           string
}

type httpConfigFile struct {
	Version          int         `json:"version"`
	BaselineLanguage string      `json:"baseline_language"`
	Baseline         HTTPSide    `json:"baseline"`
	Candidate        HTTPSide    `json:"candidate"`
	Request          HTTPRequest `json:"request"`
	Warmup           string      `json:"warmup"`
	Duration         string      `json:"duration"`
	Repetitions      *int        `json:"repetitions"`
	Concurrency      []int       `json:"concurrency"`
	StartupTimeout   string      `json:"startup_timeout"`
	RequestTimeout   string      `json:"request_timeout"`
	CPUs             string      `json:"cpus"`
	Memory           string      `json:"memory"`
	GeneratorCPUs    string      `json:"generator_cpus"`
	GeneratorMemory  string      `json:"generator_memory"`
	Output           string      `json:"output"`
}

// LoadHTTPProfile validates a profile and checks project snapshot limits. It
// does not start containers or execute project commands.
func LoadHTTPProfile(filename string) (HTTPProfile, error) {
	return loadHTTPProfile(filename, true)
}

// ValidateHTTPProfileForSetup validates without traversing project directories.
func ValidateHTTPProfileForSetup(filename string) (HTTPProfile, error) {
	return loadHTTPProfile(filename, false)
}

func loadHTTPProfile(filename string, scan bool) (HTTPProfile, error) {
	var result HTTPProfile
	absolute, err := filepath.Abs(filename)
	if err != nil {
		return result, fmt.Errorf("resolve HTTP config: %w", err)
	}
	data, _, err := readWorkloadFileLimit(absolute, "HTTP config", 1<<20)
	if err != nil {
		return result, err
	}
	if _, err := workloadOutputKey(data, "json"); err != nil {
		return result, fmt.Errorf("invalid HTTP config JSON: %w", err)
	}
	var object map[string]any
	if err := json.Unmarshal(data, &object); err != nil || object == nil {
		return result, errors.New("HTTP config must be a JSON object")
	}
	if containsConfigNull(object) {
		return result, errors.New("HTTP config must not contain null values")
	}
	if err := validateProfileKeys(object, "config", []string{"version", "baseline_language", "baseline", "candidate", "request", "warmup", "duration", "repetitions", "concurrency", "startup_timeout", "request_timeout", "cpus", "memory", "generator_cpus", "generator_memory", "output"}); err != nil {
		return result, err
	}
	for _, field := range []struct {
		name string
		keys []string
	}{
		{"baseline", []string{"path", "image", "build", "run", "port", "readiness_path"}},
		{"candidate", []string{"path", "image", "build", "run", "port", "readiness_path"}},
		{"request", []string{"method", "path", "headers", "body_file", "expected_status", "comparison", "required_headers"}},
	} {
		if value, ok := object[field.name].(map[string]any); ok {
			if err := validateProfileKeys(value, field.name, field.keys); err != nil {
				return result, err
			}
		}
	}
	for _, field := range []string{"warmup", "duration", "startup_timeout", "request_timeout", "cpus", "memory", "generator_cpus", "generator_memory", "output"} {
		if value, ok := object[field].(string); ok && value == "" {
			return result, fmt.Errorf("%s must not be empty", field)
		}
	}
	if req, ok := object["request"].(map[string]any); ok {
		for _, field := range []string{"method", "body_file", "comparison"} {
			if value, present := req[field].(string); present && value == "" {
				return result, fmt.Errorf("request %s must not be empty", field)
			}
		}
		if status, present := req["expected_status"].(float64); present && status == 0 {
			return result, errors.New("request expected_status must be between 100 and 599")
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var config httpConfigFile
	if err := decoder.Decode(&config); err != nil {
		return result, fmt.Errorf("invalid HTTP config: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return result, errors.New("HTTP config must contain exactly one JSON object")
	}
	if config.Version != 1 {
		return result, errors.New("HTTP config version must be 1")
	}
	if config.BaselineLanguage != "go" && config.BaselineLanguage != "python" && config.BaselineLanguage != "nodejs" {
		return result, errors.New("baseline_language must be go, python, or nodejs")
	}
	baseDir := filepath.Dir(absolute)
	resolve := func(value, label string) (string, error) {
		if value == "" || invalidHTTPText(value) {
			return "", fmt.Errorf("%s must be a valid nonempty path", label)
		}
		if !filepath.IsAbs(value) {
			value = filepath.Join(baseDir, value)
		}
		return filepath.Abs(value)
	}
	for _, item := range []struct {
		name string
		side *HTTPSide
	}{{"baseline", &config.Baseline}, {"candidate", &config.Candidate}} {
		side := item.side
		side.Path, err = resolve(side.Path, item.name)
		if err != nil {
			return result, err
		}
		if _, _, err = workloadProject(side.Path, item.name); err != nil {
			return result, err
		}
		if err = validateHTTPProject(side.Path, scan); err != nil {
			return result, fmt.Errorf("%s project: %w", item.name, err)
		}
		if side.Image != "" && !imagePattern.MatchString(side.Image) {
			return result, fmt.Errorf("%s image is invalid", item.name)
		}
		for _, command := range []struct {
			name     string
			args     []string
			required bool
		}{
			{item.name + " build", side.Build, false}, {item.name + " run", side.Run, true},
		} {
			if command.args != nil && len(command.args) == 0 {
				return result, fmt.Errorf("%s must not be empty", command.name)
			}
			if err := validateWorkloadCommand(command.args, command.name, command.required); err != nil {
				return result, err
			}
			for _, arg := range command.args {
				if invalidHTTPText(arg) {
					return result, fmt.Errorf("%s contains an invalid argument", command.name)
				}
			}
		}
		if side.Port < 1 || side.Port > 65535 {
			return result, fmt.Errorf("%s port must be between 1 and 65535", item.name)
		}
		if err := validateHTTPPath(side.ReadinessPath); err != nil {
			return result, fmt.Errorf("%s readiness_path: %w", item.name, err)
		}
	}
	request := &config.Request
	if request.Method == "" {
		request.Method = "GET"
	}
	if !httpToken(request.Method) {
		return result, errors.New("request method must be a valid HTTP token")
	}
	if strings.EqualFold(request.Method, "CONNECT") {
		return result, errors.New("request method CONNECT is not supported")
	}
	if err := validateHTTPPath(request.Path); err != nil {
		return result, fmt.Errorf("request path: %w", err)
	}
	if request.ExpectedStatus == 0 {
		request.ExpectedStatus = 200
	}
	if request.ExpectedStatus < 100 || request.ExpectedStatus > 599 {
		return result, errors.New("request expected_status must be between 100 and 599")
	}
	if request.Comparison == "" {
		request.Comparison = "exact"
	}
	if request.Comparison != "exact" && request.Comparison != "json" {
		return result, errors.New("request comparison must be exact or json")
	}
	if err := validateHTTPHeaders(request.Headers, "headers"); err != nil {
		return result, err
	}
	if err := validateHTTPHeaders(request.RequiredHeaders, "required_headers"); err != nil {
		return result, err
	}
	if request.BodyFile != "" {
		request.BodyFile, err = resolve(request.BodyFile, "body_file")
		if err != nil {
			return result, err
		}
		if _, _, err := readWorkloadFileLimit(request.BodyFile, "request body file", 1<<20); err != nil {
			return result, err
		}
	}
	parseDuration := func(value, name, fallback string, zero bool, max time.Duration) (time.Duration, error) {
		if value == "" {
			value = fallback
		}
		d, err := time.ParseDuration(value)
		if err != nil || d < 0 || (!zero && d == 0) || d > max {
			if zero {
				return 0, fmt.Errorf("%s must be a duration between 0 and %s", name, max)
			}
			return 0, fmt.Errorf("%s must be a positive duration no greater than %s", name, max)
		}
		return d, nil
	}
	if result.Warmup, err = parseDuration(config.Warmup, "warmup", "2s", true, 5*time.Minute); err != nil {
		return HTTPProfile{}, err
	}
	if result.Duration, err = parseDuration(config.Duration, "duration", "10s", false, 10*time.Minute); err != nil {
		return HTTPProfile{}, err
	}
	if result.StartupTimeout, err = parseDuration(config.StartupTimeout, "startup_timeout", "30s", false, 5*time.Minute); err != nil {
		return HTTPProfile{}, err
	}
	if result.RequestTimeout, err = parseDuration(config.RequestTimeout, "request_timeout", "5s", false, time.Minute); err != nil {
		return HTTPProfile{}, err
	}
	result.Repetitions = 3
	if config.Repetitions != nil {
		result.Repetitions = *config.Repetitions
	}
	if result.Repetitions < 3 || result.Repetitions > 20 {
		return HTTPProfile{}, errors.New("repetitions must be between 3 and 20")
	}
	if config.Concurrency == nil {
		config.Concurrency = []int{1}
	}
	if len(config.Concurrency) == 0 || len(config.Concurrency) > 128 {
		return HTTPProfile{}, errors.New("concurrency must contain 1 to 128 distinct values")
	}
	seen := map[int]bool{}
	for _, n := range config.Concurrency {
		if n < 1 || n > 128 || seen[n] {
			return HTTPProfile{}, errors.New("concurrency values must be distinct and between 1 and 128")
		}
		seen[n] = true
	}
	if config.CPUs == "" {
		config.CPUs = DefaultContainerCPUs
	}
	if config.Memory == "" {
		config.Memory = DefaultContainerMemory
	}
	if err := (ContainerConfig{CPUs: config.CPUs, Memory: config.Memory}).withDefaults().validate(); err != nil {
		return HTTPProfile{}, errors.New("HTTP resource limits are invalid; use cpus up to 64 and memory such as 512m")
	}
	if config.GeneratorCPUs == "" {
		config.GeneratorCPUs = config.CPUs
	}
	if config.GeneratorMemory == "" {
		config.GeneratorMemory = config.Memory
	}
	if err := (ContainerConfig{CPUs: config.GeneratorCPUs, Memory: config.GeneratorMemory}).withDefaults().validate(); err != nil {
		return HTTPProfile{}, errors.New("HTTP generator resource limits are invalid; use generator_cpus up to 64 and generator_memory such as 512m")
	}
	if config.Output == "" {
		config.Output = "results"
	}
	config.Output, err = resolve(config.Output, "output")
	if err != nil {
		return HTTPProfile{}, err
	}
	if _, err := ValidateProfileOutput(config.Output); err != nil {
		return HTTPProfile{}, err
	}
	result.Version, result.BaselineLanguage = config.Version, config.BaselineLanguage
	result.Baseline, result.Candidate, result.Request = config.Baseline, config.Candidate, config.Request
	result.Concurrency, result.CPUs, result.Memory, result.Output = config.Concurrency, config.CPUs, config.Memory, config.Output
	result.GeneratorCPUs, result.GeneratorMemory = config.GeneratorCPUs, config.GeneratorMemory
	return result, nil
}

func validateHTTPProject(project string, scan bool) error {
	info, err := os.Lstat(project)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		_, _, err = readWorkloadFile(project, "project file")
		return err
	}
	if !scan {
		return nil
	}
	files, total := 0, int64(0)
	return filepath.WalkDir(project, func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return errors.New("project contains a symlink or non-regular file")
		}
		files++
		if files > maxCopyFiles {
			return errors.New("project exceeds snapshot file limit")
		}
		data, _, err := readWorkloadFileLimit(name, "project file", maxCopyBytes-total)
		if err != nil {
			return err
		}
		total += int64(len(data))
		return nil
	})
}

func invalidHTTPText(s string) bool {
	if !utf8.ValidString(s) {
		return true
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func validateHTTPPath(value string) error {
	if value == "" || !strings.HasPrefix(value, "/") || strings.HasPrefix(value, "//") || strings.ContainsAny(value, "\\#") || invalidHTTPText(value) {
		return errors.New("must be a local absolute path, not a URL")
	}
	u, err := url.ParseRequestURI(value)
	if err != nil || u.IsAbs() || u.Host != "" || u.Fragment != "" {
		return errors.New("must be a valid local request path")
	}
	decoded, err := url.PathUnescape(value)
	if err != nil || invalidHTTPText(decoded) || strings.HasPrefix(decoded, "//") || strings.Contains(decoded, "\\") {
		return errors.New("contains an invalid escape or unsafe path")
	}
	return nil
}

var httpTokenPattern = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")

func httpToken(value string) bool { return httpTokenPattern.MatchString(value) }

func validateHTTPHeaders(headers map[string]string, label string) error {
	seen := map[string]bool{}
	for name, value := range headers {
		canonical := http.CanonicalHeaderKey(name)
		lower := strings.ToLower(name)
		switch lower {
		case "host", "connection", "proxy-connection", "keep-alive", "transfer-encoding", "te", "trailer", "upgrade", "content-length", "proxy-authenticate", "proxy-authorization", "expect":
			return fmt.Errorf("%s contains a forbidden transport header", label)
		}
		if !httpToken(name) || canonical == "" || seen[lower] || invalidHTTPText(value) {
			return fmt.Errorf("%s contains an invalid or duplicate header", label)
		}
		seen[lower] = true
	}
	return nil
}
