//go:build go1.24 && !windows

package main

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func testConfig() config {
	return config{
		URL: "http://service:8080/test", Method: "GET",
		ExpectedStatus: 200, Comparison: "exact", Duration: 30 * time.Millisecond,
		Concurrency: 2, RequestTimeout: time.Second, MaxResponseBytes: 1024,
	}
}

func testClient(s *httptest.Server) *http.Client {
	d := &net.Dialer{}
	t := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return d.DialContext(ctx, network, s.Listener.Addr().String())
		},
	}
	return &http.Client{Transport: t}
}

func TestJSONComparison(t *testing.T) {
	for _, tt := range []struct {
		name, expected, actual string
		equal                  bool
	}{
		{"whitespace and order", `{"a":[1,true],"b":null}`, " { \"b\": null, \"a\": [1, true] } ", true},
		{"precise integers", `9007199254740992`, `9007199254740993`, false},
		{"decimal spelling", `1`, `1.0`, false},
		{"exponent spelling", `1e1`, `1E1`, false},
		{"decimal exponent spelling", `-123.4500e200`, `-12345e198`, false},
		{"very large exponents", `1e100000000000000000000`, `10e99999999999999999999`, false},
		{"negative zero", `-0e500`, `0`, false},
		{"same long number", strings.Repeat("9", 5000), strings.Repeat("9", 5000), true},
		{"number not string", `1`, `"1e0"`, false},
		{"duplicate keys", `{"a":1}`, `{"a":1,"a":1}`, false},
		{"nested duplicate keys", `{"a":{"x":1}}`, `{"a":{"x":1,"\u0078":1}}`, false},
		{"trailing content", `1`, `1 2`, false},
		{"array order", `[1,2]`, `[2,1]`, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			expected, err := parseJSON([]byte(tt.expected))
			if err != nil {
				t.Fatal(err)
			}
			actual, err := parseJSON([]byte(tt.actual))
			got := err == nil && reflect.DeepEqual(expected, actual)
			if got != tt.equal {
				t.Fatalf("equal = %v; err = %v", got, err)
			}
		})
	}
}

func TestJSONUTF8AndNesting(t *testing.T) {
	for _, data := range [][]byte{
		{'"', 0xff, '"'},
		{'{', '"', 0xff, '"', ':', '1', '}'},
	} {
		if _, err := parseJSON(data); err == nil {
			t.Fatal("accepted invalid UTF-8")
		}
	}
	for _, tt := range []struct {
		depth int
		valid bool
	}{{100, true}, {101, false}} {
		input := strings.Repeat("[", tt.depth) + "0" + strings.Repeat("]", tt.depth)
		_, err := parseJSON([]byte(input))
		if (err == nil) != tt.valid {
			t.Fatalf("depth %d: %v", tt.depth, err)
		}
	}
}

func TestValidationAndConfig(t *testing.T) {
	base := testConfig()
	for _, tt := range []struct {
		name string
		edit func(*config)
	}{
		{"wrong host", func(c *config) { c.URL = "http://service.evil:8080" }},
		{"missing port", func(c *config) { c.URL = "http://service/" }},
		{"userinfo", func(c *config) { c.URL = "http://x@service:8080/" }},
		{"fragment", func(c *config) { c.URL = "http://service:8080/#" }},
		{"https", func(c *config) { c.URL = "https://service:8080/" }},
		{"unsafe header", func(c *config) { c.Headers = map[string]string{"Host": "other"} }},
		{"duplicate header", func(c *config) { c.Headers = map[string]string{"foo": "a", "Foo": "b"} }},
		{"bad header value", func(c *config) { c.Headers = map[string]string{"A": "a\r\nb"} }},
		{"connect", func(c *config) { c.Method = "connect" }},
		{"concurrency", func(c *config) { c.Concurrency = 257 }},
		{"memory", func(c *config) { c.Concurrency, c.MaxResponseBytes = 256, 1<<20 }},
		{"timeout", func(c *config) { c.RequestTimeout = 0 }},
		{"duration", func(c *config) { c.Duration = 0 }},
		{"duplicate expected JSON", func(c *config) { c.Comparison, c.ExpectedBody = "json", []byte(`{"a":1,"a":2}`) }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := base
			tt.edit(&c)
			if err := validate(c); err == nil {
				t.Fatal("expected validation error")
			}
			r := run(context.Background(), c, nil)
			if r.StartupError == "" || r.Error == "" || r.Total != 0 {
				t.Fatalf("invalid result: %+v", r)
			}
		})
	}
	for _, input := range []string{
		`{"url":"x","url":"y"}`, `{"unknown":1}`, `{} {}`, `{"concurrency":1.5}`,
	} {
		if _, err := readConfig(strings.NewReader(input)); err == nil {
			t.Errorf("accepted %q", input)
		}
	}
	if _, err := readConfig(strings.NewReader(strings.Repeat(" ", maxConfigBytes+1))); err == nil {
		t.Fatal("accepted oversized config")
	}
}

