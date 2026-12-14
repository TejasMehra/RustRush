//go:build go1.24

// http_load is a standalone, stdin/stdout JSON HTTP load generator.
// The measured counters exclude warmup; warmup has identical separate counters.
// Failures count attempts once, while timeouts, mismatches and status_errors
// are overlapping failure categories. Latency includes every completed attempt.
// The histogram has 960 fixed buckets: 1..16 ns have one bucket each, followed
// by 16 equal subdivisions of each power-of-two interval through 2^63 ns.
// The last bound is capped at MaxInt64. Relative bucket width is at most 6.25%.
// Percentiles are nearest-rank bucket upper bounds. Memory use is constant.
// The optional cgroup v2 CPU delta covers the entire cgroup and its descendants,
// not necessarily just this process. It is null when membership is unverifiable.
// Config durations are integer nanoseconds; bodies are base64 JSON byte slices.
// Probe executes once, checks required headers without disclosing their values,
// and returns the observed body and status without comparing either. Measured
// requests compare status, every required header (exactly one value), and body.
// A phase starts requests until its deadline and lets in-flight requests finish
// under their own timeouts. Its duration includes that drain. A failed warmup
// aborts measurement. startup_error and measured_error separate those phases;
// error is nonempty for any failed phase or invalid input.
// Limits: config 4 MiB, request body 1 MiB, response 1..8 MiB, concurrency
// 1..256 and concurrency*response limit <=64 MiB; warmup <=10 minutes,
// measured duration <=1 hour, request timeout <=1 minute. JSON nesting is
// limited to 100 and number spellings are preserved. Non-probe duration and
// request timeout must be positive. Empty exact expected bodies are valid.
// --archive DIR emits a Linux-only, at-most-512-MiB tar stream, including
// framing, with at most 10,000 entries including directories and depth 128.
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
	"math/bits"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	maxConfigBytes   = 4 << 20
	maxRequestBytes  = 1 << 20
	maxResponseBytes = 8 << 20
	maxInFlightBytes = 64 << 20
	maxConcurrency   = 256
	maxJSONDepth     = 100
	histogramBuckets = 960
)

type config struct {
	URL              string            `json:"url"`
	Method           string            `json:"method"`
	Headers          map[string]string `json:"headers"`
	Body             []byte            `json:"body"`
	ExpectedStatus   int               `json:"expected_status"`
	ExpectedBody     []byte            `json:"expected_body"`
	Comparison       string            `json:"comparison"`
	RequiredHeaders  map[string]string `json:"required_headers"`
	Warmup           time.Duration     `json:"warmup"`
	Duration         time.Duration     `json:"duration"`
	Concurrency      int               `json:"concurrency"`
	RequestTimeout   time.Duration     `json:"request_timeout"`
	MaxResponseBytes int               `json:"max_response_bytes"`
	Probe            bool              `json:"probe"`
}

type histogram struct {
	Count   int64                   `json:"count"`
	P50NS   int64                   `json:"p50_ns"`
	P95NS   int64                   `json:"p95_ns"`
	P99NS   int64                   `json:"p99_ns"`
	Buckets [histogramBuckets]int64 `json:"buckets"`
}

type stats struct {
	Total            int64     `json:"total"`
	Successes        int64     `json:"successes"`
	Failures         int64     `json:"failures"`
	Timeouts         int64     `json:"timeouts"`
	Mismatches       int64     `json:"mismatches"`
	StatusErrors     int64     `json:"status_errors"`
	DurationNS       int64     `json:"duration_ns"`
	LatencyHistogram histogram `json:"latency_histogram"`
}

type result struct {
	stats
	Warmup               stats             `json:"warmup"`
	ObservedStatus       int               `json:"observed_status"`
	ObservedBody         []byte            `json:"observed_body"`
	ObservedHeaders      map[string]string `json:"observed_headers"`
	ObservedHeadersMatch bool              `json:"observed_headers_match"`
	MeasuredCPUUsageNS   *uint64           `json:"measured_cpu_usage_ns"`
	CPUUsageSource       string            `json:"cpu_usage_source"`
	StartupError         string            `json:"startup_error"`
	MeasuredError        string            `json:"measured_error"`
	Error                string            `json:"error"`
}

