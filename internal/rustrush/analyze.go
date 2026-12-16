package rustrush

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const maxSourceFileBytes = 1 << 20

var (
	loopPattern     = regexp.MustCompile(`(?m)\b(for|while)\b`)
	jsonPattern     = regexp.MustCompile(`(?i)(encoding/json|json\.loads|JSON\.parse|serde_json|json\.stringify)`)
	databasePattern = regexp.MustCompile(`(?i)(\.(?:query|execute|exec|prepare)\s*\(|\bSELECT\s+\w+(?:\s*,\s*\w+)*\s+FROM\s+\w+)`)
	networkPattern  = regexp.MustCompile(`(?i)(net/http|requests\.(?:get|post|request)\s*\(|\bfetch\s*\(|axios\.(?:get|post|request)\s*\(|httpx\.(?:get|post|request)\s*\()`)
)

func Analyze(root string) (Analysis, error) {
	absolute, err := filepath.Abs(root)
	if err != nil {
		return Analysis{}, fmt.Errorf("resolve project path: %w", err)
	}
	info, err := os.Lstat(absolute)
	if err != nil {
		return Analysis{}, fmt.Errorf("inspect project path: %w", err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return Analysis{}, fmt.Errorf("project path %q is not a directory", root)
	}

	result := Analysis{
		Project:       filepath.Base(absolute),
		Languages:     []string{},
		Findings:      []Finding{},
		SchemaVersion: "1.0",
	}
	languages := map[string]bool{}
	loopFiles, jsonFiles, databaseFiles, networkFiles := []string{}, []string{}, []string{}, []string{}
	summary, err := scanProject(absolute, func(rel, language string, contents []byte) {
		if projectMarker(filepath.Base(rel)) {
			result.ProjectEvidence = append(result.ProjectEvidence, projectEvidence(rel, contents)...)
		}
		if language == "" {
			return
		}
		result.FilesInspected++
		languages[language] = true
		signals := inspectPatterns(language, rel, contents)
		if signals.loop {
			loopFiles = append(loopFiles, sourceLocation(rel, signals.loopLine))
		}
		if signals.json {
			jsonFiles = append(jsonFiles, sourceLocation(rel, signals.jsonLine))
		}
		if signals.database {
			databaseFiles = append(databaseFiles, sourceLocation(rel, signals.databaseLine))
		}
		if signals.network {
			networkFiles = append(networkFiles, sourceLocation(rel, signals.networkLine))
		}
	})
	if err != nil {
		return Analysis{}, err
	}
	result.Truncated = summary.truncated
	for language := range languages {
		result.Languages = append(result.Languages, language)
	}
	sort.Strings(result.Languages)
	addFinding := func(category, description string, files []string, nextStep string) {
		if len(files) == 0 {
			return
		}
		sort.Strings(files)
		location := strings.Join(files[:min(len(files), 3)], ", ")
		if len(files) > 3 {
			location += fmt.Sprintf(" (+%d files)", len(files)-3)
		}
		result.Findings = append(result.Findings, Finding{
			Category: category, Description: description, Location: location,
			Evidence:   "Static source-pattern match; runtime profile not collected",
			Confidence: "low", NextStep: nextStep,
		})
	}
	addFinding("cpu_hypothesis", "Loop constructs may contain compute-heavy work; source patterns cannot establish runtime cost.", loopFiles, "Profile representative requests and inspect algorithmic complexity before considering a language migration.")
	addFinding("serialization_hypothesis", "Serialization or JSON handling is present.", jsonFiles, "Measure serialization time and allocation pressure with representative payloads.")
	addFinding("database_hypothesis", "Database access patterns are present; query or network latency may dominate.", databaseFiles, "Measure query count and database wait time; optimize queries before evaluating a language rewrite.")
	addFinding("network_hypothesis", "HTTP or network-related patterns are present; these can include server code as well as external calls.", networkFiles, "Identify outgoing calls and measure dependency latency separately; a Rust rewrite may not reduce remote wait time.")
	return result, nil
}

var pythonFramework = regexp.MustCompile(`(?im)^\s*["']?(fastapi|flask|django)(?:["'\[\s<>=!~;#]|$)`)
var pythonDependencies = regexp.MustCompile(`(?m)^\s*dependencies\s*=\s*\[[^\]]*\]`)
var pythonDependencyName = regexp.MustCompile(`(?i)["'](fastapi|flask|django)(?:["'\[\s<>=!~;#]|$)`)
var goFramework = regexp.MustCompile(`(?m)^\s*(?:require\s+)?(github\.com/gin-gonic/gin|github\.com/labstack/echo/v4|github\.com/gofiber/fiber/v2)(?:\s|$)`)

func projectEvidence(path string, contents []byte) []ProjectEvidence {
	name := filepath.Base(path)
	evidence := []ProjectEvidence{{Kind: "marker", Name: name, Location: path}}
	add := func(framework string) {
		evidence = append(evidence, ProjectEvidence{Kind: "declared_framework", Name: framework, Location: path})
	}
	switch name {
	case "requirements.txt", "pyproject.toml":
		found := map[string]bool{}
		matches := pythonFramework.FindAllSubmatch(contents, -1)
		if name == "pyproject.toml" {
			for _, declaration := range pythonDependencies.FindAll(contents, -1) {
				matches = append(matches, pythonDependencyName.FindAllSubmatch(declaration, -1)...)
			}
		}
		for _, match := range matches {
			framework := strings.ToLower(string(match[1]))
			if !found[framework] {
				add(framework)
				found[framework] = true
			}
		}
	case "go.mod":
		for _, match := range goFramework.FindAllSubmatch(contents, -1) {
			add(string(match[1]))
		}
	case "package.json":
		var manifest struct {
			Dependencies    map[string]json.RawMessage `json:"dependencies"`
			DevDependencies map[string]json.RawMessage `json:"devDependencies"`
		}
		if err := json.Unmarshal(contents, &manifest); err != nil {
			evidence = append(evidence, ProjectEvidence{Kind: "invalid_manifest", Name: name, Location: path})
		} else {
			for _, framework := range []string{"express", "fastify", "@nestjs/core"} {
				if _, ok := manifest.Dependencies[framework]; ok {
					add(framework)
				} else if _, ok := manifest.DevDependencies[framework]; ok {
					add(framework)
				}
			}
		}
	}
	return evidence
}

type sourceSignals struct {
	loop                                          bool
	json                                          bool
	database                                      bool
	network                                       bool
	loopLine, jsonLine, databaseLine, networkLine int
}

func sourceLocation(path string, line int) string {
	if line > 0 {
		return fmt.Sprintf("%s:%d", path, line)
	}
	return path
}

func patternLine(pattern *regexp.Regexp, contents []byte) (bool, int) {
	location := pattern.FindIndex(contents)
	if location == nil {
		return false, 0
	}
	return true, 1 + bytes.Count(contents[:location[0]], []byte{'\n'})
}

func patternSignals(contents []byte) sourceSignals {
	var signals sourceSignals
	signals.loop, signals.loopLine = patternLine(loopPattern, contents)
	signals.json, signals.jsonLine = patternLine(jsonPattern, contents)
	signals.database, signals.databaseLine = patternLine(databasePattern, contents)
	signals.network, signals.networkLine = patternLine(networkPattern, contents)
	return signals
}

func inspectPatterns(language, path string, contents []byte) sourceSignals {
	if language != "Go" {
		return patternSignals(contents)
	}

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, contents, 0)
	if err != nil {
		return patternSignals(contents)
	}
	signals := sourceSignals{}
	mark := func(found *bool, line *int, pos token.Pos) {
		if !*found {
			*found = true
			*line = fset.Position(pos).Line
		}
	}
	aliases := make(map[string]string)
	for _, spec := range file.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		name := filepath.Base(importPath)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		aliases[name] = importPath
		switch {
		case importPath == "encoding/json":
			mark(&signals.json, &signals.jsonLine, spec.Pos())
		case strings.Contains(importPath, "sql") || strings.Contains(importPath, "gorm"):
			mark(&signals.database, &signals.databaseLine, spec.Pos())
		case strings.Contains(importPath, "http"):
			mark(&signals.network, &signals.networkLine, spec.Pos())
		}
	}
	ast.Inspect(file, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.ForStmt, *ast.RangeStmt:
			mark(&signals.loop, &signals.loopLine, node.Pos())
		case *ast.CallExpr:
			selector, ok := typed.Fun.(*ast.SelectorExpr)
			if !ok {
				break
			}
			method := strings.ToLower(selector.Sel.Name)
			switch receiver := selector.X.(type) {
			case *ast.Ident:
				if aliases[receiver.Name] == "encoding/json" && (method == "marshal" || method == "unmarshal" || method == "newencoder" || method == "newdecoder") {
					mark(&signals.json, &signals.jsonLine, node.Pos())
				}
				if (receiver.Name == "db" || receiver.Name == "pool" || receiver.Name == "conn") &&
					(method == "query" || method == "queryrow" || method == "exec" || method == "prepare") {
					mark(&signals.database, &signals.databaseLine, node.Pos())
				}
				if (receiver.Name == "http" || receiver.Name == "client") &&
					(method == "get" || method == "post" || method == "do" || method == "roundtrip") {
					mark(&signals.network, &signals.networkLine, node.Pos())
				}
			default:
				if method == "query" || method == "execute" || method == "exec" || method == "prepare" {
					mark(&signals.database, &signals.databaseLine, node.Pos())
				}
				if method == "get" || method == "post" || method == "do" || method == "roundtrip" {
					mark(&signals.network, &signals.networkLine, node.Pos())
				}
			}
		}
		return true
	})
	return signals
}

