package location

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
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
	samplesByDriver map[string][]speedSample
	referenceSpeed  float64
}

type speedSample struct {
	speed              float64
	recordedAtUnixNano int64
}

type vehicleCongestionResult struct {
	currentSpeed   float64
	referenceSpeed float64
	ratio          float64
	score          float64
	status         string
	driverCount    int
	sampleCount    int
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

const (
	congestionRoadClassLinkFactor   = 0.85
	congestionMinimumDriverCount    = 5
	congestionFreeRatio             = 0.7
	congestionModerateRatio         = 0.5
	congestionSlowRatio             = 0.2
	congestionRatioTolerance        = 1e-9
	congestionFallbackInitialDelay  = 6 * time.Minute
	congestionFallbackStepInterval  = 3 * time.Minute
	congestionFallbackCheckInterval = time.Minute
	congestionControlPollInterval   = time.Second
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
	client         *kgo.Client
	store          TileStore
	collections    []string
	window         time.Duration
	updateInterval time.Duration
	pollSize       int
	buckets        map[congestionKey]*congestionBucket
	dirty          map[congestionKey]struct{}
	displayStates  map[congestionKey]*congestionDisplayState
	pending        map[congestionTopicPartition]*kgo.Record
	pendingCount   int
	metrics        *PerformanceMetrics
	now            func() time.Time
	flushRequests  chan congestionFlushRequest
}

func NewCongestion(config CongestionConfig, store TileStore, metrics *PerformanceMetrics) (*Congestion, error) {
	if config.Window <= 0 {
		return nil, fmt.Errorf("congestion window must be positive")
	}
	if config.UpdateInterval <= 0 || config.UpdateInterval > config.Window {
		return nil, fmt.Errorf("congestion update interval must be positive and no greater than the window")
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
		dirty:          make(map[congestionKey]struct{}),
		displayStates:  make(map[congestionKey]*congestionDisplayState),
		pending:        make(map[congestionTopicPartition]*kgo.Record),
		metrics:        metrics,
		now:            time.Now,
		flushRequests:  make(chan congestionFlushRequest, 8),
	}, nil
}

func (congestion *Congestion) Run(ctx context.Context) error {
	nextUpdate := congestion.currentTime().Add(congestion.updateInterval)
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
			nextUpdate = now.Add(congestion.updateInterval)
		}
		if !now.Before(nextUpdate) {
			if err := congestion.flush(ctx); err != nil {
				return err
			}
			nextUpdate = now.Add(congestion.updateInterval)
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
			samplesByDriver: make(map[string][]speedSample),
			referenceSpeed:  referenceSpeed,
		}
		bucket.vehicles[observation.VehicleType] = vehicleBucket
	} else if math.Abs(vehicleBucket.referenceSpeed-referenceSpeed) > congestionRatioTolerance {
		return fmt.Errorf(
			"inconsistent reference speed for graph_version=%s traversal_key=%d vehicle_type=%s",
			observation.GraphVersion, *observation.TraversalKey, observation.VehicleType,
		)
	}
	timestamp := int64(0)
	if !observation.RecordedAt.IsZero() {
		timestamp = observation.RecordedAt.UnixNano()
	}
	samples, added := appendUniqueSpeedSample(
		vehicleBucket.samplesByDriver[observation.DriverID],
		speedSample{speed: *observation.Speed, recordedAtUnixNano: timestamp},
	)
	if !added {
		return nil
	}
	vehicleBucket.samplesByDriver[observation.DriverID] = samples
	if congestion.dirty == nil {
		congestion.dirty = make(map[congestionKey]struct{})
	}
	congestion.dirty[key] = struct{}{}
	return nil
}

// ghi dữ liệu collec tion vào tile38
func (congestion *Congestion) flush(ctx context.Context) error {
	startedAt := time.Now()
	updatedAtTime := congestion.currentTime()
	windowStart := updatedAtTime.Add(-congestion.window)
	congestion.pruneBefore(windowStart)
	bucketCount := 0
	committedCount := congestion.pendingCount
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
	for key, bucket := range congestion.buckets {
		result := calculateBucketCongestion(bucket)
		display := congestion.displayStateForKey(key)
		bucketCount++
		updatedAt := strconv.FormatInt(updatedAtTime.UnixMilli(), 10)
		updated := false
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
				"window_seconds", strconv.FormatInt(int64(congestion.window/time.Second), 10),
				"update_interval_seconds", strconv.FormatInt(int64(congestion.updateInterval/time.Second), 10),
				"window_started_at", strconv.FormatInt(windowStart.UnixMilli(), 10),
				"window_ended_at", updatedAt,
				"aggregation_method", "median_ratio_per_driver_then_median",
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
							vehicleType+"_data_sufficient", "0",
							vehicleType+"_fallback_step", strconv.Itoa(vehicleState.fallbackSteps),
							vehicleType+"_last_sufficient_at", strconv.FormatInt(vehicleState.lastSupportedAt.UnixMilli(), 10),
							vehicleType+"_status_updated_at", updatedAt,
						)
						continue
					}
					for _, field := range []string{
						"traffic_status", "current_speed", "reference_speed", "ratio", "score",
						"sample_count", "driver_count", "updated_at", "status_updated_at", "last_sufficient_at",
						"data_sufficient", "fallback_step", "raw_traffic_status",
					} {
						arguments = append(arguments, vehicleType+"_"+field, "0")
					}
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
		if len(display.vehicles) == 0 {
			delete(congestion.displayStates, key)
		}
	}
	for key := range congestion.displayStates {
		if _, hasSamples := congestion.buckets[key]; hasSamples {
			continue
		}
		if !congestion.markInsufficient(key, updatedAtTime) {
			continue
		}
		bucketCount++
		if err := congestion.writeFallbackState(key, updatedAtTime); err != nil {
			return err
		}
		if congestion.displayStateIsFree(key) {
			delete(congestion.displayStates, key)
		}
	}
	if len(congestion.pending) > 0 {
		records := make([]*kgo.Record, 0, len(congestion.pending))
		for _, record := range congestion.pending {
			records = append(records, record)
		}
		if err := congestion.client.CommitRecords(ctx, records...); err != nil {
			return err
		}
	}
	congestion.pending = make(map[congestionTopicPartition]*kgo.Record)
	congestion.pendingCount = 0
	congestion.dirty = make(map[congestionKey]struct{})
	flushSucceeded = true
	return nil
}

