package location

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

func TestTripGateConfirmsStartAfterTwoMovingPoints(t *testing.T) {
	store := NewTripGateStore()
	startedAt := time.Unix(1_000, 0).UTC()

	first := store.Handle(gateEvent("driver-1", "IN TRIP", startedAt, 0, 21, 105), gateRecord("driver-1", 0))
	if first.StateChanged == nil || first.StateChanged.GateState != TripGatePendingStart || len(first.Events) != 0 {
		t.Fatalf("first action=%+v, want PENDING_START without matching events", first)
	}
	second := store.Handle(gateEvent("driver-1", "IN TRIP", startedAt.Add(5*time.Second), 2, 21, 105), gateRecord("driver-1", 1))
	if second.StateChanged != nil || len(second.Events) != 0 {
		t.Fatalf("second action=%+v, want pending moving confirmation", second)
	}
	third := store.Handle(gateEvent("driver-1", "IN TRIP", startedAt.Add(10*time.Second), 3, 21, 105.00001), gateRecord("driver-1", 2))
	if third.StateChanged == nil || third.StateChanged.GateState != TripGateActive || len(third.Events) != 2 {
		t.Fatalf("third action=%+v, want ACTIVE with two moving events", third)
	}
}

func TestTripGateDropsPendingStopWhenDriverReturnsOnline(t *testing.T) {
	store, startedAt := activeGateStore(t)
	stop := store.Handle(gateEvent("driver-1", "IN TRIP", startedAt.Add(15*time.Second), 0, 21, 105.00002), gateRecord("driver-1", 3))
	if !stop.TouchTrace || len(stop.Events) != 0 {
		t.Fatalf("stop action=%+v, want an unresolved stop", stop)
	}
	online := store.Handle(gateEvent("driver-1", "ONLINE", startedAt.Add(20*time.Second), 0, 21, 105.00002), gateRecord("driver-1", 4))
	if !online.CloseTrace || online.StateChanged == nil || online.StateChanged.GateState != TripGateOnline ||
		len(online.Events) != 0 || len(online.Resolved) != 2 {
		t.Fatalf("online action=%+v, want trace close without pending stop points", online)
	}
}

func TestTripGateReleasesPendingStopWhenDriverMovesAgain(t *testing.T) {
	store, startedAt := activeGateStore(t)
	store.Handle(gateEvent("driver-1", "IN TRIP", startedAt.Add(15*time.Second), 0, 21, 105.00002), gateRecord("driver-1", 3))
	store.Handle(gateEvent("driver-1", "IN TRIP", startedAt.Add(20*time.Second), 0.5, 21, 105.00002), gateRecord("driver-1", 4))
	resumed := store.Handle(gateEvent("driver-1", "IN TRIP", startedAt.Add(25*time.Second), 4, 21, 105.00003), gateRecord("driver-1", 5))
	if len(resumed.Events) != 3 || resumed.Events[0].Speed == nil || *resumed.Events[0].Speed != 0 {
		t.Fatalf("resumed action=%+v, want two stop points followed by movement", resumed)
	}
}

func TestTripGateKeepsSlowCrawlingVehicleInTheActiveTrace(t *testing.T) {
	store, startedAt := activeGateStore(t)
	store.Handle(gateEvent("driver-1", "IN TRIP", startedAt.Add(15*time.Second), 0.6, 21, 105.00002), gateRecord("driver-1", 3))
	store.Handle(gateEvent("driver-1", "IN TRIP", startedAt.Add(20*time.Second), 0.6, 21, 105.00008), gateRecord("driver-1", 4))
	crawling := store.Handle(gateEvent("driver-1", "IN TRIP", startedAt.Add(25*time.Second), 0.6, 21, 105.00014), gateRecord("driver-1", 5))
	if len(crawling.Events) != 3 || crawling.TouchTrace {
		t.Fatalf("crawling action=%+v, want three low-speed points released by positional movement", crawling)
	}
}

func TestTripGateActivatesStationaryTripAfterThirtySeconds(t *testing.T) {
	store := NewTripGateStore()
	startedAt := time.Unix(2_000, 0).UTC()
	var action TripGateAction
	for index := range 7 {
		action = store.Handle(
			gateEvent("driver-1", "IN TRIP", startedAt.Add(time.Duration(index)*5*time.Second), 0, 21, 105),
			gateRecord("driver-1", int64(index)),
		)
	}
	if action.StateChanged == nil || action.StateChanged.GateState != TripGateActive || len(action.Events) != 7 {
		t.Fatalf("action=%+v, want stationary trip activated with seven buffered points", action)
	}
}

func TestTripGateRebuildsRestoredStateWhenRawReplayOverlapsCheckpoint(t *testing.T) {
	store := NewTripGateStore()
	store.restore(DriverTripGateState{
		DriverID: "driver-1", GateState: TripGateActive,
		SourceTopic: "gps.raw.v2", SourcePartition: 3, SourceOffset: 42,
	})
	replayed := &kgo.Record{Topic: "gps.raw.v2", Partition: 3, Offset: 42, Key: []byte("driver-1")}
	store.PrepareReplay("driver-1", replayed)
	action := store.Handle(gateEvent("driver-1", "IN TRIP", time.Unix(1_000, 0).UTC(), 3, 21, 105), replayed)
	if action.StateChanged == nil || action.StateChanged.GateState != TripGatePendingStart {
		t.Fatalf("replayed action=%+v, want state rebuilt from PENDING_START", action)
	}
}

