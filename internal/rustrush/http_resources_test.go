package rustrush

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestSummarizeHTTPResources(t *testing.T) {
	value := func(v uint64) *uint64 { return &v }
	start := time.Unix(100, 0)
	samples := []httpResourceSample{
		{at: start, cpu: value(100), memory: value(1000), throttled: value(10)},
		{at: start.Add(time.Second), cpu: value(500000100), memory: value(2000), throttled: value(100)},
		{at: start.Add(2 * time.Second), cpu: value(1000000100), memory: value(1500), throttled: value(210)},
	}
	got := summarizeHTTPResources(samples, nil)
	if got.Status != "available" || got.CPUTimeNS == nil || *got.CPUTimeNS != 1000000000 ||
		got.AverageCPUPercent == nil || *got.AverageCPUPercent != 50 ||
		got.MemoryBytes == nil || *got.MemoryBytes != 1500 ||
		got.SampledPeakBytes == nil || *got.SampledPeakBytes != 2000 ||
		got.ThrottledNS == nil || *got.ThrottledNS != 200 {
		t.Fatalf("incorrect resource evidence: %+v", got)
	}
	reset := append([]httpResourceSample(nil), samples...)
	reset[2].cpu, reset[2].throttled = value(1), value(1)
	got = summarizeHTTPResources(reset, nil)
	if got.Status != "partial" || got.CPUTimeNS != nil || got.ThrottledNS != nil || got.SampledPeakBytes == nil {
		t.Fatalf("counter reset must not invent values: %+v", got)
	}
	reset = append([]httpResourceSample(nil), samples...)
	reset[1].cpu = value(1)
	if got := summarizeHTTPResources(reset, nil); got.CPUTimeNS != nil || got.Status != "partial" {
		t.Fatalf("intermediate counter reset accepted: %+v", got)
	}
	got = summarizeHTTPResources(samples[:1], errors.New("stream failed"))
	if got.Status != "partial" || got.CPUTimeNS != nil || got.SampledPeakBytes == nil {
		t.Fatalf("partial sample was lost or invented: %+v", got)
	}
	got = summarizeHTTPResources(nil, errors.New("unsupported"))
	if got.Status != "unavailable" || got.MemoryBytes != nil || got.CPUTimeNS != nil {
		t.Fatalf("unavailable counters must remain nil: %+v", got)
	}
	if got := summarizeHTTPResources([]httpResourceSample{{memory: value(0)}}, nil); got.MemoryBytes != nil {
		t.Fatalf("zero Docker memory counter must be unavailable: %+v", got)
	}
	samples[2].at = samples[0].at
	if got := summarizeHTTPResources(samples, nil); got.CPUTimeNS != nil {
		t.Fatalf("invalid interval accepted: %+v", got)
	}
	samples[0].at = time.Time{}
	samples[2].at = start.Add(2 * time.Second)
	if got := summarizeHTTPResources(samples, nil); got.CPUTimeNS != nil {
		t.Fatalf("missing timestamp accepted: %+v", got)
	}
}

func TestHTTPPhaseWriterHandlesSplitMarkers(t *testing.T) {
	monitor := &httpResourceMonitor{start: make(chan struct{})}
	writer := &httpPhaseWriter{monitor: monitor}
	for _, part := range []string{"RUSTRUSH_MEASURE_", "START\n", "ignored\n", "RUSTRUSH_MEASURE_END\n"} {
		if _, err := writer.Write([]byte(part)); err != nil {
			t.Fatal(err)
		}
	}
	if monitor.active || strings.Contains(writer.pending, "RUSTRUSH") {
		t.Fatal("measurement phase did not end")
	}
}
