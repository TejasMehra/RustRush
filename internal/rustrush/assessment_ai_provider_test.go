package rustrush

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func assessmentAITestConfig(baseURL string) assessmentAIProviderConfig {
	return assessmentAIProviderConfig{
		BaseURL: baseURL, Model: "test-model", APIKeyEnv: "RUSTRUSH_TEST_AI_KEY",
		Timeout: time.Second, MaxResponseBytes: 4096,
	}
}

func TestAssessmentAIProviderConsentAndRequest(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer test-secret" {
			t.Errorf("unexpected provider request: %s", r.URL.Path)
		}
		var body struct {
			Model    string `json:"model"`
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body.Model != "test-model" || len(body.Messages) != 2 || !strings.Contains(body.Messages[1].Content, "example source") {
			t.Error("provider did not receive the selected function")
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"{\"result\":\"candidate\"}"}}]}`)
	}))
	defer server.Close()
	t.Setenv("RUSTRUSH_TEST_AI_KEY", "test-secret")
	provider, err := newOpenAICompatibleAssessmentProvider(assessmentAITestConfig(server.URL + "/v1"))
	if err != nil {
		t.Fatal(err)
	}
	request := assessmentAIGenerationRequest{Language: "python", Function: "f", Source: "example source"}
	if _, err := provider.generate(context.Background(), request, false); err == nil || calls.Load() != 0 {
		t.Fatal("request was allowed without source-transmission consent")
	}
	result, err := provider.generate(context.Background(), request, true)
	if err != nil || result != `{"result":"candidate"}` || calls.Load() != 1 {
		t.Fatalf("unexpected result %q, error %v, calls %d", result, err, calls.Load())
	}
}

func TestAssessmentAIProviderRejectsRedirectAndOversizedResponse(t *testing.T) {
	var redirected atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		redirected.Add(1)
	}))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "redirect") {
			http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
			return
		}
		fmt.Fprint(w, strings.Repeat("x", 256))
	}))
	defer server.Close()
	t.Setenv("RUSTRUSH_TEST_AI_KEY", "test-secret")
	request := assessmentAIGenerationRequest{Language: "python", Function: "f", Source: "example"}
	for _, path := range []string{"/redirect", "/large"} {
		config := assessmentAITestConfig(server.URL + path)
		config.MaxResponseBytes = 100
		provider, err := newOpenAICompatibleAssessmentProvider(config)
		if err != nil {
			t.Fatal(err)
		}
		_, err = provider.generate(context.Background(), request, true)
		if err == nil || strings.Contains(err.Error(), "test-secret") {
			t.Fatalf("unsafe provider response accepted or credential leaked: %v", err)
		}
	}
	if redirected.Load() != 0 {
		t.Fatal("redirect forwarded the request")
	}
}

func TestAssessmentAIProviderRejectsUnsafeConfiguration(t *testing.T) {
	for _, endpoint := range []string{
		"http://example.com/v1", "https://user:password@example.com/v1",
		"https://example.com/v1?token=secret", "file:///tmp/provider",
	} {
		config := assessmentAITestConfig(endpoint)
		if _, err := newOpenAICompatibleAssessmentProvider(config); err == nil {
			t.Errorf("accepted unsafe endpoint %q", endpoint)
		}
	}
}

func TestAssessmentAIProviderDoesNotExposeCredentials(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, "test-secret")
	}))
	defer server.Close()
	config := assessmentAITestConfig(server.URL)
	provider, err := newOpenAICompatibleAssessmentProvider(config)
	if err != nil {
		t.Fatal(err)
	}
	request := assessmentAIGenerationRequest{Language: "python", Function: "f", Source: "example"}
	t.Setenv(config.APIKeyEnv, "")
	if _, err := provider.generate(context.Background(), request, true); err == nil || calls.Load() != 0 {
		t.Fatal("sent a request without the configured API key")
	}
	t.Setenv(config.APIKeyEnv, "test-secret")
	if _, err := provider.generate(context.Background(), request, true); err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("provider error exposed credentials: %v", err)
	}
}