func TestMeasuredComparisonAndHeaders(t *testing.T) {
	var body atomic.Value
	body.Store(`{"n":9007199254740993}`)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Input") != "sent" {
			t.Error("request header missing")
		}
		w.Header().Set("X-Check", "yes")
		fmt.Fprint(w, body.Load().(string))
	}))
	defer s.Close()
	c := testConfig()
	c.Comparison = "json"
	c.ExpectedBody = []byte(` { "n" : 9007199254740993 } `)
	c.Headers = map[string]string{"X-Input": "sent"}
	c.RequiredHeaders = map[string]string{"x-check": "yes"}
	r := run(context.Background(), c, testClient(s))
	if r.Error != "" || r.Total == 0 || r.Total != r.Successes || r.LatencyHistogram.Count != r.Total {
		t.Fatalf("successful run: %+v", r)
	}
	body.Store(`{"n":9007199254740993.0}`)
	r = run(context.Background(), c, testClient(s))
	if r.Total == 0 || r.Mismatches != r.Total || r.MeasuredError == "" {
		t.Fatalf("number spelling mismatch: %+v", r)
	}
	body.Store(string([]byte{'"', 0xff, '"'}))
	r = run(context.Background(), c, testClient(s))
	if r.Total == 0 || r.Mismatches != r.Total || r.MeasuredError == "" {
		t.Fatalf("invalid UTF-8 response: %+v", r)
	}
	body.Store(`{"n":9007199254740992}`)
	r = run(context.Background(), c, testClient(s))
	if r.Failures != r.Total || r.Mismatches != r.Total || r.MeasuredError == "" || r.Successes != 0 {
		t.Fatalf("mismatching run: %+v", r)
	}
	body.Store(`{"n":9007199254740993}`)
	c.RequiredHeaders["x-check"] = "no"
	r = run(context.Background(), c, testClient(s))
	if r.Mismatches != r.Total || r.Total == 0 {
		t.Fatalf("header mismatch: %+v", r)
	}
	c.Comparison, c.ExpectedBody, c.RequiredHeaders = "exact", []byte(` {"n":9007199254740993}`), nil
	r = run(context.Background(), c, testClient(s))
	if r.Mismatches != r.Total || r.Total == 0 {
		t.Fatalf("exact whitespace mismatch: %+v", r)
	}
}

func TestProbeAndRedirect(t *testing.T) {
	var calls atomic.Int64
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("X-Check", "present")
		w.Header().Set("Location", "http://example.invalid/")
		w.WriteHeader(302)
		fmt.Fprint(w, "redirect body")
	}))
	defer s.Close()
	c := testConfig()
	c.Probe, c.Duration = true, 0
	c.RequiredHeaders = map[string]string{"X-Check": "present"}
	r := run(context.Background(), c, testClient(s))
	if r.Error != "" || r.Total != 1 || r.Successes != 1 || calls.Load() != 1 || r.ObservedStatus != 302 || string(r.ObservedBody) != "redirect body" || !r.ObservedHeadersMatch || len(r.ObservedHeaders) != 0 {
		t.Fatalf("probe result: %+v calls=%d", r, calls.Load())
	}
	c.Probe, c.Duration = false, 20*time.Millisecond
	c.ExpectedStatus, c.ExpectedBody, c.RequiredHeaders = 302, []byte("redirect body"), nil
	r = run(context.Background(), c, testClient(s))
	if r.Error != "" || r.Total == 0 || r.Total != r.Successes {
		t.Fatalf("redirect was not treated as response: %+v", r)
	}
}