func (congestion *Congestion) trackPending(record *kgo.Record) {
	if congestion.pending == nil {
		congestion.pending = make(map[congestionTopicPartition]*kgo.Record)
	}
	key := congestionTopicPartition{topic: record.Topic, partition: record.Partition}
	latest := congestion.pending[key]
	if latest == nil || record.Offset > latest.Offset {
		congestion.pending[key] = record
	}
	congestion.pendingCount++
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

func (congestion *Congestion) pruneBefore(cutoff time.Time) {
	cutoffUnixNano := cutoff.UnixNano()
	for key, bucket := range congestion.buckets {
		for vehicleType, vehicleBucket := range bucket.vehicles {
			for driverID, samples := range vehicleBucket.samplesByDriver {
				kept := samples[:0]
				for _, sample := range samples {
					if sample.recordedAtUnixNano != 0 && sample.recordedAtUnixNano < cutoffUnixNano {
						continue
					}
					kept = append(kept, sample)
				}
				if len(kept) == 0 {
					delete(vehicleBucket.samplesByDriver, driverID)
					continue
				}
				vehicleBucket.samplesByDriver[driverID] = kept
			}
			if len(vehicleBucket.samplesByDriver) == 0 {
				delete(bucket.vehicles, vehicleType)
			}
		}
		if len(bucket.vehicles) == 0 {
			delete(congestion.buckets, key)
			delete(congestion.dirty, key)
		}
	}
}

func appendUniqueSpeedSample(samples []speedSample, sample speedSample) ([]speedSample, bool) {
	if len(samples) == 0 || samples[len(samples)-1].recordedAtUnixNano < sample.recordedAtUnixNano {
		return append(samples, sample), true
	}
	index := sort.Search(len(samples), func(index int) bool {
		return samples[index].recordedAtUnixNano >= sample.recordedAtUnixNano
	})
	if index < len(samples) && samples[index].recordedAtUnixNano == sample.recordedAtUnixNano {
		return samples, false
	}
	samples = append(samples, speedSample{})
	copy(samples[index+1:], samples[index:])
	samples[index] = sample
	return samples, true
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

func calculateCongestion(speeds []float64, referenceSpeed float64) (float64, float64, float64, string) {
	currentSpeed := medianSpeed(speeds)
	ratio := min(currentSpeed/referenceSpeed, 1)
	return currentSpeed, ratio, 1 - ratio, congestionStatusForRatio(ratio)
}

func medianSpeed(speeds []float64) float64 {
	values := append([]float64(nil), speeds...)
	sort.Float64s(values)
	middle := len(values) / 2
	median := values[middle]
	if len(values)%2 == 0 {
		median = (values[middle-1] + values[middle]) / 2
	}
	return median
}

func calculateBucketCongestion(bucket *congestionBucket) congestionResult {
	result := congestionResult{vehicles: make(map[string]vehicleCongestionResult)}
	for _, vehicleType := range []string{"car", "bike"} {
		vehicleBucket := bucket.vehicles[vehicleType]
		if vehicleBucket == nil || len(vehicleBucket.samplesByDriver) == 0 {
			continue
		}
		vehicleDriverSpeeds := make([]float64, 0, len(vehicleBucket.samplesByDriver))
		sampleCount := 0
		for _, samples := range vehicleBucket.samplesByDriver {
			speeds := make([]float64, len(samples))
			for index, sample := range samples {
				speeds[index] = sample.speed
			}
			driverSpeed := medianSpeed(speeds)
			vehicleDriverSpeeds = append(vehicleDriverSpeeds, driverSpeed)
			sampleCount += len(samples)
		}
		currentSpeed, ratio, score, status := calculateCongestion(vehicleDriverSpeeds, vehicleBucket.referenceSpeed)
		vehicleResult := vehicleCongestionResult{
			currentSpeed: currentSpeed, referenceSpeed: vehicleBucket.referenceSpeed,
			ratio: ratio, score: score, status: status,
			driverCount: len(vehicleBucket.samplesByDriver), sampleCount: sampleCount,
		}
		result.vehicles[vehicleType] = vehicleResult
	}
	return result
}

func congestionStatusForRatio(ratio float64) string {
	if ratio+congestionRatioTolerance >= congestionFreeRatio {
		return "FREE"
	}
	if ratio+congestionRatioTolerance >= congestionModerateRatio {
		return "MODERATE"
	}
	if ratio+congestionRatioTolerance >= congestionSlowRatio {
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
