package location

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

type TripGatePhase string

const (
	TripGateOnline       TripGatePhase = "ONLINE"
	TripGatePendingStart TripGatePhase = "PENDING_START"
	TripGateActive       TripGatePhase = "ACTIVE"

	tripGateMovingSpeedMPS   = 2.0
	tripGateStationaryMPS    = 1.0
	tripGateMovementDistance = 10.0
	tripGateStartMaxWait     = 30 * time.Second
	tripGateStopMaxWait      = 60 * time.Second
)

type DriverTripGateState struct {
	DriverID        string        `json:"driver_id"`
	GateState       TripGatePhase `json:"gate_state"`
	InputStatus     string        `json:"input_status"`
	TripID          string        `json:"trip_id,omitempty"`
	StateChangedAt  time.Time     `json:"state_changed_at"`
	TripStartedAt   *time.Time    `json:"trip_started_at,omitempty"`
	MovementStarted *time.Time    `json:"movement_confirmed_at,omitempty"`
	SourceTopic     string        `json:"source_topic"`
	SourcePartition int32         `json:"source_partition"`
	SourceOffset    int64         `json:"source_offset"`
}

type tripGateRuntime struct {
	state        DriverTripGateState
	pendingStart []CanonicalEvent
	pendingStop  []CanonicalEvent
	movingStreak int
	stopReleased bool
	restored     bool
}

type TripGateAction struct {
	Events       []CanonicalEvent
	Resolved     []CanonicalEvent
	CloseTrace   bool
	TouchTrace   bool
	StateChanged *DriverTripGateState
}

type TripGateStore struct {
	mu      sync.Mutex
	drivers map[string]*tripGateRuntime
}

func NewTripGateStore() *TripGateStore {
	return &TripGateStore{drivers: make(map[string]*tripGateRuntime)}
}

func RestoreTripGateStore(ctx context.Context, brokers []string, topic string) (*TripGateStore, error) {
	store := NewTripGateStore()
	if strings.TrimSpace(topic) == "" {
		return store, nil
	}
	client, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
	)
	if err != nil {
		return nil, fmt.Errorf("create trip gate restore consumer: %w", err)
	}
	defer client.Close()

	restoreCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	partitionCount, err := tripGatePartitionCount(restoreCtx, client, topic)
	if err != nil {
		return nil, err
	}
	endOffsets, err := tripGateEndOffsets(restoreCtx, client, topic, partitionCount)
	if err != nil {
		return nil, err
	}
	seenPartitions := completedEmptyTripGatePartitions(endOffsets)
	if len(seenPartitions) == partitionCount {
		return store, nil
	}
	assignments := map[string]map[int32]kgo.Offset{topic: {}}
	for partition, endOffset := range endOffsets {
		if endOffset > 0 {
			assignments[topic][partition] = kgo.NewOffset().AtStart()
		}
	}
	client.AddConsumePartitions(assignments)
	for len(seenPartitions) < partitionCount {
		pollCtx, cancelPoll := context.WithTimeout(restoreCtx, 250*time.Millisecond)
		fetches := client.PollFetches(pollCtx)
		cancelPoll()
		if err := fetches.Err(); err != nil && !errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("restore trip gate state: %w", err)
		}
		records := fetches.Records()
		if len(records) == 0 {
			if restoreCtx.Err() != nil {
				return nil, fmt.Errorf("restore trip gate state: %w", restoreCtx.Err())
			}
			continue
		}
		for _, record := range records {
			if len(record.Value) == 0 {
				if record.Offset+1 >= endOffsets[record.Partition] {
					seenPartitions[record.Partition] = struct{}{}
				}
				continue
			}
			var state DriverTripGateState
			if err := json.Unmarshal(record.Value, &state); err != nil {
				return nil, fmt.Errorf("decode trip gate state at offset %d: %w", record.Offset, err)
			}
			store.restore(state)
			if record.Offset+1 >= endOffsets[record.Partition] {
				seenPartitions[record.Partition] = struct{}{}
			}
		}
	}
	return store, nil
}

func tripGatePartitionCount(ctx context.Context, client *kgo.Client, topic string) (int, error) {
	request := kmsg.NewPtrMetadataRequest()
	topicName := topic
	request.Topics = []kmsg.MetadataRequestTopic{{Topic: &topicName}}
	response, err := request.RequestWith(ctx, client)
	if err != nil {
		return 0, fmt.Errorf("load trip gate topic metadata: %w", err)
	}
	for _, metadata := range response.Topics {
		if metadata.Topic == nil || *metadata.Topic != topic {
			continue
		}
		if metadata.ErrorCode != 0 {
			return 0, fmt.Errorf("load trip gate topic metadata: Kafka error code %d", metadata.ErrorCode)
		}
		if len(metadata.Partitions) == 0 {
			return 0, fmt.Errorf("trip gate topic %s has no partitions", topic)
		}
		return len(metadata.Partitions), nil
	}
	return 0, fmt.Errorf("trip gate topic %s was not returned by Kafka metadata", topic)
}

