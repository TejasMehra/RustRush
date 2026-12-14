package main

import (
	"strings"
	"testing"

	httpservices "github.com/TejasMehra/RustRush/examples/http-services"
)

func TestHTTPDemoRequiresConsentAndSupportedLanguage(t *testing.T) {
	if err := httpDemo(nil); err == nil || !strings.Contains(err.Error(), "--allow-execute") {
		t.Fatalf("missing consent guidance: %v", err)
	}
	if err := httpDemo([]string{"--baseline-language", "ruby", "--allow-execute"}); err == nil {
		t.Fatal("unsupported baseline accepted")
	}
	for _, path := range []string{"go/main.go", "python/server.py", "node/server.js", "rust/main.rs", "fixtures/valid.json", "go.json", "python.json", "node.json"} {
		if _, err := httpservices.Files.ReadFile(path); err != nil {
			t.Fatalf("embedded demo missing %s: %v", path, err)
		}
	}
}