func TestRequiredHeaderPresenceAndMultiplicity(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("X-Multiple", "a")
		w.Header().Add("X-Multiple", "b")
	}))
	defer s.Close()
	c := testConfig()
	c.RequiredHeaders = map[string]string{"X-Missing": ""}
	r := run(context.Background(), c, testClient(s))
	if r.Total == 0 || r.Mismatches != r.Total {
		t.Fatalf("missing empty header passed: %+v", r)
	}
	c.RequiredHeaders = map[string]string{"X-Multiple": "a"}
	r = run(context.Background(), c, testClient(s))
	if r.Total == 0 || r.Mismatches != r.Total {
		t.Fatalf("multiple header values passed: %+v", r)
	}
	c.Probe = true
	r = run(context.Background(), c, testClient(s))
	if r.Total != 1 || r.Failures != 1 || r.StartupError == "" {
		t.Fatalf("probe accepted multiple header values: %+v", r)
	}
}

func TestWarmupStatusAndEmptyBody(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	defer s.Close()
	c := testConfig()
	c.Warmup, c.ExpectedStatus = 20*time.Millisecond, 204
	r := run(context.Background(), c, testClient(s))
	if r.Error != "" || r.Warmup.Total == 0 || r.Total == 0 || r.Warmup.Total != r.Warmup.Successes {
		t.Fatalf("empty response: %+v", r)
	}
	c.ExpectedStatus = 200
	r = run(context.Background(), c, testClient(s))
	if r.Warmup.Total == 0 || r.Warmup.StatusErrors != r.Warmup.Total || r.Total != 0 || r.StartupError == "" || r.MeasuredError != "" {
		t.Fatalf("warmup failure: %+v", r)
	}
	c.Warmup = 0
	r = run(context.Background(), c, testClient(s))
	if r.Total == 0 || r.StatusErrors != r.Total || r.Failures != r.Total || r.MeasuredError == "" {
		t.Fatalf("measured status errors: %+v", r)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestFailureTimeoutAndBodyLimit(t *testing.T) {
	t.Run("transport failure", func(t *testing.T) {
		c := testConfig()
		c.Probe = true
		client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("connection failed")
		})}
		r := run(context.Background(), c, client)
		if r.Total != 1 || r.Failures != 1 || r.StartupError == "" || r.Successes != 0 || r.LatencyHistogram.Count != 1 {
			t.Fatalf("failure: %+v", r)
		}
	})
	t.Run("body limit", func(t *testing.T) {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "12345") }))
		defer s.Close()
		c := testConfig()
		c.Probe, c.MaxResponseBytes = true, 4
		r := run(context.Background(), c, testClient(s))
		if r.Failures != 1 || r.Error == "" || string(r.ObservedBody) != "1234" || r.ObservedStatus != 200 {
			t.Fatalf("body limit: %+v", r)
		}
		c.Probe, c.Duration = false, 20*time.Millisecond
		r = run(context.Background(), c, testClient(s))
		if r.Total == 0 || r.Failures != r.Total || r.MeasuredError == "" {
			t.Fatalf("measured body limit: %+v", r)
		}
	})
	t.Run("timeout", func(t *testing.T) {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			<-r.Context().Done()
		}))
		defer s.Close()
		c := testConfig()
		c.RequestTimeout, c.Duration = 10*time.Millisecond, 15*time.Millisecond
		r := run(context.Background(), c, testClient(s))
		if r.Total == 0 || r.Failures != r.Total || r.Timeouts != r.Total || r.MeasuredError == "" {
			t.Fatalf("timeout: %+v", r)
		}
	})
}

func TestConcurrencyAndCancellation(t *testing.T) {
	var active, maxActive atomic.Int64
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := active.Add(1)
		for old := maxActive.Load(); n > old && !maxActive.CompareAndSwap(old, n); old = maxActive.Load() {
		}
		defer active.Add(-1)
		select {
		case <-time.After(20 * time.Millisecond):
		case <-r.Context().Done():
		}
	}))
	defer s.Close()
	c := testConfig()
	c.Concurrency, c.Duration = 4, 50*time.Millisecond
	r := run(context.Background(), c, testClient(s))
	if r.Error != "" || maxActive.Load() != 4 || r.Total < 4 || r.LatencyHistogram.Count != r.Total {
		t.Fatalf("concurrency result: %+v; max=%d", r, maxActive.Load())
	}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(5*time.Millisecond, cancel)
	c.Duration = time.Second
	r = run(ctx, c, testClient(s))
	if r.MeasuredError == "" || r.Total == 0 || r.Failures == 0 || r.LatencyHistogram.Count != r.Total {
		t.Fatalf("cancellation result: %+v", r)
	}
}