func tripGateEndOffsets(ctx context.Context, client *kgo.Client, topic string, partitionCount int) (map[int32]int64, error) {
	request := kmsg.NewPtrListOffsetsRequest()
	requestTopic := kmsg.NewListOffsetsRequestTopic()
	requestTopic.Topic = topic
	requestTopic.Partitions = make([]kmsg.ListOffsetsRequestTopicPartition, 0, partitionCount)
	for partition := range partitionCount {
		requestPartition := kmsg.NewListOffsetsRequestTopicPartition()
		requestPartition.Partition = int32(partition)
		requestPartition.Timestamp = -1
		requestTopic.Partitions = append(requestTopic.Partitions, requestPartition)
	}
	request.Topics = []kmsg.ListOffsetsRequestTopic{requestTopic}
	response, err := request.RequestWith(ctx, client)
	if err != nil {
		return nil, fmt.Errorf("load trip gate end offsets: %w", err)
	}
	endOffsets := make(map[int32]int64, partitionCount)
	for _, responseTopic := range response.Topics {
		if responseTopic.Topic != topic {
			continue
		}
		for _, partition := range responseTopic.Partitions {
			if partition.ErrorCode != 0 {
				return nil, fmt.Errorf(
					"load trip gate end offset for partition %d: Kafka error code %d",
					partition.Partition, partition.ErrorCode,
				)
			}
			if partition.Offset < 0 {
				return nil, fmt.Errorf("load trip gate end offset for partition %d: invalid offset %d", partition.Partition, partition.Offset)
			}
			endOffsets[partition.Partition] = partition.Offset
		}
	}
	if len(endOffsets) != partitionCount {
		return nil, fmt.Errorf("load trip gate end offsets: got %d partitions, want %d", len(endOffsets), partitionCount)
	}
	return endOffsets, nil
}

func completedEmptyTripGatePartitions(endOffsets map[int32]int64) map[int32]struct{} {
	completed := make(map[int32]struct{}, len(endOffsets))
	for partition, endOffset := range endOffsets {
		if endOffset == 0 {
			completed[partition] = struct{}{}
		}
	}
	return completed
}

func (store *TripGateStore) PrepareReplay(driverID string, record *kgo.Record) {
	store.mu.Lock()
	defer store.mu.Unlock()
	runtime := store.drivers[driverID]
	if runtime == nil || !runtime.restored {
		return
	}
	state := runtime.state
	if state.SourceTopic == record.Topic && state.SourcePartition == record.Partition &&
		record.Offset <= state.SourceOffset {
		delete(store.drivers, driverID)
		return
	}
	runtime.restored = false
}

func (store *TripGateStore) Handle(event CanonicalEvent, record *kgo.Record) TripGateAction {
	store.mu.Lock()
	defer store.mu.Unlock()

	runtime := store.drivers[event.DriverID]
	status := strings.ToUpper(strings.TrimSpace(event.Status))
	if status == "ONLINE" {
		return store.handleOnline(runtime, event, record)
	}
	if status != "IN TRIP" {
		return TripGateAction{Resolved: []CanonicalEvent{event}}
	}
	if runtime == nil || runtime.state.GateState == TripGateOnline {
		runtime = &tripGateRuntime{}
		startedAt := event.RecordedAt
		runtime.state = gateState(event, record, TripGatePendingStart, &startedAt, nil)
		runtime.pendingStart = append(runtime.pendingStart, event)
		runtime.movingStreak = movingStreak(0, event)
		store.drivers[event.DriverID] = runtime
		state := runtime.state
		return TripGateAction{StateChanged: &state}
	}

	switch runtime.state.GateState {
	case TripGatePendingStart:
		runtime.pendingStart = append(runtime.pendingStart, event)
		runtime.movingStreak = movingStreak(runtime.movingStreak, event)
		if !tripStartConfirmed(runtime) {
			return TripGateAction{}
		}
		startedAt := runtime.state.TripStartedAt
		movementAt := event.RecordedAt
		runtime.state = gateState(event, record, TripGateActive, startedAt, &movementAt)
		events := activeStartEvents(runtime.pendingStart)
		resolvedCount := len(runtime.pendingStart) - len(events)
		resolved := append([]CanonicalEvent(nil), runtime.pendingStart[:resolvedCount]...)
		runtime.pendingStart = nil
		runtime.movingStreak = 0
		state := runtime.state
		return TripGateAction{Events: events, Resolved: resolved, StateChanged: &state}
	case TripGateActive:
		if stationaryGatePoint(event) {
			if runtime.stopReleased {
				return TripGateAction{Events: []CanonicalEvent{event}}
			}
			if len(runtime.pendingStop) > 0 && haversineDistanceMeters(
				runtime.pendingStop[0].Latitude,
				runtime.pendingStop[0].Longitude,
				event.Latitude,
				event.Longitude,
			) >= tripGateMovementDistance {
				events := append([]CanonicalEvent(nil), runtime.pendingStop...)
				events = append(events, event)
				runtime.pendingStop = nil
				return TripGateAction{Events: events}
			}
			runtime.pendingStop = append(runtime.pendingStop, event)
			if event.RecordedAt.Sub(runtime.pendingStop[0].RecordedAt) < tripGateStopMaxWait {
				return TripGateAction{TouchTrace: true}
			}
			events := append([]CanonicalEvent(nil), runtime.pendingStop...)
			runtime.pendingStop = nil
			runtime.stopReleased = true
			return TripGateAction{Events: events}
		}
		events := make([]CanonicalEvent, 0, len(runtime.pendingStop)+1)
		events = append(events, runtime.pendingStop...)
		events = append(events, event)
		runtime.pendingStop = nil
		runtime.stopReleased = false
		return TripGateAction{Events: events}
	default:
		return TripGateAction{}
	}
}