func languageFor(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".go":
		return "Go"
	case ".rs":
		return "Rust"
	case ".py":
		return "Python"
	case ".js", ".jsx", ".mjs", ".cjs":
		return "JavaScript"
	case ".ts", ".tsx", ".cts", ".mts":
		return "TypeScript"
	case ".java":
		return "Java"
	case ".cs":
		return "C#"
	case ".rb":
		return "Ruby"
	case ".php":
		return "PHP"
	default:
		return ""
	}
}

func skippedDirectory(name string) bool {
	switch strings.ToLower(name) {
	case ".git", ".hg", ".svn", "node_modules", "vendor", "target", "dist", "build", ".venv", "venv", "__pycache__", "coverage", ".cache", ".next", ".tox", ".mypy_cache", ".pytest_cache", "generated":
		return true
	default:
		return false
	}
}

func sensitiveFilename(name string) bool {
	lower := strings.ToLower(name)
	if lower == "rustrush_plan.md" {
		return true
	}
	if lower == ".env" || strings.HasPrefix(lower, ".env.") || lower == "secrets" || lower == "credentials" {
		return true
	}
	if strings.Contains(lower, "secret") || strings.Contains(lower, "credential") || strings.Contains(lower, "token") {
		return true
	}
	switch strings.ToLower(filepath.Ext(lower)) {
	case ".pem", ".key", ".p12", ".pfx", ".der":
		return true
	default:
		return false
	}
}
