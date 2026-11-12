package stream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/gps"
	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/matching"
	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/trace"
	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/traffic"
)

type fakePublisher struct {
	messages []Message
}

func (publisher *fakePublisher) Publish(_ context.Context, messages ...Message) error {
	publisher.messages = append(publisher.messages, messages...)
	return nil
}

func (publisher *fakePublisher) topic(name string) []Message {
	var result []Message
	for _, message := range publisher.messages {
		if message.Topic == name {
			result = append(result, message)
		}
	}
	return result
}

func rawPayload(driverID string, second int) []byte {
	payload := map[string]any{
		"driver_id": driverID, "t_timestamp": fmt.Sprintf("00:%02d.0", second),
		"lat": 10.77, "lng": 106.70, "bearing": 90.0, "bearing_acc": 5.0,
		"horizontal_acc": 4.0, "speed": 8.0, "speed_acc": 0.5, "time_delta": 1.0,
		"vertical_acc": 3.0, "status": "IN TRIP", "vehicle_type": "bike",
		"time": "10/27/2026 8:00", "timestamp": 1793062800.0 + float64(second), "altitude": 5.0,
	}
	encoded, _ := json.Marshal(payload)
	return encoded
}

func newTestBuilder(t *testing.T, publisher *fakePublisher) *TraceBuilder {
	t.Helper()
	buffer, err := trace.NewBuffer(trace.BufferConfig{
		MaxPoints: 3, MinPoints: 2, OverlapPoints: 1, MaxDuration: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	builder, err := NewTraceBuilder(buffer, publisher, NewDeadLetter(publisher, "dead"), "traces")
	if err != nil {
		t.Fatal(err)
	}
	return builder
}

func TestTraceBuilderEmitsTraceWhenBufferIsFull(t *testing.T) {
	publisher := &fakePublisher{}
	builder := newTestBuilder(t, publisher)

	for second := 1; second <= 3; second++ {
		input := Input{Topic: "raw", Key: []byte("7"), Value: rawPayload("7", second)}
		if err := builder.Handle(context.Background(), input); err != nil {
			t.Fatal(err)
		}
	}

	traces := publisher.topic("traces")
	if len(traces) != 1 {
		t.Fatalf("got %d traces, want 1", len(traces))
	}
	if string(traces[0].Key) != "7" {
		t.Fatalf("trace key = %q, want driver id", traces[0].Key)
	}
	var emitted trace.Trace
	if err := json.Unmarshal(traces[0].Value, &emitted); err != nil {
		t.Fatal(err)
	}
	if len(emitted.Points) != 3 || emitted.CarriedPoints != 0 {
		t.Fatalf("points=%d carried=%d, want 3 and 0", len(emitted.Points), emitted.CarriedPoints)
	}
}

func TestTraceBuilderSendsBadInputToDeadLetter(t *testing.T) {
	publisher := &fakePublisher{}
	builder := newTestBuilder(t, publisher)

	bad := []Input{
		{Topic: "raw", Key: []byte("7"), Value: []byte("not json")},
		{Topic: "raw", Key: []byte("7"), Value: []byte(`{"driver_id":"7"}`)},
	}
	for _, input := range bad {
		if err := builder.Handle(context.Background(), input); err != nil {
			t.Fatal(err)
		}
	}
	if got := len(publisher.topic("dead")); got != len(bad) {
		t.Fatalf("got %d dead letters, want %d", got, len(bad))
	}
	if len(publisher.topic("traces")) != 0 {
		t.Fatal("bad input must not produce traces")
	}
}

type scriptedStrategy struct {
	failures int
	calls    int
}

func (strategy *scriptedStrategy) Match(
	_ context.Context,
	input trace.Trace,
) ([]matching.MatchedObservation, error) {
	strategy.calls++
	if strategy.calls <= strategy.failures {
		return nil, errors.New("graphhopper unavailable")
	}
	observations := make([]matching.MatchedObservation, len(input.Points))
	for index, point := range input.Points {
		observations[index] = matching.MatchedObservation{
			DriverID: point.DriverID, PointIndex: index, RecordedAt: point.RecordedAt,
		}
	}
	return observations, nil
}

func traceInput(t *testing.T, carried int) Input {
	t.Helper()
	var points []gps.CanonicalEvent
	for index := 0; index < 4; index++ {
		points = append(points, gps.CanonicalEvent{
			DriverID:   "7",
			RecordedAt: time.Unix(1793062800+int64(index), 0).UTC(),
		})
	}
	encoded, err := json.Marshal(trace.Trace{DriverID: "7", Points: points, CarriedPoints: carried})
	if err != nil {
		t.Fatal(err)
	}
	return Input{Topic: "traces", Key: []byte("7"), Value: encoded}
}

func newTestMatcher(t *testing.T, strategy matching.Strategy, publisher *fakePublisher) *Matcher {
	t.Helper()
	matcher, err := NewMatcher(strategy, publisher, NewDeadLetter(publisher, "dead"), "matched", 3)
	if err != nil {
		t.Fatal(err)
	}
	matcher.sleep = func(context.Context, time.Duration) error { return nil }
	return matcher
}

func TestMatcherPublishesOnlyFreshObservations(t *testing.T) {
	publisher := &fakePublisher{}
	matcher := newTestMatcher(t, &scriptedStrategy{}, publisher)

	if err := matcher.Handle(context.Background(), traceInput(t, 2)); err != nil {
		t.Fatal(err)
	}
	matched := publisher.topic("matched")
	if len(matched) != 2 {
		t.Fatalf("got %d matched messages, want the 2 non-overlap points", len(matched))
	}
}

func TestMatcherRetriesThenSucceeds(t *testing.T) {
	publisher := &fakePublisher{}
	strategy := &scriptedStrategy{failures: 2}
	matcher := newTestMatcher(t, strategy, publisher)

	if err := matcher.Handle(context.Background(), traceInput(t, 0)); err != nil {
		t.Fatal(err)
	}
	if strategy.calls != 3 || len(publisher.topic("matched")) != 4 || len(publisher.topic("dead")) != 0 {
		t.Fatalf("calls=%d matched=%d dead=%d", strategy.calls, len(publisher.topic("matched")), len(publisher.topic("dead")))
	}
}

func TestMatcherSendsToDeadLetterAfterMaxAttempts(t *testing.T) {
	publisher := &fakePublisher{}
	strategy := &scriptedStrategy{failures: 99}
	matcher := newTestMatcher(t, strategy, publisher)

	if err := matcher.Handle(context.Background(), traceInput(t, 0)); err != nil {
		t.Fatal(err)
	}
	if strategy.calls != 3 || len(publisher.topic("dead")) != 1 || len(publisher.topic("matched")) != 0 {
		t.Fatalf("calls=%d dead=%d matched=%d", strategy.calls, len(publisher.topic("dead")), len(publisher.topic("matched")))
	}
}

func TestStateStoreKeepsNewestWindowAndSortsByScore(t *testing.T) {
	store := NewStateStore()
	base := time.Unix(1793062800, 0).UTC()
	store.Update(
		traffic.CongestionState{GraphVersion: "g", TraversalKey: 1, VehicleType: "car", WindowStart: base, CongestionScore: 0.2, Level: traffic.LevelSlow},
		traffic.CongestionState{GraphVersion: "g", TraversalKey: 2, VehicleType: "car", WindowStart: base, CongestionScore: 0.9, Level: traffic.LevelCongested},
	)
	store.Update(traffic.CongestionState{GraphVersion: "g", TraversalKey: 1, VehicleType: "car", WindowStart: base.Add(-time.Minute), CongestionScore: 0.99})

	all := store.Snapshot("")
	if len(all) != 2 || all[0].TraversalKey != 2 || all[1].CongestionScore != 0.2 {
		t.Fatalf("unexpected snapshot: %+v", all)
	}
	if got := store.Snapshot(traffic.LevelCongested); len(got) != 1 || got[0].TraversalKey != 2 {
		t.Fatalf("unexpected filtered snapshot: %+v", got)
	}
}