func readConfig(r io.Reader) (config, error) {
	var c config
	data, err := io.ReadAll(io.LimitReader(r, maxConfigBytes+1))
	if err != nil {
		return c, errors.New("cannot read config")
	}
	if len(data) > maxConfigBytes {
		return c, errors.New("config exceeds 4 MiB")
	}
	// Reject duplicate keys in the config as well as in compared JSON.
	if _, err := parseJSON(data); err != nil {
		return c, errors.New("invalid config JSON")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&c); err != nil {
		return c, errors.New("invalid config")
	}
	return c, nil
}

func headerValid(k, v string) bool {
	if k == "" {
		return false
	}
	for _, ch := range []byte(k) {
		if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || strings.ContainsRune("!#$%&'*+-.^_`|~", rune(ch))) {
			return false
		}
	}
	for _, ch := range []byte(v) {
		if ch == 127 || ch < 32 && ch != '\t' {
			return false
		}
	}
	return true
}

func validate(c config) error {
	u, err := url.Parse(c.URL)
	if err != nil || u == nil || u.Scheme != "http" || u.User != nil || u.Opaque != "" || strings.Contains(c.URL, "#") {
		return errors.New("url must be an http URL without userinfo or fragment")
	}
	port := u.Port()
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 || u.Host != "service:"+port || u.Hostname() != "service" {
		return errors.New("url host must be service with a numeric port")
	}
	if c.Method == "" || strings.EqualFold(c.Method, "CONNECT") {
		return errors.New("method must be a non-CONNECT HTTP method")
	}
	if _, err := http.NewRequest(c.Method, c.URL, nil); err != nil {
		return errors.New("invalid request method or URL")
	}
	for _, headers := range []map[string]string{c.Headers, c.RequiredHeaders} {
		seen := make(map[string]bool)
		for k, v := range headers {
			canonical := http.CanonicalHeaderKey(k)
			if !headerValid(k, v) || seen[canonical] {
				return errors.New("invalid or duplicate header")
			}
			seen[canonical] = true
		}
	}
	for k := range c.Headers {
		switch strings.ToLower(k) {
		case "host", "connection", "content-length", "transfer-encoding", "upgrade", "trailer", "expect", "proxy-authorization", "proxy-connection":
			return errors.New("request header is not allowed")
		}
	}
	if len(c.Body) > maxRequestBytes || len(c.ExpectedBody) > maxResponseBytes {
		return errors.New("request or expected body exceeds limit")
	}
	if c.MaxResponseBytes < 1 || c.MaxResponseBytes > maxResponseBytes {
		return errors.New("max_response_bytes must be between 1 and 8388608")
	}
	if len(c.ExpectedBody) > c.MaxResponseBytes {
		return errors.New("expected body exceeds max_response_bytes")
	}
	if c.Concurrency < 1 || c.Concurrency > maxConcurrency || int64(c.Concurrency)*int64(c.MaxResponseBytes) > maxInFlightBytes {
		return errors.New("invalid concurrency or in-flight response memory limit")
	}
	if c.RequestTimeout <= 0 || c.RequestTimeout > time.Minute {
		return errors.New("request_timeout must be positive and at most one minute")
	}
	if c.Warmup < 0 || c.Warmup > 10*time.Minute || c.Duration < 0 || c.Duration > time.Hour || !c.Probe && c.Duration == 0 {
		return errors.New("invalid warmup or duration")
	}
	if !c.Probe {
		if c.ExpectedStatus < 100 || c.ExpectedStatus > 599 {
			return errors.New("expected_status must be between 100 and 599")
		}
		if c.Comparison != "exact" && c.Comparison != "json" {
			return errors.New("comparison must be exact or json")
		}
		if c.Comparison == "json" {
			if _, err := parseJSON(c.ExpectedBody); err != nil {
				return errors.New("invalid expected JSON")
			}
		}
	}
	return nil
}

func parseValue(d *json.Decoder, depth int) (any, error) {
	if depth > maxJSONDepth {
		return nil, errors.New("JSON nesting exceeds limit")
	}
	t, err := d.Token()
	if err != nil {
		return nil, err
	}
	switch v := t.(type) {
	case json.Delim:
		switch v {
		case '{':
			m := make(map[string]any)
			for d.More() {
				key, err := d.Token()
				if err != nil {
					return nil, err
				}
				k, ok := key.(string)
				if !ok {
					return nil, errors.New("invalid object key")
				}
				if _, exists := m[k]; exists {
					return nil, errors.New("duplicate JSON key")
				}
				value, err := parseValue(d, depth+1)
				if err != nil {
					return nil, err
				}
				m[k] = value
			}
			_, err = d.Token()
			return m, err
		case '[':
			var a []any
			for d.More() {
				value, err := parseValue(d, depth+1)
				if err != nil {
					return nil, err
				}
				a = append(a, value)
			}
			_, err = d.Token()
			return a, err
		}
	default:
		return v, nil
	}
	return nil, errors.New("invalid JSON value")
}

