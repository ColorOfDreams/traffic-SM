package location

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

type matcherStub struct {
	traces []Trace
}

type matchKafkaStub struct {
	commits  [][]*kgo.Record
	produced []*kgo.Record
}

func (stub *matchKafkaStub) PollRecords(context.Context, int) kgo.Fetches { return nil }
func (stub *matchKafkaStub) CommitRecords(_ context.Context, records ...*kgo.Record) error {
	batch := make([]*kgo.Record, len(records))
	for index, record := range records {
		copyRecord := *record
		batch[index] = &copyRecord
	}
	stub.commits = append(stub.commits, batch)
	return nil
}
func (stub *matchKafkaStub) ProduceSync(_ context.Context, records ...*kgo.Record) kgo.ProduceResults {
	stub.produced = append(stub.produced, records...)
	return make(kgo.ProduceResults, len(records))
}
func (stub *matchKafkaStub) AllowRebalance() {}
func (stub *matchKafkaStub) Close()          {}

func TestMatcherCommitsOnlyBeforeEarliestBufferedRawOffset(t *testing.T) {
	client := &matchKafkaStub{}
	metrics := NewPerformanceMetrics()
	match := &Match{
		client: client, metrics: metrics,
		pendingRaw: make(map[matchTopicPartition]*matchPendingPartition),
	}
	for offset := int64(10); offset <= 14; offset++ {
		match.trackRawRecord(&kgo.Record{Topic: "gps.raw.v2", Partition: 2, Offset: offset})
	}
	for _, offset := range []int64{10, 11, 13, 14} {
		match.resolveEvent(CanonicalEvent{source: rawSource{topic: "gps.raw.v2", partition: 2, offset: offset}})
	}
	if err := match.commitResolvedRecords(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(client.commits) != 1 || len(client.commits[0]) != 1 || client.commits[0][0].Offset != 11 {
		t.Fatalf("commits=%+v, want safe offset 11 before buffered offset 12", client.commits)
	}
	match.resolveEvent(CanonicalEvent{source: rawSource{topic: "gps.raw.v2", partition: 2, offset: 12}})
	if err := match.commitResolvedRecords(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(client.commits) != 2 || client.commits[1][0].Offset != 14 {
		t.Fatalf("commits=%+v, want final offset 14", client.commits)
	}
	if metrics.Snapshot().Match.RawCommitted != 5 {
		t.Fatalf("raw committed=%d, want 5", metrics.Snapshot().Match.RawCommitted)
	}
}

func TestMatcherDoesNotCommitTripGateOrTraceBufferBeforePublish(t *testing.T) {
	client := &matchKafkaStub{}
	matcher := &matcherStub{}
	match := &Match{
		client: client, matcher: matcher, matchedTopic: "gps.matched.v2", gateStateTopic: "driver.trip-gate.v1",
		gateStore: NewTripGateStore(), traceFlushInterval: 30 * time.Second, traceLookaheadCount: 0,
		traceMaxPointGap: 20 * time.Second, tracesByDriver: make(map[string]driverTrace),
		driverAnchors: make(map[string]driverAnchor), retryInitialBackoff: time.Millisecond,
		retryMaxBackoff: time.Millisecond, metrics: NewPerformanceMetrics(),
		pendingRaw: make(map[matchTopicPartition]*matchPendingPartition),
	}
	startedAt := time.Unix(4_000, 0).UTC()
	for index, seconds := range []int{0, 5, 10, 15} {
		event := gateEvent("driver-1", "IN TRIP", startedAt.Add(time.Duration(seconds)*time.Second), 3, 21, 105+float64(index)*0.00001)
		if err := processGateMatchEvent(t, match, event, int64(index)); err != nil {
			t.Fatal(err)
		}
	}
	if err := match.commitResolvedRecords(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(client.commits) != 0 {
		t.Fatalf("commits=%+v, want no commit while gate/trace points are buffered", client.commits)
	}
	final := gateEvent("driver-1", "IN TRIP", startedAt.Add(30*time.Second), 3, 21, 105.00004)
	if err := processGateMatchEvent(t, match, final, 4); err != nil {
		t.Fatal(err)
	}
	if err := match.commitResolvedRecords(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(client.commits) != 1 || client.commits[0][0].Offset != 4 {
		t.Fatalf("commits=%+v, want offset 4 after matched publish", client.commits)
	}
}

func TestMatcherSafeFrontierStopsBeforeDeferredLookahead(t *testing.T) {
	client := &matchKafkaStub{}
	matcher := &matcherStub{}
	match := &Match{
		client: client, matcher: matcher, matchedTopic: "gps.matched.v2",
		traceFlushInterval: 30 * time.Second, traceLookaheadCount: 2, traceMaxPointGap: 20 * time.Second,
		tracesByDriver: make(map[string]driverTrace), driverAnchors: make(map[string]driverAnchor),
		retryInitialBackoff: time.Millisecond, retryMaxBackoff: time.Millisecond,
		metrics: NewPerformanceMetrics(), pendingRaw: make(map[matchTopicPartition]*matchPendingPartition),
	}
	startedAt := time.Unix(5_000, 0).UTC()
	for index := range 7 {
		event := CanonicalEvent{DriverID: "driver-1", RecordedAt: startedAt.Add(time.Duration(index) * 5 * time.Second)}
		value, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		if err := match.processRecord(context.Background(), &kgo.Record{
			Topic: "gps.raw.v2", Partition: 0, Offset: int64(index), Key: []byte("driver-1"), Value: value,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := match.commitResolvedRecords(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(client.commits) != 1 || client.commits[0][0].Offset != 4 {
		t.Fatalf("commits=%+v, want offset 4 before two deferred points", client.commits)
	}
	if err := match.flushTerminalDriver(context.Background(), "driver-1"); err != nil {
		t.Fatal(err)
	}
	if err := match.commitResolvedRecords(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(client.commits) != 2 || client.commits[1][0].Offset != 6 {
		t.Fatalf("commits=%+v, want offset 6 after deferred publish", client.commits)
	}
}

func (stub *matcherStub) Match(_ context.Context, trace Trace) ([]MatchedObservation, error) {
	stub.traces = append(stub.traces, trace)
	observations := make([]MatchedObservation, len(trace.Points))
	for index, point := range trace.Points {
		key := int64(index + 1)
		observations[index] = MatchedObservation{
			DriverID: trace.DriverID, PointIndex: index, RecordedAt: point.RecordedAt,
			Matched: true, TrafficEligible: true, TraversalKey: &key,
		}
	}
	return observations, nil
}

type matchResultSinkStub struct {
	matched      []Trace
	observations [][]MatchedObservation
	dropped      []droppedTrace
}

type droppedTrace struct {
	driverID   string
	pointCount int
	reason     string
}

func (stub *matchResultSinkStub) Matched(trace Trace, observations []MatchedObservation, _ time.Duration) {
	stub.matched = append(stub.matched, trace)
	stub.observations = append(stub.observations, append([]MatchedObservation(nil), observations...))
}

func (stub *matchResultSinkStub) Dropped(driverID string, pointCount int, reason string) {
	stub.dropped = append(stub.dropped, droppedTrace{
		driverID: driverID, pointCount: pointCount, reason: reason,
	})
}

func TestProcessRecordDoesNotRepeatCanonicalHorizontalAccuracyFilter(t *testing.T) {
	metrics := NewPerformanceMetrics()
	match := &Match{
		traceFlushInterval: 30 * time.Second, traceLookaheadCount: 2, traceMaxPointGap: 20 * time.Second,
		tracesByDriver: make(map[string]driverTrace), driverAnchors: make(map[string]driverAnchor),
		metrics: metrics,
	}
	process := func(event CanonicalEvent) {
		value, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		if err := match.processRecord(context.Background(), &kgo.Record{Value: value}); err != nil {
			t.Fatal(err)
		}
	}
	process(CanonicalEvent{DriverID: "driver-1", HorizontalAcc: 20, RecordedAt: time.Unix(1, 0).UTC()})

	if got := len(match.tracesByDriver["driver-1"].points); got != 1 {
		t.Fatalf("buffered points=%d, want 1 because canonical owns this filter", got)
	}
	snapshot := metrics.Snapshot().Match
	if snapshot.RawConsumed != 1 || snapshot.PointsAccepted != 1 {
		t.Fatalf("unexpected matching metrics: %+v", snapshot)
	}
}

func TestThirtySecondBoundaryPublishesPrefixAndDefersTwoPoints(t *testing.T) {
	match, matcher, sink := durationTestMatch()
	for _, offset := range []int{0, 5, 10, 15, 20, 25, 30} {
		processMatchTestEvent(t, match, CanonicalEvent{
			DriverID: "driver-1", RecordedAt: time.Unix(int64(offset), 0).UTC(),
		})
	}
	if len(matcher.traces) != 1 || len(matcher.traces[0].Points) != 7 {
		t.Fatalf("matched traces=%+v, want one seven-point trace", matcher.traces)
	}
	if len(sink.observations) != 1 || len(sink.observations[0]) != 5 {
		t.Fatalf("published observations=%+v, want first five points", sink.observations)
	}
	current := match.tracesByDriver["driver-1"]
	if len(current.points) != 2 || current.deferredPointCount != 2 ||
		!current.points[0].RecordedAt.Equal(time.Unix(25, 0).UTC()) ||
		!current.points[1].RecordedAt.Equal(time.Unix(30, 0).UTC()) {
		t.Fatalf("deferred suffix=%+v, want points at 25s and 30s", current)
	}
	if len(sink.dropped) != 0 || match.metrics.Snapshot().Match.DurationFlushes != 1 {
		t.Fatalf("sink=%+v metrics=%+v", sink, match.metrics.Snapshot().Match)
	}
}

func TestBoundaryBelowFiveNewPointsWaitsForNextBoundary(t *testing.T) {
	match, matcher, sink := durationTestMatch()
	for _, offset := range []int{0, 10, 20, 30, 40} {
		processMatchTestEvent(t, match, CanonicalEvent{
			DriverID: "driver-1", RecordedAt: time.Unix(int64(offset), 0).UTC(),
		})
	}
	if len(matcher.traces) != 0 || len(match.tracesByDriver["driver-1"].points) != 5 {
		t.Fatalf("matcher=%+v buffers=%+v, want five points still buffered", matcher.traces, match.tracesByDriver)
	}
	processMatchTestEvent(t, match, CanonicalEvent{
		DriverID: "driver-1", RecordedAt: time.Unix(60, 0).UTC(),
	})
	if len(matcher.traces) != 1 || len(matcher.traces[0].Points) != 6 {
		t.Fatalf("matched traces=%+v, want flush at the next boundary", matcher.traces)
	}
	if len(sink.observations) != 1 || len(sink.observations[0]) != 4 || len(sink.dropped) != 0 {
		t.Fatalf("sink=%+v, want four published and two deferred", sink)
	}
}

func TestTerminalFlushPublishesDeferredPointsExactlyOnce(t *testing.T) {
	match, _, sink := durationTestMatch()
	for _, offset := range []int{0, 5, 10, 15, 20, 25, 30} {
		processMatchTestEvent(t, match, CanonicalEvent{
			DriverID: "driver-1", RecordedAt: time.Unix(int64(offset), 0).UTC(),
		})
	}
	if err := match.flushTerminalDriver(context.Background(), "driver-1"); err != nil {
		t.Fatal(err)
	}
	if len(sink.observations) != 2 || len(sink.observations[0]) != 5 || len(sink.observations[1]) != 2 {
		t.Fatalf("published batches=%+v, want 5 then terminal 2", sink.observations)
	}
	seen := make(map[int64]int)
	for _, batch := range sink.observations {
		for _, observation := range batch {
			seen[observation.RecordedAt.Unix()]++
		}
	}
	for _, offset := range []int64{0, 5, 10, 15, 20, 25, 30} {
		if seen[offset] != 1 {
			t.Fatalf("recorded_at=%d published %d times, want exactly once", offset, seen[offset])
		}
	}
}

func TestNextWindowRematchesAndPublishesPreviousDeferredPointsOnce(t *testing.T) {
	match, matcher, sink := durationTestMatch()
	for offset := 0; offset <= 60; offset += 5 {
		processMatchTestEvent(t, match, CanonicalEvent{
			DriverID: "driver-1", RecordedAt: time.Unix(int64(offset), 0).UTC(),
		})
	}
	if len(matcher.traces) != 2 || len(matcher.traces[0].Points) != 7 || len(matcher.traces[1].Points) != 8 {
		t.Fatalf("matched traces=%+v, want 7 points then 8 points", matcher.traces)
	}
	if len(sink.observations) != 2 || len(sink.observations[0]) != 5 || len(sink.observations[1]) != 6 {
		t.Fatalf("published batches=%+v, want 5 then 6 observations", sink.observations)
	}
	seen := make(map[int64]int)
	for _, batch := range sink.observations {
		for _, observation := range batch {
			seen[observation.RecordedAt.Unix()]++
		}
	}
	for offset := int64(0); offset <= 50; offset += 5 {
		if seen[offset] != 1 {
			t.Fatalf("recorded_at=%d published %d times, want exactly once", offset, seen[offset])
		}
	}
	for _, offset := range []int64{55, 60} {
		if seen[offset] != 0 {
			t.Fatalf("deferred recorded_at=%d published before future context", offset)
		}
	}
}

func TestTwentySecondGapIsKeptAndLargerGapFlushes(t *testing.T) {
	match, matcher, sink := durationTestMatch()
	for _, offset := range []int{0, 5, 10, 30} {
		processMatchTestEvent(t, match, CanonicalEvent{
			DriverID: "driver-1", RecordedAt: time.Unix(int64(offset), 0).UTC(),
		})
	}
	if len(matcher.traces) != 0 || len(match.tracesByDriver["driver-1"].points) != 4 {
		t.Fatalf("gap equal to 20 seconds unexpectedly split trace")
	}
	processMatchTestEvent(t, match, CanonicalEvent{
		DriverID: "driver-1", RecordedAt: time.Unix(51, 0).UTC(),
	})
	if len(matcher.traces) != 0 || len(sink.dropped) != 1 || sink.dropped[0].pointCount != 4 {
		t.Fatalf("gap above 20 seconds did not close the insufficient trace: matcher=%+v dropped=%+v", matcher.traces, sink.dropped)
	}
	if len(match.tracesByDriver["driver-1"].points) != 1 {
		t.Fatalf("new point did not start a fresh trace")
	}
}

func durationTestMatch() (*Match, *matcherStub, *matchResultSinkStub) {
	matcher := &matcherStub{}
	sink := &matchResultSinkStub{}
	return &Match{
		matcher: matcher, traceFlushInterval: 30 * time.Second, traceLookaheadCount: 2,
		traceMaxPointGap: 20 * time.Second,
		tracesByDriver:   make(map[string]driverTrace), driverAnchors: make(map[string]driverAnchor),
		metrics: NewPerformanceMetrics(), resultSink: sink,
	}, matcher, sink
}

func processMatchTestEvent(t *testing.T, match *Match, event CanonicalEvent) {
	t.Helper()
	value, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	if err := match.processRecord(context.Background(), &kgo.Record{Value: value}); err != nil {
		t.Fatal(err)
	}
}

func TestFlushBufferedDriverDropsTraceBelowMinimumPointCount(t *testing.T) {
	sink := &matchResultSinkStub{}
	match := &Match{
		tracesByDriver: map[string]driverTrace{
			"driver-1": {points: make([]CanonicalEvent, minimumMapMatchingPointCount-1)},
		},
		driverAnchors: make(map[string]driverAnchor),
		metrics:       NewPerformanceMetrics(),
		resultSink:    sink,
	}

	if err := match.flushTerminalDriver(context.Background(), "driver-1"); err != nil {
		t.Fatalf("flushTerminalDriver returned error: %v", err)
	}
	if len(sink.matched) != 0 {
		t.Fatalf("matched trace count = %d, want 0", len(sink.matched))
	}
	if len(sink.dropped) != 1 {
		t.Fatalf("dropped trace count = %d, want 1", len(sink.dropped))
	}
	if sink.dropped[0].pointCount != minimumMapMatchingPointCount-1 ||
		sink.dropped[0].reason != "insufficient_terminal_trace_points" {
		t.Fatalf("dropped trace = %+v", sink.dropped[0])
	}
	if _, exists := match.tracesByDriver["driver-1"]; exists {
		t.Fatal("driver trace was not released")
	}
}

func TestFlushBufferedDriverMatchesTraceAtMinimumPointCount(t *testing.T) {
	matcher := &matcherStub{}
	sink := &matchResultSinkStub{}
	match := &Match{
		matcher: matcher,
		tracesByDriver: map[string]driverTrace{
			"driver-1": {points: make([]CanonicalEvent, minimumMapMatchingPointCount)},
		},
		driverAnchors: make(map[string]driverAnchor),
		metrics:       NewPerformanceMetrics(),
		resultSink:    sink,
	}

	if err := match.flushTerminalDriver(context.Background(), "driver-1"); err != nil {
		t.Fatalf("flushTerminalDriver returned error: %v", err)
	}
	if len(matcher.traces) != 1 || len(matcher.traces[0].Points) != minimumMapMatchingPointCount {
		t.Fatalf("matcher traces = %+v", matcher.traces)
	}
	if len(sink.matched) != 1 || len(sink.dropped) != 0 {
		t.Fatalf("matched=%d dropped=%d, want matched=1 dropped=0", len(sink.matched), len(sink.dropped))
	}
}

func TestStationaryTraceKeepsPreviousTraversalAcrossWindows(t *testing.T) {
	anchorTraversal := int64(100)
	wrongTraversal := int64(200)
	seed := &driverAnchor{
		Latitude: 21.0281273, Longitude: 105.8435083,
		GraphVersion: "graph-v1", TraversalKey: &anchorTraversal,
		TrafficEligible: true, RoadClass: "secondary", RoadClassLink: true,
	}

	firstTrace, firstObservations := stationaryTraceMatchedToWrongTraversal(t, wrongTraversal)
	anchor := ApplyStationaryCarryForward(firstTrace, firstObservations, 12, seed)
	assertTraversalForAll(t, firstObservations, anchorTraversal)
	assertRoadClassForAll(t, firstObservations, "secondary", true)
	if anchor == nil || anchor.TraversalKey == nil || *anchor.TraversalKey != anchorTraversal {
		t.Fatalf("anchor after first stationary trace = %+v, want traversal %d", anchor, anchorTraversal)
	}

	secondWrongTraversal := int64(300)
	secondTrace, secondObservations := stationaryTraceMatchedToWrongTraversal(t, secondWrongTraversal)
	anchor = ApplyStationaryCarryForward(secondTrace, secondObservations, 12, anchor)
	assertTraversalForAll(t, secondObservations, anchorTraversal)
	assertRoadClassForAll(t, secondObservations, "secondary", true)
	if anchor == nil || anchor.TraversalKey == nil || *anchor.TraversalKey != anchorTraversal {
		t.Fatalf("anchor after second stationary trace = %+v, want traversal %d", anchor, anchorTraversal)
	}
}

func assertRoadClassForAll(t *testing.T, observations []MatchedObservation, roadClass string, roadClassLink bool) {
	t.Helper()
	for index, observation := range observations {
		if observation.RoadClass != roadClass || observation.RoadClassLink != roadClassLink {
			t.Fatalf("observation %d road class = %q link=%t, want %q link=%t", index, observation.RoadClass, observation.RoadClassLink, roadClass, roadClassLink)
		}
	}
}

func TestMovingTraceCanReplacePreviousTraversal(t *testing.T) {
	anchorTraversal := int64(100)
	newTraversal := int64(200)
	seed := &driverAnchor{
		Latitude: 21.0281273, Longitude: 105.8435083,
		GraphVersion: "graph-v1", TraversalKey: &anchorTraversal,
		TrafficEligible: true,
	}
	trace, observations := stationaryTraceMatchedToWrongTraversal(t, newTraversal)
	for index := 1; index < len(trace.Points); index++ {
		trace.Points[index].Speed = float64Pointer(2)
	}

	anchor := ApplyStationaryCarryForward(trace, observations, 12, seed)
	assertTraversalForAll(t, observations, newTraversal)
	if anchor == nil || anchor.TraversalKey == nil || *anchor.TraversalKey != newTraversal {
		t.Fatalf("moving anchor = %+v, want traversal %d", anchor, newTraversal)
	}
}

func stationaryTraceMatchedToWrongTraversal(t *testing.T, traversalKey int64) (Trace, []MatchedObservation) {
	t.Helper()
	startedAt := time.Date(2026, 8, 10, 0, 0, 0, 0, time.UTC)
	points := make([]CanonicalEvent, 8)
	points[0] = CanonicalEvent{
		Latitude: 21.0281273, Longitude: 105.8435083,
		RecordedAt: startedAt,
	}
	observations := make([]MatchedObservation, 0, 7)
	for index := 1; index < len(points); index++ {
		points[index] = CanonicalEvent{
			Latitude: 21.0281053, Longitude: 105.8435730,
			Speed: float64Pointer(0), RecordedAt: startedAt.Add(time.Duration(index) * 5 * time.Second),
		}
		key := traversalKey
		observations = append(observations, MatchedObservation{
			GraphVersion: "graph-v1", PointIndex: index, Matched: true,
			TrafficEligible: true, TraversalKey: &key,
		})
	}
	return Trace{DriverID: "driver-1", Points: points, OverlapPoints: 1}, observations
}

func assertTraversalForAll(t *testing.T, observations []MatchedObservation, want int64) {
	t.Helper()
	for index, observation := range observations {
		if !observation.Matched || observation.TraversalKey == nil || *observation.TraversalKey != want {
			t.Fatalf("observation %d = %+v, want matched traversal %d", index, observation, want)
		}
	}
}