func TestHistogramAndResultJSON(t *testing.T) {
	var s stats
	for _, ns := range []time.Duration{1, 2, 3, 5, 9} {
		s.record(attempt{latency: ns})
	}
	s.LatencyHistogram.finish()
	h := s.LatencyHistogram
	if h.Count != 5 || h.P50NS != 3 || h.P95NS != 9 || h.P99NS != 9 || h.Buckets[2] != 1 {
		t.Fatalf("histogram = %+v", h)
	}
	r := run(context.Background(), config{}, nil)
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"total", "successes", "failures", "timeouts", "mismatches", "status_errors", "duration_ns", "latency_histogram", "warmup", "observed_status", "observed_body", "observed_headers", "observed_headers_match", "startup_error", "measured_error", "error", "measured_cpu_usage_ns", "cpu_usage_source"} {
		if _, ok := fields[key]; !ok {
			t.Errorf("missing result field %s in %s", key, data)
		}
	}
	if string(fields["measured_cpu_usage_ns"]) != "null" {
		t.Fatalf("CPU should be unavailable on invalid config: %s", data)
	}
}

func TestHistogramBounds(t *testing.T) {
	var previous int64
	for i := 0; i < histogramBuckets; i++ {
		upper := histogramUpperBound(i)
		if upper <= previous || histogramIndex(previous+1) != i || histogramIndex(upper) != i {
			t.Fatalf("invalid bucket %d: previous=%d upper=%d", i, previous, upper)
		}
		if i >= 16 && upper-previous > previous/16 {
			t.Fatalf("bucket %d too wide: %d..%d", i, previous+1, upper)
		}
		previous = upper
	}
	if previous != math.MaxInt64 {
		t.Fatalf("histogram ends at %d", previous)
	}
	for _, n := range []int64{1, 16, 17, 31, 32, 33, 63, 64, 65, 999, 1000000000, math.MaxInt64 - 1, math.MaxInt64} {
		index := histogramIndex(n)
		if index < 0 || index >= histogramBuckets {
			t.Fatalf("value %d: bucket %d outside histogram", n, index)
		}
		upper := histogramUpperBound(index)
		if upper < n || (upper-n) > n/16 {
			t.Fatalf("value %d: invalid bucket upper bound %d", n, upper)
		}
	}
	var s stats
	for _, ns := range []int64{32, 33, 34, 35, math.MaxInt64} {
		s.record(attempt{latency: time.Duration(ns)})
	}
	s.LatencyHistogram.finish()
	if s.LatencyHistogram.P50NS != 34 || s.LatencyHistogram.P95NS != math.MaxInt64 || s.LatencyHistogram.P99NS != math.MaxInt64 {
		t.Fatalf("incorrect nearest-rank percentiles: %+v", s.LatencyHistogram)
	}
}

func TestProbeDoesNotLeakSecrets(t *testing.T) {
	c := testConfig()
	c.URL += "?token=query-secret"
	c.Probe = true
	c.RequiredHeaders = map[string]string{"X-Secret": "header-secret"}
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("query-secret header-secret")
	})}
	r := run(context.Background(), c, client)
	b, _ := json.Marshal(r)
	if r.Error == "" || strings.Contains(string(b), "query-secret") || strings.Contains(string(b), "header-secret") {
		t.Fatalf("error disclosed secrets: %s", b)
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Secret", "different-secret")
		fmt.Fprint(w, "response")
	}))
	defer s.Close()
	r = run(context.Background(), c, testClient(s))
	b, _ = json.Marshal(r)
	if r.StartupError == "" || r.Mismatches != 1 || r.ObservedHeadersMatch || r.ObservedStatus != 200 ||
		string(r.ObservedBody) != "response" || strings.Contains(string(b), "secret") {
		t.Fatalf("probe mismatch leaked values: %s", b)
	}
	c.Headers = map[string]string{"secret-header": "bad\nsecret-value"}
	r = run(context.Background(), c, nil)
	if strings.Contains(r.Error, "secret") {
		t.Fatalf("validation disclosed header: %s", r.Error)
	}
}