func parseJSON(data []byte) (any, error) {
	if !utf8.Valid(data) || !json.Valid(data) {
		return nil, errors.New("invalid JSON")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	return parseValue(d, 0)
}

type attempt struct {
	status       int
	body         []byte
	headersMatch bool
	err          error
	timeout      bool
	mismatch     bool
	statusErr    bool
	latency      time.Duration
}

func makeClient(c config) *http.Client {
	u, _ := url.Parse(c.URL)
	address := u.Host
	dialer := &net.Dialer{Timeout: c.RequestTimeout, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if addr != address {
				return nil, errors.New("destination not allowed")
			}
			return dialer.DialContext(ctx, network, address)
		},
		DisableCompression: true, MaxIdleConns: c.Concurrency, MaxIdleConnsPerHost: c.Concurrency,
		MaxConnsPerHost: c.Concurrency, IdleConnTimeout: 90 * time.Second,
		ResponseHeaderTimeout: c.RequestTimeout, MaxResponseHeaderBytes: 64 << 10,
	}
	return &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func doAttempt(ctx context.Context, c config, client *http.Client, expected any) (a attempt) {
	start := time.Now()
	defer func() { a.latency = time.Since(start) }()
	reqCtx, cancel := context.WithTimeout(ctx, c.RequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, c.Method, c.URL, bytes.NewReader(c.Body))
	if err != nil {
		a.err = errors.New("invalid request")
		return
	}
	for k, v := range c.Headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		a.timeout = errors.Is(err, context.DeadlineExceeded)
		switch {
		case a.timeout:
			a.err = errors.New("request timed out")
		case errors.Is(err, context.Canceled):
			a.err = errors.New("request canceled")
		default:
			a.err = errors.New("request failed")
		}
		return
	}
	defer resp.Body.Close()
	a.status = resp.StatusCode
	a.headersMatch = true
	for k, v := range c.RequiredHeaders {
		values := resp.Header.Values(k)
		if len(values) != 1 || values[0] != v {
			a.headersMatch = false
			a.mismatch = true
		}
	}
	a.body, err = io.ReadAll(io.LimitReader(resp.Body, int64(c.MaxResponseBytes)+1))
	if err != nil {
		a.timeout = errors.Is(err, context.DeadlineExceeded)
		if a.timeout {
			a.err = errors.New("response body timed out")
		} else {
			a.err = errors.New("response body read failed")
		}
	}
	if len(a.body) > c.MaxResponseBytes {
		a.body = a.body[:c.MaxResponseBytes]
		a.err = errors.New("response body exceeds max_response_bytes")
	}
	if c.Probe {
		return
	}
	a.statusErr = a.status != c.ExpectedStatus
	if a.err == nil {
		switch c.Comparison {
		case "exact":
			a.mismatch = a.mismatch || !bytes.Equal(a.body, c.ExpectedBody)
		case "json":
			actual, err := parseJSON(a.body)
			a.mismatch = a.mismatch || err != nil || !reflect.DeepEqual(actual, expected)
		}
	}
	return
}

func (s *stats) record(a attempt) {
	s.Total++
	if a.err != nil || a.mismatch || a.statusErr {
		s.Failures++
	} else {
		s.Successes++
	}
	if a.timeout {
		s.Timeouts++
	}
	if a.mismatch {
		s.Mismatches++
	}
	if a.statusErr {
		s.StatusErrors++
	}
	ns := a.latency.Nanoseconds()
	if ns < 1 {
		ns = 1
	}
	idx := histogramIndex(ns)
	s.LatencyHistogram.Buckets[idx]++
	s.LatencyHistogram.Count++
}

func histogramIndex(ns int64) int {
	if ns <= 16 {
		return int(ns - 1)
	}
	v := uint64(ns - 1)
	exponent := bits.Len64(v) - 1
	sub := (v - uint64(1)<<exponent) >> (exponent - 4)
	return 16 + (exponent-4)*16 + int(sub)
}

