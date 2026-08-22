package location

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/bits"
	"strconv"
	"strings"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

type TileStore interface {
	Do(...string) (string, error)
}

type CongestionConfig struct {
	Brokers        []string
	MatchedTopic   string
	ConsumerGroup  string
	Collections    []string
	Window         time.Duration
	UpdateInterval time.Duration
	PollSize       int
}

type congestionKey struct {
	graphVersion string
	traversalKey int64
}

type congestionBucket struct {
	vehicles map[string]*vehicleCongestionBucket
}

type vehicleCongestionBucket struct {
	windows        map[int64]*congestionWindowAccumulator
	referenceSpeed float64
}

type congestionWindowAccumulator struct {
	startedAtUnix        int64
	weightedRatioSum     float64
	totalWeight          float64
	drivers              congestionDistinctDrivers
	seen                 congestionObservationBloom
	sampleCount          int
	lateEventCount       int
	source               congestionTopicPartition
	firstSourceOffset    int64
	hasFirstSourceOffset bool
}

type congestionDistinctDrivers struct {
	registers   [congestionDistinctDriverRegisters]uint8
	smallHashes [congestionExactDriverCapacity]uint64
	smallCount  uint8
	overflow    bool
}

type congestionObservationBloom struct {
	words [congestionObservationBloomWords]uint64
}

type vehicleCongestionResult struct {
	currentSpeed   float64
	referenceSpeed float64
	ratio          float64
	score          float64
	status         string
	driverCount    int
	sampleCount    int
	lateEventCount int
}

type congestionResult struct {
	vehicles map[string]vehicleCongestionResult
}

type congestionStatusState struct {
	publishedStatus string
	lastSupportedAt time.Time
	fallbackSteps   int
	dataSufficient  bool
}

type congestionDisplayState struct {
	vehicles map[string]*congestionStatusState
}

type congestionTopicPartition struct {
	topic     string
	partition int32
}

type congestionFlushRequest struct {
	result chan error
}

type congestionOffsetCommitPlan struct {
	key        congestionTopicPartition
	safeOffset int64
	count      int
}

const (
	congestionRoadClassLinkFactor     = 0.85
	congestionMinimumDriverCount      = 5
	congestionFreeRatio               = 0.7
	congestionModerateRatio           = 0.5
	congestionSlowRatio               = 0.2
	congestionRatioTolerance          = 1e-9
	congestionFallbackInitialDelay    = 6 * time.Minute
	congestionFallbackStepInterval    = 3 * time.Minute
	congestionFallbackCheckInterval   = time.Minute
	congestionControlPollInterval     = time.Second
	congestionGracePeriod             = 90 * time.Second
	congestionWindowDuration          = 5 * time.Minute
	congestionDistinctDriverRegisters = 256
	congestionExactDriverCapacity     = 20
	congestionObservationBloomWords   = 128
	congestionObservationBloomHashes  = 4
)

type congestionColdStartSpeed struct {
	carKMH  float64
	bikeKMH float64
}

var congestionColdStartSpeeds = map[string]congestionColdStartSpeed{
	"motorway":  {carKMH: 80},
	"trunk":     {carKMH: 65, bikeKMH: 50},
	"primary":   {carKMH: 50, bikeKMH: 40},
	"secondary": {carKMH: 40, bikeKMH: 35},
	"tertiary":  {carKMH: 35, bikeKMH: 30},
}

type Congestion struct {
	client                   *kgo.Client
	store                    TileStore
	collections              []string
	window                   time.Duration
	updateInterval           time.Duration
	pollSize                 int
	buckets                  map[congestionKey]*congestionBucket
	displayStates            map[congestionKey]*congestionDisplayState
	pending                  map[congestionTopicPartition]*kgo.Record
	pendingFirst             map[congestionTopicPartition]int64
	pendingCount             int
	lastFinalizedWindowStart int64
	metrics                  *PerformanceMetrics
	now                      func() time.Time
	flushRequests            chan congestionFlushRequest
}

func NewCongestion(config CongestionConfig, store TileStore, metrics *PerformanceMetrics) (*Congestion, error) {
	if config.Window != congestionWindowDuration {
		return nil, fmt.Errorf("congestion window must be exactly %s", congestionWindowDuration)
	}
	if config.UpdateInterval != config.Window {
		return nil, fmt.Errorf("congestion update interval must equal the window")
	}
	client, err := kgo.NewClient(
		kgo.SeedBrokers(config.Brokers...),
		kgo.ConsumerGroup(config.ConsumerGroup),
		kgo.ConsumeTopics(config.MatchedTopic),
		kgo.DisableAutoCommit(),
	)
	if err != nil {
		return nil, err
	}
	return &Congestion{
		client:         client,
		store:          store,
		collections:    config.Collections,
		window:         config.Window,
		updateInterval: config.UpdateInterval,
		pollSize:       config.PollSize,
		buckets:        make(map[congestionKey]*congestionBucket),
		displayStates:  make(map[congestionKey]*congestionDisplayState),
		pending:        make(map[congestionTopicPartition]*kgo.Record),
		pendingFirst:   make(map[congestionTopicPartition]int64),
		metrics:        metrics,
		now:            time.Now,
		flushRequests:  make(chan congestionFlushRequest, 8),
	}, nil
}

