package location

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

func TestPerformanceMetricsSnapshot(t *testing.T) {
	metrics := NewPerformanceMetrics()
	metrics.ConfigureRuntime(5*time.Minute, time.Minute, true)
	metrics.observeAPI(apiTimings{
		Total: 25 * time.Millisecond, CSVProcessing: 10 * time.Millisecond,
		KafkaDeliveryWait: 15 * time.Millisecond, KafkaPendingPeak: 100,
	}, 1000, 994, 3, 1, 1, 2)
	metrics.observeMatch(40*time.Millisecond, 5, []MatchedObservation{
		{Matched: true, TrafficEligible: true},
		{Matched: false},
	}, nil)
	metrics.observeMatch(50*time.Millisecond, 5, nil, errors.New("match failed"))

	snapshot := metrics.Snapshot()
	if snapshot.API.Requests != 1 || snapshot.API.Received != 1000 || snapshot.API.Published != 994 ||
		snapshot.API.Filtered != 1 || snapshot.API.FilteredHorizontalAccuracy != 1 {
		t.Fatalf("unexpected API snapshot: %+v", snapshot.API)
	}
	if snapshot.API.KafkaPendingPeak != 100 || snapshot.API.CSVProcessingLatency.Count != 1 ||
		snapshot.API.KafkaDeliveryWaitLatency.Count != 1 {
		t.Fatalf("unexpected API stage metrics: %+v", snapshot.API)
	}
	if snapshot.Match.Traces != 2 || snapshot.Match.TracePoints != 10 || snapshot.Match.RequestsFailed != 1 {
		t.Fatalf("unexpected match counters: %+v", snapshot.Match)
	}
	if snapshot.Match.Matched != 1 || snapshot.Match.Unmatched != 1 || snapshot.Match.TrafficEligible != 1 {
		t.Fatalf("unexpected observation counters: %+v", snapshot.Match)
	}
	if snapshot.Match.Latency.Count != 2 || snapshot.Match.Latency.Buckets["+Inf"] != 2 {
		t.Fatalf("unexpected match latency: %+v", snapshot.Match.Latency)
	}
	if snapshot.Runtime.CongestionWindowSeconds != 300 ||
		snapshot.Runtime.CongestionUpdateIntervalSeconds != 60 || !snapshot.Runtime.DemoControlsEnabled {
		t.Fatalf("unexpected runtime snapshot: %+v", snapshot.Runtime)
	}
}

func TestMatchBufferMetricsExplainPointDisposition(t *testing.T) {
	metrics := NewPerformanceMetrics()
	match := &Match{
		inactivityTimeout:  2 * time.Minute,
		traceFlushInterval: 30 * time.Second, traceLookaheadCount: 2, traceMaxPointGap: 20 * time.Second,
		tracesByDriver: make(map[string]driverTrace), metrics: metrics,
	}
	now := time.Now()
	point := func(recordedAt time.Time) CanonicalEvent {
		return CanonicalEvent{DriverID: "driver-1", RecordedAt: recordedAt}
	}

	match.addIntervalPoint(point(now), now)
	match.addIntervalPoint(point(now), now)
	match.addIntervalPoint(point(now.Add(30*time.Second)), now)
	for offset := 31; offset <= 34; offset++ {
		match.addIntervalPoint(point(now.Add(time.Duration(offset)*time.Second)), now)
	}

	snapshot := metrics.Snapshot().Match
	if snapshot.PointsAccepted != 6 || snapshot.IgnoredNonIncreasing != 1 {
		t.Fatalf("unexpected accepted/rejected metrics: %+v", snapshot)
	}
	if snapshot.GapResets != 0 || snapshot.PointsDroppedOnGap != 0 {
		t.Fatalf("unexpected gap metrics: %+v", snapshot)
	}
	if snapshot.BufferedDrivers != 1 || snapshot.BufferedPoints != 6 {
		t.Fatalf("unexpected buffer gauges after trace: %+v", snapshot)
	}

	match.removeInactiveDrivers(now.Add(3 * time.Minute))
	snapshot = metrics.Snapshot().Match
	if snapshot.InactiveDriversRemoved != 1 || snapshot.PointsDroppedInactive != 6 {
		t.Fatalf("unexpected inactivity metrics: %+v", snapshot)
	}
	if snapshot.BufferedDrivers != 0 || snapshot.BufferedPoints != 0 {
		t.Fatalf("buffer gauges were not released: %+v", snapshot)
	}
}

func TestMatchMetricsCountRawDecodeFailure(t *testing.T) {
	metrics := NewPerformanceMetrics()
	match := &Match{metrics: metrics}
	err := match.processRecord(context.Background(), &kgo.Record{Value: []byte("not-json")})
	if err == nil {
		t.Fatal("expected decode error")
	}
	snapshot := metrics.Snapshot().Match
	if snapshot.RawConsumed != 1 || snapshot.DecodeFailed != 1 {
		t.Fatalf("unexpected raw metrics: %+v", snapshot)
	}
}