func histogramUpperBound(i int) int64 {
	if i < 16 {
		return int64(i + 1)
	}
	exponent := (i-16)/16 + 4
	sub := (i-16)%16 + 1
	bound := uint64(1)<<exponent + uint64(sub)<<(exponent-4)
	if bound > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(bound)
}

func (h *histogram) finish() {
	percentile := func(p int64) int64 {
		if h.Count == 0 {
			return 0
		}
		rank := h.Count/100*p + (h.Count%100*p+99)/100
		var count int64
		for i, n := range h.Buckets {
			count += n
			if count >= rank {
				return histogramUpperBound(i)
			}
		}
		return 0
	}
	h.P50NS, h.P95NS, h.P99NS = percentile(50), percentile(95), percentile(99)
}

func phase(ctx context.Context, c config, client *http.Client, duration time.Duration, expected any) stats {
	var s stats
	var mu sync.Mutex
	var wg sync.WaitGroup
	start := time.Now()
	end := start.Add(duration)
	for i := 0; i < c.Concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil && time.Now().Before(end) {
				a := doAttempt(ctx, c, client, expected)
				mu.Lock()
				s.record(a)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	s.DurationNS = time.Since(start).Nanoseconds()
	s.LatencyHistogram.finish()
	return s
}

func readLimitedFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err == nil && int64(len(b)) > limit {
		err = errors.New("file exceeds limit")
	}
	return b, err
}

// Only use a conventional unified mount rooted at /, and verify that the
// resolved cgroup actually contains this process before trusting its counter.
type cpuSample struct {
	usage uint64
	group string
	info  os.FileInfo
}

func cgroupV2CPU() (cpuSample, error) {
	var sample cpuSample
	mounts, err := readLimitedFile("/proc/self/mountinfo", 1<<20)
	if err != nil {
		return sample, err
	}
	found := false
	for _, line := range strings.Split(string(mounts), "\n") {
		parts := strings.SplitN(line, " - ", 2)
		if len(parts) != 2 {
			continue
		}
		left, right := strings.Fields(parts[0]), strings.Fields(parts[1])
		if len(left) >= 5 && len(right) >= 1 && left[3] == "/" && left[4] == "/sys/fs/cgroup" && right[0] == "cgroup2" {
			found = true
			break
		}
	}
	if !found {
		return sample, errors.New("unverified cgroup v2 mount")
	}
	cgroups, err := readLimitedFile("/proc/self/cgroup", 64<<10)
	if err != nil {
		return sample, err
	}
	var group string
	for _, line := range strings.Split(string(cgroups), "\n") {
		if strings.HasPrefix(line, "0::/") {
			group = strings.TrimPrefix(line, "0::")
			break
		}
	}
	if group == "" || filepath.Clean(group) != group {
		return sample, errors.New("unverified cgroup path")
	}
	dir := filepath.Join("/sys/fs/cgroup", strings.TrimPrefix(group, "/"))
	info, err := os.Stat(dir)
	if err != nil {
		return sample, err
	}
	procs, err := readLimitedFile(filepath.Join(dir, "cgroup.procs"), 1<<20)
	if err != nil {
		return sample, err
	}
	member := false
	for _, pid := range strings.Fields(string(procs)) {
		if pid == strconv.Itoa(os.Getpid()) {
			member = true
			break
		}
	}
	if !member {
		return sample, errors.New("unverified cgroup membership")
	}
	data, err := readLimitedFile(filepath.Join(dir, "cpu.stat"), 64<<10)
	if err != nil {
		return sample, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "usage_usec" {
			usage, err := strconv.ParseUint(fields[1], 10, 64)
			return cpuSample{usage: usage, group: group, info: info}, err
		}
	}
	return sample, errors.New("cgroup CPU usage unavailable")
}

