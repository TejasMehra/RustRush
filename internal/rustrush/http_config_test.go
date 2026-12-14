package rustrush

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHTTPProfileValidation(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "base", "main"), "base")
	writeTestFile(t, filepath.Join(root, "candidate", "main"), "candidate")
	writeTestFile(t, filepath.Join(root, "body"), "{}")
	config := filepath.Join(root, HTTPConfigFilename)
	valid := `{"version":1,"baseline_language":"go","baseline":{"path":"base","run":["server"],"port":8080,"readiness_path":"/health"},"candidate":{"path":"candidate","run":["server"],"port":8080,"readiness_path":"/health"},"request":{"method":"POST","path":"/api?q=1","body_file":"body","headers":{"Authorization":"Bearer secret"},"expected_status":201,"comparison":"json"},"warmup":"0s","duration":"1s","repetitions":3,"concurrency":[1,8]}`
	load := func(s string) (HTTPProfile, error) {
		t.Helper()
		if err := os.WriteFile(config, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		return LoadHTTPProfile(config)
	}
	p, err := load(valid)
	if err != nil {
		t.Fatal(err)
	}
	if p.Baseline.Path != filepath.Join(root, "base") || p.Request.BodyFile != filepath.Join(root, "body") || p.Output != filepath.Join(root, "results") || p.Warmup != 0 || p.Duration != time.Second {
		t.Fatal("incorrect resolved profile")
	}
	if p.GeneratorCPUs != p.CPUs || p.GeneratorMemory != p.Memory {
		t.Fatal("legacy profiles must retain their generator limits")
	}
	separate, err := load(strings.Replace(valid, `"concurrency":[1,8]`, `"concurrency":[1,8],"generator_cpus":"2","generator_memory":"1g"`, 1))
	if err != nil || separate.GeneratorCPUs != "2" || separate.GeneratorMemory != "1g" || separate.CPUs != p.CPUs {
		t.Fatalf("separate generator limits: %+v, %v", separate, err)
	}
	for _, tc := range []struct{ name, config string }{
		{"duplicate", strings.Replace(valid, `"version":1`, `"version":1,"version":1`, 1)},
		{"wrong case", strings.Replace(valid, `"version":1`, `"Version":1`, 1)},
		{"unknown nested", strings.Replace(valid, `"port":8080`, `"extra":1,"port":8080`, 1)},
		{"null", strings.Replace(valid, `"body_file":"body"`, `"body_file":null`, 1)},
		{"trailing", valid + `{}`},
		{"version", strings.Replace(valid, `"version":1`, `"version":2`, 1)},
		{"language", strings.Replace(valid, `"go"`, `"ruby"`, 1)},
		{"project", strings.Replace(valid, `"path":"base"`, `"path":"missing"`, 1)},
		{"body", strings.Replace(valid, `"body_file":"body"`, `"body_file":"missing"`, 1)},
		{"command", strings.Replace(valid, `["server"]`, `["server","\n"]`, 1)},
		{"empty command", strings.Replace(valid, `["server"]`, `[]`, 1)},
		{"port", strings.Replace(valid, `"port":8080`, `"port":65536`, 1)},
		{"network path", strings.Replace(valid, `/api?q=1`, `//evil/path`, 1)},
		{"escaped network path", strings.Replace(valid, `/api?q=1`, `/%2Fevil`, 1)},
		{"absolute url", strings.Replace(valid, `/api?q=1`, `http://evil`, 1)},
		{"invalid escape", strings.Replace(valid, `/api?q=1`, `/%zz`, 1)},
		{"escaped control", strings.Replace(valid, `/api?q=1`, `/?q=%0d`, 1)},
		{"host header", strings.Replace(valid, `"Authorization"`, `"Host"`, 1)},
		{"connection header", strings.Replace(valid, `"Authorization"`, `"Connection"`, 1)},
		{"CONNECT method", strings.Replace(valid, `"POST"`, `"CONNECT"`, 1)},
		{"mixed case CONNECT method", strings.Replace(valid, `"POST"`, `"ConNeCt"`, 1)},
		{"Expect header", strings.Replace(valid, `"Authorization"`, `"Expect"`, 1)},
		{"mixed case Expect header", strings.Replace(valid, `"Authorization"`, `"eXpEcT"`, 1)},
		{"required Expect header", strings.Replace(valid, `"comparison":"json"`, `"comparison":"json","required_headers":{"expect":"value"}`, 1)},
		{"header injection", strings.Replace(valid, `Bearer secret`, `secret\r\nInjected: yes`, 1)},
		{"duplicate header", strings.Replace(valid, `"Authorization":"Bearer secret"`, `"Authorization":"a","authorization":"b"`, 1)},
		{"repetitions", strings.Replace(valid, `"repetitions":3`, `"repetitions":21`, 1)},
		{"concurrency", strings.Replace(valid, `[1,8]`, `[1,129]`, 1)},
		{"concurrency duplicate", strings.Replace(valid, `[1,8]`, `[1,1]`, 1)},
		{"duration", strings.Replace(valid, `"duration":"1s"`, `"duration":"0s"`, 1)},
		{"empty duration", strings.Replace(valid, `"duration":"1s"`, `"duration":""`, 1)},
		{"empty generator CPU", strings.Replace(valid, `"concurrency":[1,8]`, `"concurrency":[1,8],"generator_cpus":""`, 1)},
		{"invalid generator CPU", strings.Replace(valid, `"concurrency":[1,8]`, `"concurrency":[1,8],"generator_cpus":"0"`, 1)},
		{"wrong duration type", strings.Replace(valid, `"duration":"1s"`, `"duration":{}`, 1)},
		{"status", strings.Replace(valid, `"expected_status":201`, `"expected_status":600`, 1)},
		{"zero status", strings.Replace(valid, `"expected_status":201`, `"expected_status":0`, 1)},
		{"fragment", strings.Replace(valid, `/api?q=1`, `/api#fragment`, 1)},
		{"comparison", strings.Replace(valid, `"comparison":"json"`, `"comparison":"other"`, 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := load(tc.config); err == nil {
				t.Fatal("invalid configuration accepted")
			}
		})
	}
}