func archiveTestDir(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("archive mode requires Linux")
	}
	name := fmt.Sprintf("http-load-archive-test-%d-%d", os.Getpid(), time.Now().UnixNano())
	if err := os.Mkdir(name, 0700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(name) })
	return name
}

func TestArchive(t *testing.T) {
	dir := archiveTestDir(t)
	if err := os.Mkdir(filepath.Join(dir, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "nested", "run"), []byte("hello"), 0700); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := archiveDir(dir, &out, 100, 1<<20); err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(&out)
	seen := map[string]bool{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		seen[h.Name] = true
		switch h.Name {
		case "nested/":
			if h.Typeflag != tar.TypeDir {
				t.Fatal("expected directory")
			}
		case "nested/run":
			b, err := io.ReadAll(tr)
			if err != nil || string(b) != "hello" || h.Mode != 0744 || h.Uid != 0 || h.Gid != 0 {
				t.Fatalf("file header=%+v body=%q err=%v", h, b, err)
			}
		default:
			t.Fatalf("unexpected entry %q", h.Name)
		}
	}
	if !seen["nested/"] || !seen["nested/run"] {
		t.Fatalf("missing entries: %v", seen)
	}
}

func TestArchiveRejectsUnsafeEntriesAndLimits(t *testing.T) {
	t.Run("symlink", func(t *testing.T) {
		dir := archiveTestDir(t)
		if err := os.Symlink("../outside", filepath.Join(dir, "link")); err != nil {
			t.Fatal(err)
		}
		if err := archiveDir(dir, io.Discard, 10, 1<<20); err == nil {
			t.Fatal("accepted symlink")
		}
		if err := archiveDir(filepath.Join(dir, "link"), io.Discard, 10, 1<<20); err == nil {
			t.Fatal("accepted symlink root")
		}
		if err := os.Mkdir(filepath.Join(dir, "target"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(dir, "target", "inner"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("target", filepath.Join(dir, "ancestor")); err != nil {
			t.Fatal(err)
		}
		if err := archiveDir(filepath.Join(dir, "ancestor", "inner"), io.Discard, 10, 1<<20); err == nil {
			t.Fatal("accepted symlink ancestor")
		}
	})
	t.Run("fifo", func(t *testing.T) {
		dir := archiveTestDir(t)
		if err := syscall.Mkfifo(filepath.Join(dir, "pipe"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := archiveDir(dir, io.Discard, 10, 1<<20); err == nil {
			t.Fatal("accepted fifo")
		}
	})
	t.Run("limits", func(t *testing.T) {
		dir := archiveTestDir(t)
		for _, name := range []string{"one", "two"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte("abc"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := archiveDir(dir, io.Discard, 1, 1<<20); err == nil {
			t.Fatal("accepted too many entries")
		}
		var out bytes.Buffer
		if err := archiveDir(dir, &out, 10, 1024); err == nil || out.Len() > 1024 {
			t.Fatalf("archive byte limit: len=%d err=%v", out.Len(), err)
		}
	})
}

func TestArchivePinsInodeWithoutFollowingSymlinks(t *testing.T) {
	dir := archiveTestDir(t)
	if err := os.WriteFile(filepath.Join(dir, "file"), []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("file", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	flags := linuxOPath | linuxONoFollow | linuxONonblock
	link, err := root.OpenFile("link", flags, 0)
	if err != nil {
		t.Fatal(err)
	}
	info, err := link.Stat()
	link.Close()
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("symlink was followed: %v %v", info, err)
	}
	pinned, err := root.OpenFile("file", flags, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer pinned.Close()
	if err := os.Rename(filepath.Join(dir, "file"), filepath.Join(dir, "moved")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "file"), []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(fmt.Sprintf("/proc/self/fd/%d", pinned.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil || string(data) != "original" {
		t.Fatalf("reopened wrong inode: %q, %v", data, err)
	}
}

func TestRequestBody(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Write(b)
	}))
	defer s.Close()
	c := testConfig()
	c.Method, c.Body, c.ExpectedBody = "POST", []byte{0, 1, 255}, []byte{0, 1, 255}
	r := run(context.Background(), c, testClient(s))
	if r.Error != "" || r.Total == 0 || r.Total != r.Successes {
		t.Fatalf("body echo: %+v", r)
	}
}