func (congestion *Congestion) Run(ctx context.Context) error {
	nextUpdate := nextCongestionFinalization(congestion.currentTime(), congestion.effectiveWindow())
	nextFallbackCheck := congestion.currentTime().Add(congestionFallbackCheckInterval)
	for {
		nextDeadline := nextUpdate
		if nextFallbackCheck.Before(nextDeadline) {
			nextDeadline = nextFallbackCheck
		}
		controlDeadline := congestion.currentTime().Add(congestionControlPollInterval)
		if controlDeadline.Before(nextDeadline) {
			nextDeadline = controlDeadline
		}
		pollCtx, cancel := context.WithDeadline(ctx, nextDeadline)
		fetches := congestion.client.PollRecords(pollCtx, congestion.pollSize)
		cancel()

		if err := fetches.Err(); err != nil && ctx.Err() == nil && congestion.currentTime().Before(nextDeadline) {
			return err
		}
		for _, record := range fetches.Records() {
			if err := congestion.add(record); err != nil {
				return err
			}
			congestion.trackPending(record)
		}
		if ctx.Err() != nil {
			return nil
		}
		now := congestion.currentTime()
		flushedOnRequest, err := congestion.flushOnRequest(ctx)
		if err != nil {
			return err
		}
		if flushedOnRequest {
			now = congestion.currentTime()
			nextUpdate = nextCongestionFinalization(now, congestion.effectiveWindow())
		}
		if !now.Before(nextUpdate) {
			if err := congestion.flush(ctx); err != nil {
				return err
			}
			nextUpdate = nextCongestionFinalization(now, congestion.effectiveWindow())
		}
		if !now.Before(nextFallbackCheck) {
			if err := congestion.flushDueFallbacks(now); err != nil {
				return err
			}
			nextFallbackCheck = now.Add(congestionFallbackCheckInterval)
		}
	}
}