func TestTripGateKeepsRestoredStateWhenRawContinuesAfterCheckpoint(t *testing.T) {
	store := NewTripGateStore()
	store.restore(DriverTripGateState{
		DriverID: "driver-1", GateState: TripGateActive,
		SourceTopic: "gps.raw.v2", SourcePartition: 3, SourceOffset: 42,
	})
	next := &kgo.Record{Topic: "gps.raw.v2", Partition: 3, Offset: 43, Key: []byte("driver-1")}
	store.PrepareReplay("driver-1", next)
	action := store.Handle(gateEvent("driver-1", "IN TRIP", time.Unix(1_005, 0).UTC(), 3, 21, 105), next)
	if len(action.Events) != 1 || action.StateChanged != nil {
		t.Fatalf("continued action=%+v, want restored ACTIVE state", action)
	}
}

func TestTripGateRestoreTreatsZeroEndOffsetPartitionsAsComplete(t *testing.T) {
	completed := completedEmptyTripGatePartitions(map[int32]int64{
		0: 0,
		1: 12,
		2: 0,
	})
	if len(completed) != 2 {
		t.Fatalf("completed=%v, want two empty partitions", completed)
	}
	if _, ok := completed[0]; !ok {
		t.Fatal("partition 0 with end offset 0 was not completed")
	}
	if _, ok := completed[2]; !ok {
		t.Fatal("partition 2 with end offset 0 was not completed")
	}
	if _, ok := completed[1]; ok {
		t.Fatal("non-empty partition 1 was completed before restore")
	}
}

func TestMatchGateKeepsThirtySecondFlushAndClosesOnOnline(t *testing.T) {
	matcher := &matcherStub{}
	match := &Match{
		matcher: matcher, gateStore: NewTripGateStore(),
		traceFlushInterval: 30 * time.Second, traceLookaheadCount: 2, traceMaxPointGap: 20 * time.Second,
		tracesByDriver: make(map[string]driverTrace), driverAnchors: make(map[string]driverAnchor),
		retryInitialBackoff: time.Millisecond, retryMaxBackoff: time.Millisecond,
		metrics: NewPerformanceMetrics(),
	}
	startedAt := time.Unix(3_000, 0).UTC()
	for index := range 7 {
		event := gateEvent("driver-1", "IN TRIP", startedAt.Add(time.Duration(index)*5*time.Second), 3, 21, 105+float64(index)*0.00001)
		if err := processGateMatchEvent(t, match, event, int64(index)); err != nil {
			t.Fatal(err)
		}
	}
	if len(matcher.traces) != 1 || len(matcher.traces[0].Points) != 7 {
		t.Fatalf("matcher traces=%+v, want one seven-point trace", matcher.traces)
	}
	if err := processGateMatchEvent(t, match, gateEvent("driver-1", "ONLINE", startedAt.Add(35*time.Second), 0, 21, 105.00006), 7); err != nil {
		t.Fatal(err)
	}
	if _, ok := match.tracesByDriver["driver-1"]; ok {
		t.Fatal("driver trace survived ONLINE transition")
	}
	if _, ok := match.driverAnchors["driver-1"]; ok {
		t.Fatal("driver anchor survived ONLINE transition")
	}
}

func activeGateStore(t *testing.T) (*TripGateStore, time.Time) {
	t.Helper()
	store := NewTripGateStore()
	startedAt := time.Unix(1_000, 0).UTC()
	store.Handle(gateEvent("driver-1", "IN TRIP", startedAt, 2, 21, 105), gateRecord("driver-1", 0))
	action := store.Handle(gateEvent("driver-1", "IN TRIP", startedAt.Add(5*time.Second), 3, 21, 105.00001), gateRecord("driver-1", 1))
	if action.StateChanged == nil || action.StateChanged.GateState != TripGateActive {
		t.Fatalf("failed to activate gate: %+v", action)
	}
	return store, startedAt
}

func gateEvent(driverID, status string, recordedAt time.Time, speed, latitude, longitude float64) CanonicalEvent {
	return CanonicalEvent{
		DriverID: driverID, Status: status, RecordedAt: recordedAt,
		Latitude: latitude, Longitude: longitude, Speed: float64Pointer(speed),
	}
}

func gateRecord(driverID string, offset int64) *kgo.Record {
	return &kgo.Record{Topic: "gps.raw.v2", Partition: 0, Offset: offset, Key: []byte(driverID)}
}

func processGateMatchEvent(t *testing.T, match *Match, event CanonicalEvent, offset int64) error {
	t.Helper()
	value, err := json.Marshal(event)
	if err != nil {
		return err
	}
	return match.processRecord(context.Background(), &kgo.Record{
		Topic: "gps.raw.v2", Partition: 0, Offset: offset, Key: []byte(event.DriverID), Value: value,
	})
}
