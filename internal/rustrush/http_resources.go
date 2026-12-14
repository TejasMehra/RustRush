package rustrush

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// HTTPResources describes Docker daemon samples taken inside the measured
// window. CPU time and throttling cover only the interval between samples.
type HTTPResources struct {
	Status            string   `json:"status"`
	Reason            string   `json:"reason,omitempty"`
	Samples           int      `json:"samples"`
	SampleDurationNS  *int64   `json:"sample_duration_ns"`
	CPUTimeNS         *uint64  `json:"cpu_time_ns"`
	AverageCPUPercent *float64 `json:"average_cpu_percent"`
	MemoryBytes       *uint64  `json:"memory_bytes"`
	SampledPeakBytes  *uint64  `json:"sampled_peak_memory_bytes"`
	ThrottledNS       *uint64  `json:"cpu_throttled_ns"`
}

type httpResourceSample struct {
	at        time.Time
	cpu       *uint64
	memory    *uint64
	throttled *uint64
}

func summarizeHTTPResources(samples []httpResourceSample, collectionErr error) HTTPResources {
	result := HTTPResources{Status: "unavailable", Samples: len(samples)}
	complete := len(samples) >= 2 && collectionErr == nil
	cpuValid, throttleValid, timestampsValid := len(samples) >= 2, len(samples) >= 2, len(samples) >= 2
	for i, sample := range samples {
		if sample.cpu == nil || sample.memory == nil || *sample.memory == 0 || sample.throttled == nil {
			complete = false
		}
		if sample.cpu == nil || (i > 0 && (samples[i-1].cpu == nil || *sample.cpu < *samples[i-1].cpu)) {
			cpuValid = false
		}
		if sample.throttled == nil || (i > 0 && (samples[i-1].throttled == nil || *sample.throttled < *samples[i-1].throttled)) {
			throttleValid = false
		}
		if sample.at.IsZero() || (i > 0 && !sample.at.After(samples[i-1].at)) {
			timestampsValid = false
		}
		if sample.memory != nil && *sample.memory > 0 {
			value := *sample.memory
			result.MemoryBytes = &value
			if result.SampledPeakBytes == nil || value > *result.SampledPeakBytes {
				peak := value
				result.SampledPeakBytes = &peak
			}
		}
	}
	if len(samples) >= 2 {
		first, last := samples[0], samples[len(samples)-1]
		duration := last.at.Sub(first.at).Nanoseconds()
		if duration > 0 && timestampsValid && cpuValid {
			cpu := *last.cpu - *first.cpu
			percent := float64(cpu) * 100 / float64(duration)
			result.SampleDurationNS, result.CPUTimeNS, result.AverageCPUPercent = &duration, &cpu, &percent
		}
		if duration > 0 && timestampsValid && throttleValid {
			throttled := *last.throttled - *first.throttled
			result.ThrottledNS = &throttled
		}
	}
	if result.MemoryBytes != nil || result.CPUTimeNS != nil {
		result.Status = "partial"
	}
	if complete && result.MemoryBytes != nil && result.CPUTimeNS != nil && result.ThrottledNS != nil {
		result.Status = "available"
	} else if collectionErr != nil {
		result.Reason = "Docker resource statistics were unavailable or interrupted"
	} else if len(samples) < 2 {
		result.Reason = "fewer than two resource samples in the measurement window"
	} else {
		result.Reason = "one or more resource counters were unavailable, invalid, or reset"
	}
	return result
}

type httpResourceMonitor struct {
	mu      sync.Mutex
	active  bool
	samples []httpResourceSample
	err     error
	cancel  context.CancelFunc
	done    chan struct{}
	start   chan struct{}
	once    sync.Once
}

func startHTTPResourceMonitor(ctx context.Context, endpoint, container string) *httpResourceMonitor {
	ctx, cancel := context.WithCancel(ctx)
	m := &httpResourceMonitor{cancel: cancel, done: make(chan struct{}), start: make(chan struct{})}
	go func() {
		defer close(m.done)
		select {
		case <-m.start:
		case <-ctx.Done():
			return
		}
		if !strings.HasPrefix(endpoint, "unix:///") || !namePattern.MatchString(container) {
			m.err = errors.New("Docker resource sampling is unavailable for this endpoint")
			return
		}
		socket := strings.TrimPrefix(endpoint, "unix://")
		transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		}}
		defer transport.CloseIdleConnections()
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/containers/"+container+"/stats?stream=1", nil)
		if err != nil {
			m.err = err
			return
		}
		response, err := (&http.Client{Transport: transport}).Do(request)
		if err != nil {
			m.err = err
			return
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			m.err = fmt.Errorf("Docker stats returned status %d", response.StatusCode)
			return
		}
		decoder := json.NewDecoder(io.LimitReader(response.Body, 16<<20))
		for {
			var data struct {
				Read time.Time `json:"read"`
				CPU  struct {
					Usage struct {
						Total *uint64 `json:"total_usage"`
					} `json:"cpu_usage"`
					Throttling struct {
						Time *uint64 `json:"throttled_time"`
					} `json:"throttling_data"`
				} `json:"cpu_stats"`
				Memory struct {
					Usage *uint64 `json:"usage"`
				} `json:"memory_stats"`
			}
			if err := decoder.Decode(&data); err != nil {
				if ctx.Err() == nil {
					m.err = err
				}
				return
			}
			m.mu.Lock()
			if m.active {
				if len(m.samples) >= 2048 {
					m.mu.Unlock()
					m.err = errors.New("Docker resource sampling exceeded its limit")
					return
				}
				m.samples = append(m.samples, httpResourceSample{at: data.Read, cpu: data.CPU.Usage.Total, memory: data.Memory.Usage, throttled: data.CPU.Throttling.Time})
			}
			m.mu.Unlock()
		}
	}()
	return m
}

func (m *httpResourceMonitor) mark(active bool) {
	m.mu.Lock()
	m.active = active
	m.mu.Unlock()
	if active {
		m.once.Do(func() { close(m.start) })
	}
}

func (m *httpResourceMonitor) finish() HTTPResources {
	m.cancel()
	<-m.done
	m.mu.Lock()
	defer m.mu.Unlock()
	return summarizeHTTPResources(m.samples, m.err)
}

type httpPhaseWriter struct {
	monitor *httpResourceMonitor
	pending string
}

func (w *httpPhaseWriter) Write(data []byte) (int, error) {
	w.pending += string(data)
	for {
		line, rest, ok := strings.Cut(w.pending, "\n")
		if !ok {
			break
		}
		w.pending = rest
		switch line {
		case "RUSTRUSH_MEASURE_START":
			w.monitor.mark(true)
		case "RUSTRUSH_MEASURE_END":
			w.monitor.mark(false)
		}
	}
	if len(w.pending) > 1024 {
		w.pending = ""
	}
	return len(data), nil
}
