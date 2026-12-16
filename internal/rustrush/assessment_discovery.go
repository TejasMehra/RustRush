package rustrush

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type AssessmentSourceHint struct {
	Path     string
	Function string
	Language string
}

type AssessmentDiscovery struct {
	Languages  []string
	Frameworks []string
	Sources    []AssessmentSourceHint
	Tests      []string
	Truncated  bool
}

var nodeFunctionHint = regexp.MustCompile(`(?m)^\s*(?:export\s+)?function\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*\(`)

// DiscoverAssessmentProject only inspects project files; its hints are not a compatibility check.
func DiscoverAssessmentProject(root string) (AssessmentDiscovery, error) {
	var result AssessmentDiscovery
	absolute, err := filepath.Abs(root)
	if err != nil {
		return result, fmt.Errorf("resolve project path: %w", err)
	}
	info, err := os.Lstat(absolute)
	if err != nil {
		return result, fmt.Errorf("inspect project path: %w", err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return result, fmt.Errorf("project path %q is not a directory", root)
	}
	languages, frameworks := map[string]bool{}, map[string]bool{}
	summary, err := scanProject(absolute, func(path, language string, contents []byte) {
		if projectMarker(filepath.Base(path)) {
			for _, evidence := range projectEvidence(path, contents) {
				if evidence.Kind == "declared_framework" {
					frameworks[evidence.Name] = true
				}
			}
		}
		switch language {
		case "Python", "Go", "JavaScript", "TypeScript":
			languages[language] = true
		default:
			return
		}
		name := filepath.Base(path)
		if strings.HasSuffix(name, "_test.go") || strings.HasPrefix(name, "test_") ||
			strings.HasSuffix(name, "_test.py") || strings.Contains(name, ".test.") || strings.Contains(name, ".spec.") {
			if len(result.Tests) < 12 {
				result.Tests = append(result.Tests, path)
			} else {
				result.Truncated = true
			}
			return
		}
		add := func(function string) {
			if len(result.Sources) < 24 {
				result.Sources = append(result.Sources, AssessmentSourceHint{Path: path, Function: function, Language: language})
			} else {
				result.Truncated = true
			}
		}
		switch language {
		case "Python":
			if name == "main.py" || name == "app.py" || name == "__main__.py" {
				add("")
			}
		case "Go":
			file, parseErr := parser.ParseFile(token.NewFileSet(), path, contents, parser.ImportsOnly)
			if parseErr == nil {
				for _, item := range file.Imports {
					if item.Path.Value == `"net/http"` {
						frameworks["Go net/http (import)"] = true
					}
				}
			}
			file, parseErr = parser.ParseFile(token.NewFileSet(), path, contents, 0)
			if parseErr == nil && file.Name.Name != "main" {
				for _, decl := range file.Decls {
					function, ok := decl.(*ast.FuncDecl)
					if ok && function.Recv == nil {
						add(function.Name.Name)
					}
				}
			}
		case "JavaScript", "TypeScript":
			ext := strings.ToLower(filepath.Ext(path))
			if ext != ".js" && ext != ".cjs" && ext != ".ts" && ext != ".cts" {
				return
			}
			for _, match := range nodeFunctionHint.FindAllSubmatch(contents, 25) {
				add(string(match[1]))
			}
		}
	})
	if err != nil {
		return AssessmentDiscovery{}, err
	}
	result.Truncated = result.Truncated || summary.truncated
	for language := range languages {
		result.Languages = append(result.Languages, language)
	}
	for framework := range frameworks {
		result.Frameworks = append(result.Frameworks, framework)
	}
	sort.Strings(result.Languages)
	sort.Strings(result.Frameworks)
	return result, nil
}