func run(ctx context.Context, c config, client *http.Client) result {
	r := result{ObservedHeaders: map[string]string{}, ObservedBody: []byte{}}
	if err := validate(c); err != nil {
		r.StartupError = err.Error()
		r.Error = r.StartupError
		return r
	}
	if client == nil {
		client = makeClient(c)
	}
	// The redirect policy also applies when tests inject a transport.
	clientCopy := *client
	clientCopy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	client = &clientCopy
	defer client.CloseIdleConnections()
	var expected any
	if !c.Probe && c.Comparison == "json" {
		expected, _ = parseJSON(c.ExpectedBody)
	}
	if c.Probe {
		start := time.Now()
		a := doAttempt(ctx, c, client, nil)
		r.stats.record(a)
		r.DurationNS = time.Since(start).Nanoseconds()
		r.LatencyHistogram.finish()
		r.ObservedStatus, r.ObservedBody = a.status, a.body
		r.ObservedHeadersMatch = a.headersMatch
		if r.ObservedBody == nil {
			r.ObservedBody = []byte{}
		}
		if a.err != nil {
			r.StartupError = a.err.Error()
			r.Error = r.StartupError
		} else if a.mismatch {
			r.StartupError = "required headers mismatch"
			r.Error = r.StartupError
		}
		return r
	}
	if c.Warmup > 0 {
		r.Warmup = phase(ctx, c, client, c.Warmup, expected)
		if r.Warmup.Failures > 0 || r.Warmup.Total == 0 {
			r.StartupError = "warmup failed or completed no requests"
			r.Error = r.StartupError
			return r
		}
	}
	if ctx.Err() != nil {
		r.StartupError = "run canceled"
		r.Error = r.StartupError
		return r
	}
	cpuStart, cpuStartErr := cgroupV2CPU()
	fmt.Fprintln(os.Stderr, "RUSTRUSH_MEASURE_START")
	r.stats = phase(ctx, c, client, c.Duration, expected)
	fmt.Fprintln(os.Stderr, "RUSTRUSH_MEASURE_END")
	cpuEnd, cpuEndErr := cgroupV2CPU()
	if cpuStartErr == nil && cpuEndErr == nil && cpuStart.group == cpuEnd.group &&
		os.SameFile(cpuStart.info, cpuEnd.info) && cpuEnd.usage >= cpuStart.usage &&
		cpuEnd.usage-cpuStart.usage <= math.MaxUint64/1000 {
		ns := (cpuEnd.usage - cpuStart.usage) * 1000
		r.MeasuredCPUUsageNS = &ns
		r.CPUUsageSource = "cgroup_v2"
	}
	switch {
	case ctx.Err() != nil:
		r.MeasuredError = "run canceled"
	case r.Total == 0:
		r.MeasuredError = "completed no requests"
	case r.Failures != 0:
		r.MeasuredError = "one or more requests failed"
	}
	r.Error = r.MeasuredError
	return r
}

type cappedWriter struct {
	w         io.Writer
	remaining int64
}

func (w *cappedWriter) Write(p []byte) (int, error) {
	if int64(len(p)) > w.remaining {
		return 0, errors.New("archive size limit exceeded")
	}
	n, err := w.w.Write(p)
	w.remaining -= int64(n)
	return n, err
}

// Linux O_PATH pins an inode without opening a device or blocking on a FIFO.
// /proc/self/fd then reopens that same, verified inode for traversal or reading.
const (
	linuxOPath     = 0x200000
	linuxONoFollow = 0x20000
	linuxONonblock = 0x800
)

func openArchiveChild(dir *os.Root, name string, info os.FileInfo) (*os.Root, error) {
	dirFile, err := dir.OpenFile(name, linuxOPath|linuxONoFollow|linuxONonblock, 0)
	if err != nil {
		return nil, errors.New("cannot open archive directory")
	}
	openedFile, err := dirFile.Stat()
	if err != nil || !openedFile.IsDir() || !os.SameFile(info, openedFile) {
		dirFile.Close()
		return nil, errors.New("archive directory changed")
	}
	sub, err := os.OpenRoot(fmt.Sprintf("/proc/self/fd/%d", dirFile.Fd()))
	dirFile.Close()
	if err != nil {
		return nil, errors.New("cannot open archive directory")
	}
	opened, err := sub.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		sub.Close()
		return nil, errors.New("archive directory changed")
	}
	return sub, nil
}

func openArchiveRoot(path string) (*os.Root, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, errors.New("invalid archive directory")
	}
	root, err := os.OpenRoot("/")
	if err != nil {
		return nil, errors.New("cannot open archive directory")
	}
	for _, name := range strings.Split(strings.TrimPrefix(absolute, "/"), "/") {
		if name == "" {
			continue
		}
		info, err := root.Lstat(name)
		if err != nil || !info.IsDir() {
			root.Close()
			return nil, errors.New("invalid archive directory")
		}
		next, err := openArchiveChild(root, name, info)
		root.Close()
		if err != nil {
			return nil, err
		}
		root = next
	}
	return root, nil
}