func TestHTTPProfileSetupDoesNotTraverseProject(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "base", "main"), "base")
	writeTestFile(t, filepath.Join(root, "candidate", "main"), "candidate")
	if err := os.Symlink("main", filepath.Join(root, "base", "link")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	config := filepath.Join(root, HTTPConfigFilename)
	value := `{"version":1,"baseline_language":"go","baseline":{"path":"base","run":["server"],"port":1,"readiness_path":"/"},"candidate":{"path":"candidate","run":["server"],"port":2,"readiness_path":"/"},"request":{"path":"/"}}`
	if err := os.WriteFile(config, []byte(value), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateHTTPProfileForSetup(config); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadHTTPProfile(config); err == nil {
		t.Fatal("snapshot symlink accepted")
	}
	if err := os.WriteFile(config, []byte(strings.Repeat(" ", (1<<20)+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadHTTPProfile(config); err == nil {
		t.Fatal("oversized configuration accepted")
	}
}

func TestHTTPProfileDurationAndBodyLimits(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "base", "main"), "base")
	writeTestFile(t, filepath.Join(root, "candidate", "main"), "candidate")
	body := filepath.Join(root, "body")
	config := filepath.Join(root, HTTPConfigFilename)
	valid := `{"version":1,"baseline_language":"go","baseline":{"path":"base","run":["server"],"port":1,"readiness_path":"/"},"candidate":{"path":"candidate","run":["server"],"port":2,"readiness_path":"/"},"request":{"path":"/","body_file":"body"},"warmup":"5m","duration":"10m","startup_timeout":"5m","request_timeout":"1m"}`
	if err := os.WriteFile(body, make([]byte, 1<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	load := func(s string) error {
		t.Helper()
		if err := os.WriteFile(config, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := ValidateHTTPProfileForSetup(config)
		return err
	}
	if err := load(valid); err != nil {
		t.Fatalf("boundary values rejected: %v", err)
	}
	if _, err := LoadHTTPProfile(config); err != nil {
		t.Fatalf("full load rejected boundary values: %v", err)
	}
	for _, field := range []struct{ name, old, bad string }{
		{"warmup", `"warmup":"5m"`, `"warmup":"5m1ns"`},
		{"duration", `"duration":"10m"`, `"duration":"10m1ns"`},
		{"startup_timeout", `"startup_timeout":"5m"`, `"startup_timeout":"5m1ns"`},
		{"request_timeout", `"request_timeout":"1m"`, `"request_timeout":"1m1ns"`},
		{"duration overflow", `"duration":"10m"`, `"duration":"999999999999999999h"`},
	} {
		t.Run(field.name, func(t *testing.T) {
			if err := load(strings.Replace(valid, field.old, field.bad, 1)); err == nil {
				t.Fatal("oversized duration accepted")
			}
		})
	}
	if err := os.WriteFile(body, make([]byte, (1<<20)+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := load(valid); err == nil || !strings.Contains(err.Error(), "request body file") {
		t.Fatalf("oversized body accepted: %v", err)
	}
	if _, err := LoadHTTPProfile(config); err == nil {
		t.Fatal("full load accepted oversized body")
	}
}