func (store *TripGateStore) handleOnline(runtime *tripGateRuntime, event CanonicalEvent, record *kgo.Record) TripGateAction {
	closeTrace := runtime != nil && runtime.state.GateState == TripGateActive
	if runtime != nil && runtime.state.GateState == TripGateOnline {
		return TripGateAction{Resolved: []CanonicalEvent{event}}
	}
	resolved := []CanonicalEvent{event}
	if runtime != nil {
		resolved = append(resolved, runtime.pendingStart...)
		resolved = append(resolved, runtime.pendingStop...)
	}
	state := gateState(event, record, TripGateOnline, nil, nil)
	store.drivers[event.DriverID] = &tripGateRuntime{state: state}
	return TripGateAction{Resolved: resolved, CloseTrace: closeTrace, StateChanged: &state}
}

func (store *TripGateStore) restore(state DriverTripGateState) {
	store.mu.Lock()
	defer store.mu.Unlock()
	if state.DriverID == "" {
		return
	}
	store.drivers[state.DriverID] = &tripGateRuntime{state: state, restored: true}
}

func gateState(event CanonicalEvent, record *kgo.Record, phase TripGatePhase, tripStartedAt, movementAt *time.Time) DriverTripGateState {
	state := DriverTripGateState{
		DriverID: event.DriverID, GateState: phase, InputStatus: event.Status,
		StateChangedAt: event.RecordedAt, TripStartedAt: tripStartedAt, MovementStarted: movementAt,
	}
	if tripStartedAt != nil {
		state.TripID = event.DriverID + ":" + fmt.Sprint(tripStartedAt.UnixMilli())
	}
	if record != nil {
		state.SourceTopic = record.Topic
		state.SourcePartition = record.Partition
		state.SourceOffset = record.Offset
	}
	return state
}

func tripGateStateRecord(topic string, state DriverTripGateState) (*kgo.Record, error) {
	value, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	return &kgo.Record{Topic: topic, Key: []byte(state.DriverID), Value: value}, nil
}

func movingStreak(previous int, event CanonicalEvent) int {
	if event.Speed != nil && *event.Speed >= tripGateMovingSpeedMPS {
		return previous + 1
	}
	return 0
}

func tripStartConfirmed(runtime *tripGateRuntime) bool {
	if len(runtime.pendingStart) == 0 {
		return false
	}
	first := runtime.pendingStart[0]
	last := runtime.pendingStart[len(runtime.pendingStart)-1]
	return runtime.movingStreak >= 2 ||
		haversineDistanceMeters(first.Latitude, first.Longitude, last.Latitude, last.Longitude) >= tripGateMovementDistance ||
		last.RecordedAt.Sub(first.RecordedAt) >= tripGateStartMaxWait
}

func activeStartEvents(points []CanonicalEvent) []CanonicalEvent {
	for index, point := range points {
		if point.Speed != nil && *point.Speed >= tripGateMovingSpeedMPS {
			return append([]CanonicalEvent(nil), points[index:]...)
		}
	}
	first := points[0]
	for index := 1; index < len(points); index++ {
		point := points[index]
		if haversineDistanceMeters(first.Latitude, first.Longitude, point.Latitude, point.Longitude) >= tripGateMovementDistance {
			return append([]CanonicalEvent(nil), points[index:]...)
		}
	}
	return append([]CanonicalEvent(nil), points...)
}

func stationaryGatePoint(event CanonicalEvent) bool {
	return event.Speed != nil && *event.Speed <= tripGateStationaryMPS
}