func archiveDir(path string, out io.Writer, maxEntries int, maxBytes int64) error {
	if runtime.GOOS != "linux" {
		return errors.New("archive mode requires Linux")
	}
	root, err := openArchiveRoot(path)
	if err != nil {
		return err
	}
	defer root.Close()
	tw := tar.NewWriter(&cappedWriter{w: out, remaining: maxBytes})
	var entries int
	var bytesTotal int64
	var walk func(*os.Root, string, int) error
	walk = func(dir *os.Root, prefix string, depth int) error {
		if depth > 128 {
			return errors.New("archive nesting exceeds limit")
		}
		f, err := dir.Open(".")
		if err != nil {
			return errors.New("cannot open archive directory")
		}
		defer f.Close()
		for {
			batch, readErr := f.ReadDir(256)
			for _, entry := range batch {
				entries++
				if entries > maxEntries {
					return errors.New("archive entry limit exceeded")
				}
				name := entry.Name()
				info, err := dir.Lstat(name)
				if err != nil {
					return errors.New("cannot inspect archive entry")
				}
				archiveName := prefix + name
				switch {
				case info.IsDir():
					sub, err := openArchiveChild(dir, name, info)
					if err != nil {
						return err
					}
					err = tw.WriteHeader(&tar.Header{Name: archiveName + "/", Typeflag: tar.TypeDir, Mode: 0755, Format: tar.FormatPAX})
					if err == nil {
						err = walk(sub, archiveName+"/", depth+1)
					}
					sub.Close()
					if err != nil {
						return err
					}
				case info.Mode().IsRegular():
					if info.Size() < 0 || info.Size() > maxBytes-bytesTotal {
						return errors.New("archive size limit exceeded")
					}
					pathFile, err := dir.OpenFile(name, linuxOPath|linuxONoFollow|linuxONonblock, 0)
					if err != nil {
						return errors.New("cannot open archive file")
					}
					opened, statErr := pathFile.Stat()
					if statErr != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) || opened.Size() != info.Size() {
						pathFile.Close()
						return errors.New("archive file changed")
					}
					file, err := os.Open(fmt.Sprintf("/proc/self/fd/%d", pathFile.Fd()))
					pathFile.Close()
					if err != nil {
						return errors.New("cannot open archive file")
					}
					opened, statErr = file.Stat()
					if statErr != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) || opened.Size() != info.Size() {
						file.Close()
						return errors.New("archive file changed")
					}
					bytesTotal += info.Size()
					err = tw.WriteHeader(&tar.Header{Name: archiveName, Typeflag: tar.TypeReg, Mode: 0644 | int64(info.Mode().Perm()&0111), Size: info.Size(), Format: tar.FormatPAX})
					if err == nil {
						_, err = io.CopyN(tw, file, info.Size())
					}
					if err == nil {
						var extra [1]byte
						n, extraErr := file.Read(extra[:])
						if n != 0 || extraErr != io.EOF {
							err = errors.New("archive file changed")
						}
					}
					if err == nil {
						final, statErr := file.Stat()
						if statErr != nil || final.Size() != info.Size() || !final.ModTime().Equal(info.ModTime()) {
							err = errors.New("archive file changed")
						}
					}
					file.Close()
					if err != nil {
						return errors.New("cannot archive file")
					}
				default:
					return errors.New("archive contains non-regular entry")
				}
			}
			if readErr == io.EOF {
				break
			}
			if readErr != nil {
				return errors.New("cannot read archive directory")
			}
		}
		return nil
	}
	if err := walk(root, "", 0); err != nil {
		return err
	}
	return tw.Close()
}

func main() {
	if len(os.Args) > 1 {
		if len(os.Args) != 3 || os.Args[1] != "--archive" {
			fmt.Fprintln(os.Stderr, "invalid arguments")
			os.Exit(2)
		}
		if err := archiveDir(os.Args[2], os.Stdout, 10000, 512<<20); err != nil {
			fmt.Fprintln(os.Stderr, "archive failed")
			os.Exit(1)
		}
		return
	}
	c, err := readConfig(os.Stdin)
	var r result
	if err != nil {
		r = result{ObservedBody: []byte{}, ObservedHeaders: map[string]string{}, StartupError: err.Error(), Error: err.Error()}
	} else {
		r = run(context.Background(), c, nil)
	}
	if err := json.NewEncoder(os.Stdout).Encode(r); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
}