func (congestion *Congestion) FlushNow(ctx context.Context) error {
	request := congestionFlushRequest{result: make(chan error, 1)}
	select {
	case congestion.flushRequests <- request:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case err := <-request.result:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (congestion *Congestion) flushOnRequest(ctx context.Context) (bool, error) {
	select {
	case request := <-congestion.flushRequests:
		err := congestion.flush(ctx)
		request.result <- err
		return true, err
	default:
		return false, nil
	}
}

func (congestion *Congestion) Close() {
	congestion.client.Close()
}

func (congestion *Congestion) add(record *kgo.Record) error {
	var observation MatchedObservation
	if err := json.Unmarshal(record.Value, &observation); err != nil {
		if congestion.metrics != nil {
			congestion.metrics.congestionDecodeFailed.Add(1)
		}
		return fmt.Errorf("decode MatchedObservation: %w", err)
	}
	if congestion.metrics != nil {
		congestion.metrics.congestionConsumed.Add(1)
	}
	if !observation.Matched {
		if congestion.metrics != nil {
			congestion.metrics.congestionIgnoredUnmatched.Add(1)
		}
		return nil
	}
	if !observation.TrafficEligible {
		if congestion.metrics != nil {
			congestion.metrics.congestionIgnoredIneligible.Add(1)
		}
		return nil
	}
	if observation.Status != "IN TRIP" {
		if congestion.metrics != nil {
			congestion.metrics.congestionIgnoredStatus.Add(1)
		}
		return nil
	}
	if !observation.SpeedObservationCandidate {
		if congestion.metrics != nil {
			congestion.metrics.congestionIgnoredSpeed.Add(1)
		}
		return nil
	}
	if observation.Speed == nil || *observation.Speed < 0 || *observation.Speed > maxPlausibleSpeedMPS {
		if congestion.metrics != nil {
			congestion.metrics.congestionIgnoredSpeed.Add(1)
		}
		return nil
	}
	if observation.VehicleType != "car" && observation.VehicleType != "bike" {
		return nil
	}
	if observation.TraversalKey == nil {
		if congestion.metrics != nil {
			congestion.metrics.congestionIgnoredTraversalKey.Add(1)
		}
		return nil
	}
	if observation.RecordedAt.IsZero() {
		if congestion.metrics != nil {
			congestion.metrics.congestionIgnoredSpeed.Add(1)
		}
		return nil
	}
	referenceSpeed, ok := congestionColdStartReferenceSpeed(
		observation.VehicleType,
		observation.RoadClass,
		observation.RoadClassLink,
	)
	if !ok {
		if congestion.metrics != nil {
			congestion.metrics.congestionIgnoredReferenceSpeed.Add(1)
		}
		return nil
	}
	recordedAt := observation.RecordedAt
	windowDuration := congestion.effectiveWindow()
	windowStartedAt := recordedAt.Truncate(windowDuration)
	windowStartedAtUnix := windowStartedAt.Unix()
	if windowStartedAtUnix <= congestion.lastFinalizedWindowStart {
		return nil
	}
	if congestion.metrics != nil {
		congestion.metrics.congestionUsed.Add(1)
	}
	// Gom các observation cùng 1 đoạn đường theo key v
	key := congestionKey{observation.GraphVersion, *observation.TraversalKey}
	bucket := congestion.buckets[key]
	// Nếu chưa có thì tạo 1 bucket mới
	if bucket == nil {
		bucket = &congestionBucket{vehicles: make(map[string]*vehicleCongestionBucket)}
		congestion.buckets[key] = bucket
	}
	vehicleBucket := bucket.vehicles[observation.VehicleType]
	if vehicleBucket == nil {
		vehicleBucket = &vehicleCongestionBucket{
			windows:        make(map[int64]*congestionWindowAccumulator),
			referenceSpeed: referenceSpeed,
		}
		bucket.vehicles[observation.VehicleType] = vehicleBucket
	} else if math.Abs(vehicleBucket.referenceSpeed-referenceSpeed) > congestionRatioTolerance {
		return fmt.Errorf(
			"inconsistent reference speed for graph_version=%s traversal_key=%d vehicle_type=%s",
			observation.GraphVersion, *observation.TraversalKey, observation.VehicleType,
		)
	}
	accumulator := vehicleBucket.windows[windowStartedAtUnix]
	if accumulator == nil {
		accumulator = &congestionWindowAccumulator{startedAtUnix: windowStartedAtUnix}
		vehicleBucket.windows[windowStartedAtUnix] = accumulator
	}
	ratio := min(*observation.Speed/referenceSpeed, 1)
	observationHash := congestionMixHash(
		congestionStringHash(observation.DriverID) ^ uint64(recordedAt.UnixNano())*0x9e3779b97f4a7c15,
	)
	if accumulator.seen.SeenOrAdd(observationHash) {
		return nil
	}
	accumulator.drivers.Add(observation.DriverID)
	weight := congestionObservationTimeWeight(recordedAt, windowStartedAt, windowDuration)
	accumulator.weightedRatioSum += ratio * weight
	accumulator.totalWeight += weight
	accumulator.sampleCount++
	if !record.Timestamp.IsZero() && record.Timestamp.After(windowStartedAt.Add(windowDuration)) {
		accumulator.lateEventCount++
	}
	if !accumulator.hasFirstSourceOffset {
		accumulator.source = congestionTopicPartition{topic: record.Topic, partition: record.Partition}
		accumulator.firstSourceOffset = record.Offset
		accumulator.hasFirstSourceOffset = true
	} else if accumulator.source.topic != record.Topic || accumulator.source.partition != record.Partition {
		return fmt.Errorf(
			"congestion accumulator moved Kafka partition for graph_version=%s traversal_key=%d vehicle_type=%s window_id=%d",
			observation.GraphVersion, *observation.TraversalKey, observation.VehicleType, windowStartedAtUnix,
		)
	} else if record.Offset < accumulator.firstSourceOffset {
		accumulator.firstSourceOffset = record.Offset
	}
	return nil
}

// ghi dữ liệu collec tion vào tile38
func (congestion *Congestion) flush(ctx context.Context) error {
	startedAt := time.Now()
	updatedAtTime := congestion.currentTime()
	windowDuration := congestion.effectiveWindow()
	windowStart := latestFinalizableCongestionWindowStart(updatedAtTime, windowDuration)
	windowEnd := windowStart.Add(windowDuration)
	bucketCount := 0
	committedCount := 0
	flushSucceeded := false
	defer func() {
		if congestion.metrics == nil {
			return
		}
		congestion.metrics.congestionFlushes.Add(1)
		congestion.metrics.congestionFlushLatency.observe(time.Since(startedAt))
		if flushSucceeded {
			congestion.metrics.congestionBucketsFlushed.Add(uint64(bucketCount))
			congestion.metrics.congestionRecordsCommitted.Add(uint64(committedCount))
		} else {
			congestion.metrics.congestionFlushFailed.Add(1)
		}
	}()
	if windowStart.Unix() > congestion.lastFinalizedWindowStart {
		keys := make(map[congestionKey]struct{}, len(congestion.buckets)+len(congestion.displayStates))
		for key := range congestion.buckets {
			keys[key] = struct{}{}
		}
		for key := range congestion.displayStates {
			keys[key] = struct{}{}
		}
		for key := range keys {
			bucket := congestion.buckets[key]
			result := congestionResult{vehicles: make(map[string]vehicleCongestionResult)}
			if bucket != nil {
				result = calculateBucketCongestion(bucket, windowStart.Unix())
			}
			display := congestion.displayStates[key]
			if display == nil && len(result.vehicles) == 0 {
				continue
			}
			if display == nil {
				display = congestion.displayStateForKey(key)
			}
			bucketCount++
			updatedAt := strconv.FormatInt(updatedAtTime.UnixMilli(), 10)
			updated := false
			lateEventCount := 0
			for _, vehicleResult := range result.vehicles {
				lateEventCount += vehicleResult.lateEventCount
			}
			for _, collection := range congestion.collections {
				tileStartedAt := time.Now()
				arguments := []string{
					"FSET", collection, EdgeObjectID(key.graphVersion, key.traversalKey),
					"traffic_status", "0",
					"raw_traffic_status", "0",
					"candidate_traffic_status", "0",
					"candidate_count", "0",
					"status_confirmation_count", "0",
					"data_sufficient", "0",
					"last_sufficient_at", "0",
					"fallback_step", "0",
					"fallback_initial_delay_seconds", strconv.FormatInt(int64(congestionFallbackInitialDelay/time.Second), 10),
					"fallback_step_interval_seconds", strconv.FormatInt(int64(congestionFallbackStepInterval/time.Second), 10),
					"current_speed", "0",
					"reference_speed", "0",
					"ratio", "0",
					"score", "0",
					"sample_count", "0",
					"driver_count", "0",
					"minimum_driver_count", strconv.Itoa(congestionMinimumDriverCount),
					"window_seconds", strconv.FormatInt(int64(windowDuration/time.Second), 10),
					"update_interval_seconds", strconv.FormatInt(int64(congestion.updateInterval/time.Second), 10),
					"window_started_at", strconv.FormatInt(windowStart.UnixMilli(), 10),
					"window_ended_at", strconv.FormatInt(windowEnd.UnixMilli(), 10),
					"aggregation_method", "5m_event_time_weighted_ratio_average",
					"late_event_count", strconv.Itoa(lateEventCount),
					"updated_at", updatedAt,
					"status_updated_at", "0",
					"level", "0",
				}
				for _, vehicleType := range []string{"car", "bike"} {
					vehicleResult, ok := result.vehicles[vehicleType]
					if !ok || vehicleResult.driverCount < congestionMinimumDriverCount {
						vehicleState := display.vehicles[vehicleType]
						if vehicleState != nil {
							vehicleState.dataSufficient = false
							applyCongestionFallback(vehicleState, updatedAtTime)
							arguments = append(arguments,
								vehicleType+"_traffic_status", vehicleState.publishedStatus,
								vehicleType+"_driver_count", strconv.Itoa(vehicleResult.driverCount),
								vehicleType+"_sample_count", strconv.Itoa(vehicleResult.sampleCount),
								vehicleType+"_late_event_count", strconv.Itoa(vehicleResult.lateEventCount),
								vehicleType+"_data_sufficient", "0",
								vehicleType+"_fallback_step", strconv.Itoa(vehicleState.fallbackSteps),
								vehicleType+"_last_sufficient_at", strconv.FormatInt(vehicleState.lastSupportedAt.UnixMilli(), 10),
								vehicleType+"_status_updated_at", updatedAt,
							)
							continue
						}
						for _, field := range []string{
							"traffic_status", "current_speed", "reference_speed", "ratio", "score",
							"updated_at", "status_updated_at", "last_sufficient_at",
							"data_sufficient", "fallback_step", "raw_traffic_status",
						} {
							arguments = append(arguments, vehicleType+"_"+field, "0")
						}
						arguments = append(arguments,
							vehicleType+"_sample_count", strconv.Itoa(vehicleResult.sampleCount),
							vehicleType+"_driver_count", strconv.Itoa(vehicleResult.driverCount),
							vehicleType+"_late_event_count", strconv.Itoa(vehicleResult.lateEventCount),
						)
						continue
					}
					vehicleState := display.vehicles[vehicleType]
					if vehicleState == nil {
						vehicleState = &congestionStatusState{}
						display.vehicles[vehicleType] = vehicleState
					}
					publishCongestionStatus(vehicleState, vehicleResult.status, updatedAtTime)
					arguments = append(arguments,
						vehicleType+"_traffic_status", vehicleState.publishedStatus,
						vehicleType+"_raw_traffic_status", vehicleResult.status,
						vehicleType+"_current_speed", strconv.FormatFloat(vehicleResult.currentSpeed, 'f', -1, 64),
						vehicleType+"_reference_speed", strconv.FormatFloat(vehicleResult.referenceSpeed, 'f', -1, 64),
						vehicleType+"_ratio", strconv.FormatFloat(vehicleResult.ratio, 'f', -1, 64),
						vehicleType+"_score", strconv.FormatFloat(vehicleResult.score, 'f', -1, 64),
						vehicleType+"_sample_count", strconv.Itoa(vehicleResult.sampleCount),
						vehicleType+"_driver_count", strconv.Itoa(vehicleResult.driverCount),
						vehicleType+"_late_event_count", strconv.Itoa(vehicleResult.lateEventCount),
						vehicleType+"_updated_at", updatedAt,
						vehicleType+"_status_updated_at", updatedAt,
						vehicleType+"_data_sufficient", "1",
						vehicleType+"_fallback_step", "0",
						vehicleType+"_last_sufficient_at", updatedAt,
					)
				}
				_, err := congestion.store.Do(arguments...)
				if congestion.metrics != nil {
					congestion.metrics.congestionTile38Latency.observe(time.Since(tileStartedAt))
					if err != nil && !isTile38IDNotFound(err) {
						congestion.metrics.congestionTile38Failed.Add(1)
					} else if err == nil {
						congestion.metrics.congestionTile38Updates.Add(1)
					}
				}
				if err != nil {
					if isTile38IDNotFound(err) {
						continue
					}
					return fmt.Errorf("update Tile38: %w", err)
				}
				updated = true
			}
			if !updated && congestion.metrics != nil {
				congestion.metrics.congestionTile38MissingEdges.Add(1)
			}
			if len(display.vehicles) == 0 || congestion.displayStateIsFree(key) {
				delete(congestion.displayStates, key)
			}
		}
		congestion.lastFinalizedWindowStart = windowStart.Unix()
		congestion.removeFinalizedWindows(windowStart.Unix())
	}
	var err error
	committedCount, err = congestion.commitSafeOffsets(ctx)
	if err != nil {
		return err
	}
	flushSucceeded = true
	return nil
}

func (congestion *Congestion) trackPending(record *kgo.Record) {
	if congestion.pending == nil {
		congestion.pending = make(map[congestionTopicPartition]*kgo.Record)
	}
	if congestion.pendingFirst == nil {
		congestion.pendingFirst = make(map[congestionTopicPartition]int64)
	}
	key := congestionTopicPartition{topic: record.Topic, partition: record.Partition}
	first, hasFirst := congestion.pendingFirst[key]
	if !hasFirst || record.Offset < first {
		congestion.pendingFirst[key] = record.Offset
	}
	latest := congestion.pending[key]
	if latest == nil || record.Offset > latest.Offset {
		congestion.pending[key] = record
	}
	congestion.pendingCount++
}

func (congestion *Congestion) commitSafeOffsets(ctx context.Context) (int, error) {
	if len(congestion.pending) == 0 || congestion.client == nil {
		return 0, nil
	}
	activeFirst := make(map[congestionTopicPartition]int64)
	for _, bucket := range congestion.buckets {
		for _, vehicleBucket := range bucket.vehicles {
			for _, accumulator := range vehicleBucket.windows {
				if !accumulator.hasFirstSourceOffset {
					continue
				}
				first, ok := activeFirst[accumulator.source]
				if !ok || accumulator.firstSourceOffset < first {
					activeFirst[accumulator.source] = accumulator.firstSourceOffset
				}
			}
		}
	}
	plans := buildCongestionSafeCommitPlans(congestion.pending, congestion.pendingFirst, activeFirst)
	records := make([]*kgo.Record, 0, len(plans))
	for _, plan := range plans {
		records = append(records, &kgo.Record{
			Topic: plan.key.topic, Partition: plan.key.partition, Offset: plan.safeOffset, LeaderEpoch: -1,
		})
	}
	if len(records) == 0 {
		return 0, nil
	}
	if err := congestion.client.CommitRecords(ctx, records...); err != nil {
		return 0, err
	}
	committedCount := 0
	for _, plan := range plans {
		committedCount += plan.count
		latest := congestion.pending[plan.key]
		if latest == nil || plan.safeOffset >= latest.Offset {
			delete(congestion.pending, plan.key)
			delete(congestion.pendingFirst, plan.key)
			continue
		}
		congestion.pendingFirst[plan.key] = plan.safeOffset + 1
	}
	congestion.pendingCount = max(0, congestion.pendingCount-committedCount)
	return committedCount, nil
}

func buildCongestionSafeCommitPlans(
	pending map[congestionTopicPartition]*kgo.Record,
	pendingFirst map[congestionTopicPartition]int64,
	activeFirst map[congestionTopicPartition]int64,
) []congestionOffsetCommitPlan {
	plans := make([]congestionOffsetCommitPlan, 0, len(pending))
	for key, latest := range pending {
		first, ok := pendingFirst[key]
		if !ok {
			first = latest.Offset
		}
		safeOffset := latest.Offset
		if activeOffset, active := activeFirst[key]; active && activeOffset <= safeOffset {
			safeOffset = activeOffset - 1
		}
		if safeOffset < first {
			continue
		}
		count := int(safeOffset-first) + 1
		plans = append(plans, congestionOffsetCommitPlan{key: key, safeOffset: safeOffset, count: count})
	}
	return plans
}

func (congestion *Congestion) markInsufficient(key congestionKey, now time.Time) bool {
	display := congestion.displayStates[key]
	if display == nil || len(display.vehicles) == 0 {
		return false
	}
	for _, vehicleState := range display.vehicles {
		vehicleState.dataSufficient = false
	}
	congestion.applyFallbackForKey(key, now)
	return true
}

func (congestion *Congestion) applyFallbackForKey(key congestionKey, now time.Time) bool {
	display := congestion.displayStates[key]
	if display == nil || len(display.vehicles) == 0 {
		return false
	}
	changed := false
	for _, vehicleState := range display.vehicles {
		if !vehicleState.dataSufficient {
			changed = applyCongestionFallback(vehicleState, now) || changed
		}
	}
	return changed
}

func (congestion *Congestion) flushDueFallbacks(now time.Time) error {
	for key, display := range congestion.displayStates {
		if display == nil {
			continue
		}
		if !congestion.applyFallbackForKey(key, now) {
			continue
		}
		if err := congestion.writeFallbackState(key, now); err != nil {
			return err
		}
		if congestion.displayStateIsFree(key) {
			delete(congestion.displayStates, key)
		}
	}
	return nil
}

func (congestion *Congestion) writeFallbackState(key congestionKey, now time.Time) error {
	display := congestion.displayStates[key]
	if display == nil {
		return nil
	}
	updatedAt := strconv.FormatInt(now.UnixMilli(), 10)
	for _, collection := range congestion.collections {
		arguments := []string{
			"FSET", collection, EdgeObjectID(key.graphVersion, key.traversalKey),
			"traffic_status", "0",
			"raw_traffic_status", "0",
			"candidate_traffic_status", "0",
			"candidate_count", "0",
			"status_confirmation_count", "0",
			"data_sufficient", "0",
			"last_sufficient_at", "0",
			"fallback_step", "0",
			"fallback_initial_delay_seconds", strconv.FormatInt(int64(congestionFallbackInitialDelay/time.Second), 10),
			"fallback_step_interval_seconds", strconv.FormatInt(int64(congestionFallbackStepInterval/time.Second), 10),
			"status_updated_at", updatedAt,
		}
		for _, vehicleType := range []string{"car", "bike"} {
			vehicleState := display.vehicles[vehicleType]
			if vehicleState == nil || vehicleState.dataSufficient {
				continue
			}
			arguments = append(arguments,
				vehicleType+"_traffic_status", vehicleState.publishedStatus,
				vehicleType+"_data_sufficient", "0",
				vehicleType+"_fallback_step", strconv.Itoa(vehicleState.fallbackSteps),
				vehicleType+"_last_sufficient_at", strconv.FormatInt(vehicleState.lastSupportedAt.UnixMilli(), 10),
				vehicleType+"_status_updated_at", updatedAt,
			)
		}
		_, err := congestion.store.Do(arguments...)
		if err != nil && !isTile38IDNotFound(err) {
			return fmt.Errorf("update Tile38 fallback: %w", err)
		}
	}
	return nil
}

func (congestion *Congestion) displayStateIsFree(key congestionKey) bool {
	display := congestion.displayStates[key]
	if display == nil || len(display.vehicles) == 0 {
		return false
	}
	for _, vehicleState := range display.vehicles {
		if vehicleState.dataSufficient || vehicleState.publishedStatus != "FREE" {
			return false
		}
	}
	return true
}

func (congestion *Congestion) currentTime() time.Time {
	if congestion.now != nil {
		return congestion.now()
	}
	return time.Now()
}

func (congestion *Congestion) effectiveWindow() time.Duration {
	if congestion.window > 0 {
		return congestion.window
	}
	return congestionWindowDuration
}

func latestFinalizableCongestionWindowStart(now time.Time, windowDuration time.Duration) time.Time {
	finalizedBoundary := now.Add(-congestionGracePeriod).Truncate(windowDuration)
	return finalizedBoundary.Add(-windowDuration)
}

func nextCongestionFinalization(now time.Time, windowDuration time.Duration) time.Time {
	return now.Add(-congestionGracePeriod).Truncate(windowDuration).Add(windowDuration + congestionGracePeriod)
}

func (congestion *Congestion) removeFinalizedWindows(finalizedThrough int64) {
	for key, bucket := range congestion.buckets {
		for vehicleType, vehicleBucket := range bucket.vehicles {
			for startedAt := range vehicleBucket.windows {
				if startedAt <= finalizedThrough {
					delete(vehicleBucket.windows, startedAt)
				}
			}
			if len(vehicleBucket.windows) == 0 {
				delete(bucket.vehicles, vehicleType)
			}
		}
		if len(bucket.vehicles) == 0 {
			delete(congestion.buckets, key)
		}
	}
}

func (drivers *congestionDistinctDrivers) Add(driverID string) {
	hash := congestionMixHash(congestionStringHash(driverID))
	drivers.addHash(hash)
}

func (drivers *congestionDistinctDrivers) addHash(hash uint64) {
	register := uint8(hash >> 56)
	rank := uint8(bits.LeadingZeros64((hash<<8)|(1<<7)) + 1)
	if rank > drivers.registers[register] {
		drivers.registers[register] = rank
	}
	if drivers.overflow {
		return
	}
	for index := 0; index < int(drivers.smallCount); index++ {
		if drivers.smallHashes[index] == hash {
			return
		}
	}
	if int(drivers.smallCount) == len(drivers.smallHashes) {
		drivers.overflow = true
		return
	}
	drivers.smallHashes[drivers.smallCount] = hash
	drivers.smallCount++
}

func congestionStringHash(value string) uint64 {
	hash := uint64(14695981039346656037)
	for index := 0; index < len(value); index++ {
		hash ^= uint64(value[index])
		hash *= 1099511628211
	}
	return hash
}

func congestionMixHash(hash uint64) uint64 {
	hash ^= hash >> 33
	hash *= 0xff51afd7ed558ccd
	hash ^= hash >> 33
	hash *= 0xc4ceb9fe1a85ec53
	hash ^= hash >> 33
	return hash
}

func (bloom *congestionObservationBloom) SeenOrAdd(hash uint64) bool {
	secondHash := bits.RotateLeft64(hash, 31) | 1
	seen := true
	bitCount := uint64(len(bloom.words) * 64)
	for index := uint64(0); index < congestionObservationBloomHashes; index++ {
		bit := (hash + index*secondHash) % bitCount
		word := bit / 64
		mask := uint64(1) << (bit % 64)
		if bloom.words[word]&mask == 0 {
			seen = false
			bloom.words[word] |= mask
		}
	}
	return seen
}

func (drivers *congestionDistinctDrivers) Merge(other congestionDistinctDrivers) {
	for index, rank := range other.registers {
		if rank > drivers.registers[index] {
			drivers.registers[index] = rank
		}
	}
	if drivers.overflow {
		return
	}
	if other.overflow {
		drivers.overflow = true
		return
	}
	for index := 0; index < int(other.smallCount); index++ {
		drivers.addHash(other.smallHashes[index])
	}
}

func (drivers congestionDistinctDrivers) Count() int {
	if !drivers.overflow {
		return int(drivers.smallCount)
	}
	registerCount := float64(len(drivers.registers))
	zeros := 0
	sum := 0.0
	for _, rank := range drivers.registers {
		if rank == 0 {
			zeros++
		}
		sum += math.Ldexp(1, -int(rank))
	}
	if zeros > 0 {
		estimate := registerCount * math.Log(registerCount/float64(zeros))
		return int(math.Round(estimate))
	}
	alpha := 0.7213 / (1 + 1.079/registerCount)
	estimate := alpha * registerCount * registerCount / sum
	return int(math.Round(estimate))
}

func (congestion *Congestion) displayStateForKey(key congestionKey) *congestionDisplayState {
	if congestion.displayStates == nil {
		congestion.displayStates = make(map[congestionKey]*congestionDisplayState)
	}
	display := congestion.displayStates[key]
	if display == nil {
		display = &congestionDisplayState{vehicles: make(map[string]*congestionStatusState)}
		congestion.displayStates[key] = display
	}
	return display
}

func (congestion *Congestion) publishTrafficStatus(key congestionKey, vehicleType, rawStatus string, now time.Time) congestionStatusState {
	display := congestion.displayStateForKey(key)
	state := display.vehicles[vehicleType]
	if state == nil {
		state = &congestionStatusState{}
		display.vehicles[vehicleType] = state
	}
	publishCongestionStatus(state, rawStatus, now)
	return *state
}

func publishCongestionStatus(state *congestionStatusState, rawStatus string, now time.Time) {
	state.publishedStatus = rawStatus
	state.lastSupportedAt = now
	state.fallbackSteps = 0
	state.dataSufficient = true
}

func applyCongestionFallback(state *congestionStatusState, now time.Time) bool {
	if state.publishedStatus == "" || state.lastSupportedAt.IsZero() || now.Before(state.lastSupportedAt) {
		return false
	}
	elapsed := now.Sub(state.lastSupportedAt)
	if elapsed < congestionFallbackInitialDelay {
		return false
	}
	steps := 1 + int((elapsed-congestionFallbackInitialDelay)/congestionFallbackStepInterval)
	if steps <= state.fallbackSteps {
		return false
	}
	severity, ok := congestionStatusSeverity(state.publishedStatus)
	if !ok {
		return false
	}
	drop := steps - state.fallbackSteps
	severity = max(0, severity-drop)
	state.publishedStatus = congestionStatusFromSeverity(severity)
	state.fallbackSteps = steps
	return true
}

func congestionStatusFromSeverity(severity int) string {
	switch severity {
	case 0:
		return "FREE"
	case 1:
		return "MODERATE"
	case 2:
		return "SLOW"
	default:
		return "CONGESTED"
	}
}

func congestionStatusSeverity(status string) (int, bool) {
	switch status {
	case "FREE":
		return 0, true
	case "MODERATE":
		return 1, true
	case "SLOW":
		return 2, true
	case "CONGESTED":
		return 3, true
	default:
		return 0, false
	}
}

func isTile38IDNotFound(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(strings.TrimSpace(err.Error()))
	return message == "err id not found" || strings.HasSuffix(message, ": err id not found")
}

// Tính toán congesiton
func congestionColdStartReferenceSpeed(vehicleType, roadClass string, roadClassLink bool) (float64, bool) {
	speed, ok := congestionColdStartSpeeds[strings.ToLower(strings.TrimSpace(roadClass))]
	if !ok {
		return 0, false
	}
	var speedKMH float64
	switch vehicleType {
	case "car":
		speedKMH = speed.carKMH
	case "bike":
		speedKMH = speed.bikeKMH
	default:
		return 0, false
	}
	if speedKMH <= 0 {
		return 0, false
	}
	if roadClassLink {
		speedKMH *= congestionRoadClassLinkFactor
	}
	return speedKMH / 3.6, true
}

func calculateBucketCongestion(bucket *congestionBucket, windowStartedAtUnix int64) congestionResult {
	result := congestionResult{vehicles: make(map[string]vehicleCongestionResult)}
	for _, vehicleType := range []string{"car", "bike"} {
		vehicleBucket := bucket.vehicles[vehicleType]
		if vehicleBucket == nil {
			continue
		}
		accumulator := vehicleBucket.windows[windowStartedAtUnix]
		if accumulator == nil || accumulator.sampleCount == 0 || accumulator.totalWeight == 0 {
			continue
		}
		ratio := accumulator.weightedRatioSum / accumulator.totalWeight
		driverCount := accumulator.drivers.Count()
		score := 1 - ratio
		vehicleResult := vehicleCongestionResult{
			currentSpeed: ratio * vehicleBucket.referenceSpeed, referenceSpeed: vehicleBucket.referenceSpeed,
			ratio: ratio, score: score, status: congestionStatusForScore(score),
			driverCount: driverCount, sampleCount: accumulator.sampleCount, lateEventCount: accumulator.lateEventCount,
		}
		result.vehicles[vehicleType] = vehicleResult
	}
	return result
}

func congestionObservationTimeWeight(recordedAt, windowStartedAt time.Time, windowDuration time.Duration) float64 {
	windowSeconds := windowDuration.Seconds()
	if windowSeconds <= 0 {
		return 1
	}
	position := recordedAt.Sub(windowStartedAt).Seconds() / windowSeconds
	return 1 + max(0, min(position, 1))
}

func congestionStatusForScore(score float64) string {
	if score <= 1-congestionFreeRatio+congestionRatioTolerance {
		return "FREE"
	}
	if score <= 1-congestionModerateRatio+congestionRatioTolerance {
		return "MODERATE"
	}
	if score <= 1-congestionSlowRatio+congestionRatioTolerance {
		return "SLOW"
	}
	return "CONGESTED"
}

// EdgeObjectID tính ID object Tile38 từ graph_version + traversal_key, dùng cả khi ghi (FSET
// trong flush()) lẫn khi tra cứu geometry cho debug API (xem matching_api.go ở package main).
func EdgeObjectID(graphVersion string, traversalKey int64) string {
	direction := "f"
	if traversalKey%2 == 1 {
		direction = "r"
	}
	return fmt.Sprintf("%s_e%d_%s", graphVersion, traversalKey/2, direction)
}
