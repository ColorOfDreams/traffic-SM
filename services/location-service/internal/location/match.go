package location

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

const minimumMapMatchingPointCount = 5

type Matcher interface {
	Match(context.Context, Trace) ([]MatchedObservation, error)
}

type MatchResultSink interface {
	Matched(Trace, []MatchedObservation, time.Duration)
	Dropped(driverID string, pointCount int, reason string)
}

type matchKafkaClient interface {
	PollRecords(context.Context, int) kgo.Fetches
	CommitRecords(context.Context, ...*kgo.Record) error
	ProduceSync(context.Context, ...*kgo.Record) kgo.ProduceResults
	AllowRebalance()
	Close()
}

type MatchConfig struct {
	Brokers             []string // Địa chỉ kafka
	RawTopic            string   // topic Match đọc
	MatchedTopic        string
	GateStateTopic      string
	GateStore           *TripGateStore
	ConsumerGroup       string
	StartAtLatest       bool
	InactivityTimeout   time.Duration // Thời gian xóa buffer tài xế khỏi ram
	TraceFlushInterval  time.Duration
	TraceLookaheadCount int
	TraceMaxPointGap    time.Duration
	PollSize            int
	RetryInitialBackoff time.Duration
	RetryMaxBackoff     time.Duration
	CarryForwardRadiusM float64 // Bán kính coi GPS là chưa di chuyển, dùng để carry-forward traversal_key giữa các trace của cùng driver
}

// driverAnchor lưu edge match gần nhất của một driver, dùng để carry-forward
// sang trace sau khi điểm neo đầu trace mới tự match thất bại (xem applyDriverAnchor).
type driverAnchor struct {
	Latitude, Longitude float64
	GraphVersion        string
	TraversalKey        *int64
	TrafficEligible     bool
	RoadClass           string
	RoadClassLink       bool
	MaxSpeedMPS         *float64
}

type driverTrace struct {
	points               []CanonicalEvent
	deferredPointCount   int
	deferredObservations []MatchedObservation
	nextFlushAt          time.Time
	lastSeen             time.Time
}

type rawSource struct {
	topic     string
	partition int32
	offset    int64
}

type matchTopicPartition struct {
	topic     string
	partition int32
}

type matchPendingPartition struct {
	firstOffset int64
	latest      *kgo.Record
	blocked     map[int64]struct{}
}

type Match struct {
	client              matchKafkaClient // đọc dữ liệu từ gps raw ghi vào gps.matched
	matcher             Matcher
	matchedTopic        string
	gateStateTopic      string
	gateStore           *TripGateStore
	inactivityTimeout   time.Duration
	traceFlushInterval  time.Duration
	traceLookaheadCount int
	traceMaxPointGap    time.Duration
	pollSize            int
	retryInitialBackoff time.Duration
	retryMaxBackoff     time.Duration
	lastCleanup         time.Time
	tracesByDriver      map[string]driverTrace
	driverAnchors       map[string]driverAnchor
	carryForwardRadiusM float64
	metrics             *PerformanceMetrics
	resultSink          MatchResultSink
	pendingRaw          map[matchTopicPartition]*matchPendingPartition
}

// Khởi tạo match
func NewMatch(config MatchConfig, matcher Matcher, metrics *PerformanceMetrics, resultSinks ...MatchResultSink) (*Match, error) {
	if config.TraceFlushInterval <= 0 {
		return nil, fmt.Errorf("trace flush interval must be positive")
	}
	if config.TraceLookaheadCount < 0 {
		return nil, fmt.Errorf("trace lookahead count must be non-negative")
	}
	if config.RetryInitialBackoff <= 0 {
		return nil, fmt.Errorf("match retry initial backoff must be positive")
	}
	if config.RetryMaxBackoff < config.RetryInitialBackoff {
		return nil, fmt.Errorf("match retry max backoff must be at least initial backoff")
	}
	options := []kgo.Opt{
		kgo.SeedBrokers(config.Brokers...),      // check kafka nằm ở đâu
		kgo.ConsumerGroup(config.ConsumerGroup), // Match thuộc consumer group
		kgo.ConsumeTopics(config.RawTopic),      // đọc topic gps.raw
		kgo.DisableAutoCommit(),                 // Match tự quyết định lúc nào commit
		kgo.BlockRebalanceOnPoll(),
	}
	if config.StartAtLatest {
		options = append(options, kgo.ConsumeResetOffset(kgo.NewOffset().AtEnd()))
	}
	client, err := kgo.NewClient(options...)
	if err != nil {
		return nil, err
	}
	// Tạo Match và map RAM rỗng
	match := &Match{
		client:              client,
		matcher:             matcher,
		matchedTopic:        config.MatchedTopic,
		gateStateTopic:      config.GateStateTopic,
		gateStore:           config.GateStore,
		inactivityTimeout:   config.InactivityTimeout,
		traceFlushInterval:  config.TraceFlushInterval,
		traceLookaheadCount: config.TraceLookaheadCount,
		traceMaxPointGap:    config.TraceMaxPointGap,
		pollSize:            config.PollSize,
		retryInitialBackoff: config.RetryInitialBackoff,
		retryMaxBackoff:     config.RetryMaxBackoff,
		tracesByDriver:      make(map[string]driverTrace),
		driverAnchors:       make(map[string]driverAnchor),
		carryForwardRadiusM: config.CarryForwardRadiusM,
		metrics:             metrics,
		pendingRaw:          make(map[matchTopicPartition]*matchPendingPartition),
	}
	if len(resultSinks) > 0 {
		match.resultSink = resultSinks[0]
	}
	return match, nil
}

func (match *Match) Run(ctx context.Context) error {
	nextCleanup := time.Now().Add(match.inactivityTimeout)
	for {
		// Đọc kafka record từ gps.raw
		pollDeadline := match.nextPollDeadline(nextCleanup)
		pollCtx, cancelPoll := context.WithDeadline(ctx, pollDeadline)
		fetches := match.client.PollRecords(pollCtx, match.pollSize)
		cancelPoll()
		if err := fetches.Err(); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if !errors.Is(err, context.DeadlineExceeded) {
				return err
			}
		}
		if ctx.Err() != nil {
			return nil
		}
		// Xử lí từng record
		records := fetches.Records()
		for _, record := range records {
			if err := match.processRecord(ctx, record); err != nil {
				match.client.AllowRebalance()
				return err
			}
		}
		if err := match.commitResolvedRecords(ctx); err != nil {
			match.client.AllowRebalance()
			return err
		}
		// Xóa buffer cũ
		match.client.AllowRebalance()
		now := time.Now()
		if err := match.flushExpiredTraces(ctx, now); err != nil {
			return err
		}
		if !now.Before(nextCleanup) {
			match.removeInactiveDrivers(now)
			nextCleanup = now.Add(match.inactivityTimeout)
		}
		if err := match.commitResolvedRecords(ctx); err != nil {
			return err
		}
	}
}

func (match *Match) Close() {
	match.client.Close()
}

type matchCommitPlan struct {
	key        matchTopicPartition
	safeOffset int64
	record     *kgo.Record
	count      int64
}

func (match *Match) trackRawRecord(record *kgo.Record) {
	if record == nil || record.Topic == "" {
		return
	}
	if match.pendingRaw == nil {
		match.pendingRaw = make(map[matchTopicPartition]*matchPendingPartition)
	}
	key := matchTopicPartition{topic: record.Topic, partition: record.Partition}
	pending := match.pendingRaw[key]
	if pending == nil {
		pending = &matchPendingPartition{
			firstOffset: record.Offset,
			blocked:     make(map[int64]struct{}),
		}
		match.pendingRaw[key] = pending
	}
	if record.Offset < pending.firstOffset {
		pending.firstOffset = record.Offset
	}
	if pending.latest == nil || record.Offset > pending.latest.Offset {
		pending.latest = record
	}
	pending.blocked[record.Offset] = struct{}{}
}

func (match *Match) resolveEvent(event CanonicalEvent) {
	source := event.source
	if source.topic == "" || match.pendingRaw == nil {
		return
	}
	key := matchTopicPartition{topic: source.topic, partition: source.partition}
	if pending := match.pendingRaw[key]; pending != nil {
		delete(pending.blocked, source.offset)
	}
}

func (match *Match) resolveEvents(events []CanonicalEvent) {
	for _, event := range events {
		match.resolveEvent(event)
	}
}

func (match *Match) commitResolvedRecords(ctx context.Context) error {
	if match.client == nil || len(match.pendingRaw) == 0 {
		return nil
	}
	plans := make([]matchCommitPlan, 0, len(match.pendingRaw))
	for key, pending := range match.pendingRaw {
		if pending == nil || pending.latest == nil {
			continue
		}
		safeOffset := pending.latest.Offset
		for blockedOffset := range pending.blocked {
			if blockedOffset <= safeOffset {
				safeOffset = blockedOffset - 1
			}
		}
		if safeOffset < pending.firstOffset {
			continue
		}
		record := *pending.latest
		record.Offset = safeOffset
		plans = append(plans, matchCommitPlan{
			key: key, safeOffset: safeOffset, record: &record,
			count: safeOffset - pending.firstOffset + 1,
		})
	}
	if len(plans) == 0 {
		return nil
	}
	sort.Slice(plans, func(i, j int) bool {
		if plans[i].key.topic != plans[j].key.topic {
			return plans[i].key.topic < plans[j].key.topic
		}
		return plans[i].key.partition < plans[j].key.partition
	})
	records := make([]*kgo.Record, 0, len(plans))
	for _, plan := range plans {
		records = append(records, plan.record)
	}
	if err := match.client.CommitRecords(ctx, records...); err != nil {
		return fmt.Errorf("commit safe matcher offsets: %w", err)
	}
	committed := int64(0)
	for _, plan := range plans {
		pending := match.pendingRaw[plan.key]
		if pending == nil {
			continue
		}
		committed += plan.count
		if plan.safeOffset >= pending.latest.Offset {
			delete(match.pendingRaw, plan.key)
			continue
		}
		pending.firstOffset = plan.safeOffset + 1
	}
	if match.metrics != nil {
		match.metrics.matchRawCommitted.Add(uint64(committed))
	}
	return nil
}

func (match *Match) processRecord(ctx context.Context, record *kgo.Record) error {
	if match.metrics != nil {
		match.metrics.matchRawConsumed.Add(1)
	}
	// Biến event tương đương với 1 canonicalevnet
	var event CanonicalEvent
	if err := json.Unmarshal(record.Value, &event); err != nil {
		if match.metrics != nil {
			match.metrics.matchDecodeFailed.Add(1)
		}
		return fmt.Errorf("decode CanonicalEvent: %w", err)
	}
	match.trackRawRecord(record)
	event.source = rawSource{topic: record.Topic, partition: record.Partition, offset: record.Offset}
	if match.gateStore != nil {
		match.gateStore.PrepareReplay(event.DriverID, record)
		action := match.gateStore.Handle(event, record)
		if action.TouchTrace {
			match.touchDriverTrace(event.DriverID, time.Now())
		}
		if action.CloseTrace {
			if err := match.closeTripTrace(ctx, event.DriverID); err != nil {
				return err
			}
		}
		for _, gatedEvent := range action.Events {
			if err := match.processTraceEvent(ctx, gatedEvent); err != nil {
				return err
			}
		}
		match.resolveEvents(action.Resolved)
		if action.StateChanged != nil {
			if err := match.persistTripGateState(ctx, *action.StateChanged); err != nil {
				return err
			}
		}
		return nil
	}
	return match.processTraceEvent(ctx, event)
}

func (match *Match) touchDriverTrace(driverID string, now time.Time) {
	current, ok := match.tracesByDriver[driverID]
	if !ok {
		return
	}
	current.lastSeen = now
	match.tracesByDriver[driverID] = current
}

func (match *Match) processTraceEvent(ctx context.Context, event CanonicalEvent) error {
	if err := match.flushTraceBeforeGap(ctx, event); err != nil {
		return err
	}

	// Thêm một GPS point vào buffer của driver
	if !match.addIntervalPoint(event, time.Now()) {
		return nil
	}
	return match.flushTraceAtInterval(ctx, event.DriverID, event.RecordedAt)
}

func (match *Match) closeTripTrace(ctx context.Context, driverID string) error {
	if err := match.flushTerminalDriver(ctx, driverID); err != nil {
		return fmt.Errorf("flush trace at trip boundary for driver %s: %w", driverID, err)
	}
	delete(match.tracesByDriver, driverID)
	delete(match.driverAnchors, driverID)
	return nil
}

func (match *Match) persistTripGateState(ctx context.Context, state DriverTripGateState) error {
	if match.client == nil || match.gateStateTopic == "" {
		return nil
	}
	record, err := tripGateStateRecord(match.gateStateTopic, state)
	if err != nil {
		return fmt.Errorf("encode trip gate state: %w", err)
	}
	if err := match.client.ProduceSync(ctx, record).FirstErr(); err != nil {
		return fmt.Errorf("publish trip gate state: %w", err)
	}
	return nil
}

func (match *Match) nextPollDeadline(fallback time.Time) time.Time {
	deadline := fallback
	if match.traceMaxPointGap <= 0 {
		return deadline
	}
	for _, trace := range match.tracesByDriver {
		candidate := trace.lastSeen.Add(match.traceMaxPointGap)
		if candidate.Before(deadline) {
			deadline = candidate
		}
	}
	return deadline
}

func (match *Match) flushExpiredTraces(ctx context.Context, now time.Time) error {
	if match.traceMaxPointGap <= 0 {
		return nil
	}
	for driverID, current := range match.tracesByDriver {
		if now.Sub(current.lastSeen) < match.traceMaxPointGap {
			continue
		}
		if match.metrics != nil {
			match.metrics.matchGapResets.Add(1)
		}
		if err := match.flushTerminalDriver(ctx, driverID); err != nil {
			return fmt.Errorf("flush timed-out trace for driver %s: %w", driverID, err)
		}
	}
	return nil
}

func (match *Match) flushTraceBeforeGap(ctx context.Context, event CanonicalEvent) error {
	current, ok := match.tracesByDriver[event.DriverID]
	if !ok || len(current.points) == 0 || match.traceMaxPointGap <= 0 {
		return nil
	}
	last := current.points[len(current.points)-1]
	if !event.RecordedAt.After(last.RecordedAt) || event.RecordedAt.Sub(last.RecordedAt) <= match.traceMaxPointGap {
		return nil
	}
	if match.metrics != nil {
		match.metrics.matchGapResets.Add(1)
	}
	if err := match.flushTerminalDriver(ctx, event.DriverID); err != nil {
		return fmt.Errorf("flush trace before GPS gap for driver %s: %w", event.DriverID, err)
	}
	return nil
}

func (match *Match) addIntervalPoint(event CanonicalEvent, now time.Time) bool {
	current := match.tracesByDriver[event.DriverID]
	newDriver := len(current.points) == 0
	if len(current.points) > 0 {
		last := current.points[len(current.points)-1]
		if !event.RecordedAt.After(last.RecordedAt) {
			if match.metrics != nil {
				match.metrics.matchIgnoredNonIncreasing.Add(1)
			}
			match.resolveEvent(event)
			return false
		}
	}
	current.points = append(current.points, event)
	current.lastSeen = now
	if current.nextFlushAt.IsZero() {
		current.nextFlushAt = event.RecordedAt.Add(match.traceFlushInterval)
	}
	match.tracesByDriver[event.DriverID] = current
	if match.metrics != nil {
		match.metrics.matchPointsAccepted.Add(1)
		match.metrics.matchBufferedPoints.Add(1)
		if newDriver {
			match.metrics.matchBufferedDrivers.Add(1)
		}
	}
	return true
}

func (match *Match) flushTraceAtInterval(ctx context.Context, driverID string, recordedAt time.Time) error {
	current, ok := match.tracesByDriver[driverID]
	if !ok || current.nextFlushAt.IsZero() || recordedAt.Before(current.nextFlushAt) {
		return nil
	}
	for !recordedAt.Before(current.nextFlushAt) {
		current.nextFlushAt = current.nextFlushAt.Add(match.traceFlushInterval)
	}
	newPointCount := len(current.points) - current.deferredPointCount
	if newPointCount < minimumMapMatchingPointCount {
		match.tracesByDriver[driverID] = current
		return nil
	}

	points := append([]CanonicalEvent(nil), current.points...)
	publishPointCount := max(0, len(points)-match.traceLookaheadCount)
	trace := Trace{DriverID: driverID, Points: points}
	observations, err := match.matchAndPublish(ctx, trace, publishPointCount)
	if err != nil {
		return err
	}
	if match.metrics != nil {
		match.metrics.matchDurationFlushes.Add(1)
	}

	deferredCount := len(points) - publishPointCount
	deferredPoints := append([]CanonicalEvent(nil), points[publishPointCount:]...)
	deferredObservations := observationsForPointRange(observations, publishPointCount, len(points))
	match.tracesByDriver[driverID] = driverTrace{
		points: deferredPoints, deferredPointCount: deferredCount,
		deferredObservations: deferredObservations,
		nextFlushAt:          current.nextFlushAt, lastSeen: current.lastSeen,
	}
	if match.metrics != nil {
		match.metrics.matchBufferedPoints.Add(-int64(publishPointCount))
	}
	return nil
}

func (match *Match) flushTerminalDriver(ctx context.Context, driverID string) error {
	current, ok := match.tracesByDriver[driverID]
	if !ok || len(current.points) == 0 {
		return nil
	}
	newPointCount := len(current.points) - current.deferredPointCount
	if len(current.points) >= minimumMapMatchingPointCount && newPointCount > 0 {
		trace := Trace{DriverID: driverID, Points: append([]CanonicalEvent(nil), current.points...)}
		if _, err := match.matchAndPublish(ctx, trace, len(trace.Points)); err != nil {
			return err
		}
	} else {
		if err := match.publishMatchedObservations(ctx, current.deferredObservations); err != nil {
			return err
		}
		if match.resultSink != nil && len(current.deferredObservations) > 0 {
			trace := Trace{DriverID: driverID, Points: append([]CanonicalEvent(nil), current.points[:current.deferredPointCount]...)}
			match.resultSink.Matched(trace, current.deferredObservations, 0)
		}
		if newPointCount > 0 {
			if match.metrics != nil {
				match.metrics.matchPointsDroppedOnGap.Add(uint64(newPointCount))
			}
			if match.resultSink != nil {
				match.resultSink.Dropped(driverID, newPointCount, "insufficient_terminal_trace_points")
			}
		}
		match.resolveEvents(current.points)
	}
	match.releaseBufferedDriver(driverID, current)
	return nil
}

func (match *Match) matchAndPublish(ctx context.Context, trace Trace, publishPointCount int) ([]MatchedObservation, error) {
	startedAt := time.Now()
	observations, err := match.matchTrace(ctx, trace)
	if err != nil {
		return nil, fmt.Errorf("match Trace: %w", err)
	}
	match.applyDriverAnchor(trace, observations)
	published := observationsForPointRange(observations, 0, publishPointCount)
	if err := match.publishMatchedObservations(ctx, published); err != nil {
		return nil, err
	}
	match.resolveEvents(trace.Points[:min(publishPointCount, len(trace.Points))])
	if match.resultSink != nil {
		match.resultSink.Matched(trace, published, time.Since(startedAt))
	}
	return observations, nil
}

func observationsForPointRange(observations []MatchedObservation, start, end int) []MatchedObservation {
	selected := make([]MatchedObservation, 0, len(observations))
	for _, observation := range observations {
		if observation.PointIndex >= start && observation.PointIndex < end {
			selected = append(selected, observation)
		}
	}
	return selected
}

func (match *Match) publishMatchedObservations(ctx context.Context, observations []MatchedObservation) error {
	records := make([]*kgo.Record, 0, len(observations))
	for _, observation := range observations {
		value, err := json.Marshal(observation)
		if err != nil {
			return fmt.Errorf("encode MatchedObservation: %w", err)
		}
		records = append(records, &kgo.Record{
			Topic: match.matchedTopic, Key: matchedObservationKey(observation), Value: value,
		})
	}
	if len(records) == 0 || match.client == nil {
		return nil
	}
	if err := match.client.ProduceSync(ctx, records...).FirstErr(); err != nil {
		if match.metrics != nil {
			match.metrics.matchPublishFailed.Add(1)
		}
		return fmt.Errorf("publish MatchedObservation: %w", err)
	}
	return nil
}

func (match *Match) releaseBufferedDriver(driverID string, current driverTrace) {
	delete(match.tracesByDriver, driverID)
	delete(match.driverAnchors, driverID)
	if match.metrics != nil {
		match.metrics.matchBufferedDrivers.Add(-1)
		match.metrics.matchBufferedPoints.Add(-int64(len(current.points)))
	}
}

type retryableMatchError interface {
	Retryable() bool
}

func (match *Match) matchTrace(ctx context.Context, trace Trace) ([]MatchedObservation, error) {
	backoff := match.retryInitialBackoff
	// retrying
	retrying := false
	defer func() {
		if retrying && match.metrics != nil {
			match.metrics.matchRetryingWorkers.Add(-1)
		}
	}()

	for {
		startedAt := time.Now()
		observations, err := match.matcher.Match(ctx, trace)
		match.metrics.observeMatch(time.Since(startedAt), len(trace.Points), observations, err)
		if err == nil {
			return observations, nil
		}
		if ctx.Err() != nil || !isRetryableMatchError(err) {
			return nil, err
		}

		if match.metrics != nil {
			match.metrics.matchRetryAttempts.Add(1)
			if !retrying {
				match.metrics.matchRetryingWorkers.Add(1)
			}
		}
		retrying = true

		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return nil, ctx.Err()
		case <-timer.C:
		}
		backoff = min(backoff*2, match.retryMaxBackoff)
	}
}

func isRetryableMatchError(err error) bool {
	var retryable retryableMatchError
	return errors.As(err, &retryable) && retryable.Retryable()
}

// applyDriverAnchor gán traversal_key của lần match gần nhất của driver này (từ trace trước) cho
// các điểm đầu trace hiện tại nếu chúng vẫn unmatched, khi GPS chưa lệch quá carryForwardRadiusM
// so với vị trí anchor - xử lý ca điểm neo đầu trace tự match thất bại trong GraphHopper (matcher
// khác vẫn tự match được thì không bị ảnh hưởng). Sau đó cập nhật anchor theo điểm match cuối
// cùng của trace này để dùng cho trace tiếp theo.
func (match *Match) applyDriverAnchor(trace Trace, observations []MatchedObservation) {
	seed, hasSeed := match.driverAnchors[trace.DriverID]
	var seedPtr *driverAnchor
	if hasSeed {
		seedPtr = &seed
	}
	if newAnchor := ApplyStationaryCarryForward(trace, observations, match.carryForwardRadiusM, seedPtr); newAnchor != nil {
		match.driverAnchors[trace.DriverID] = *newAnchor
	}
}

// ApplyStationaryCarryForward giữ seed cho toàn bộ trace đứng im, kể cả khi matcher trả về một
// traversal khác. Với trace có chuyển động, hàm chỉ carry-forward các điểm unmatched ở gần anchor
// như trước. Trả về anchor cuối cùng của trace để dùng cho lần match tiếp theo.
func ApplyStationaryCarryForward(trace Trace, observations []MatchedObservation, radiusM float64, seed *driverAnchor) *driverAnchor {
	if stationaryTraceUsesAnchor(trace, observations, radiusM, seed) {
		for index := range observations {
			applyAnchorToObservation(&observations[index], *seed)
		}
		anchor := *seed
		return &anchor
	}

	var anchor driverAnchor
	hasAnchor := false
	if seed != nil {
		anchor = *seed
		hasAnchor = true
	}
	for index := range observations {
		observation := &observations[index]
		point := trace.Points[observation.PointIndex]
		if !observation.Matched {
			if hasAnchor && haversineDistanceMeters(point.Latitude, point.Longitude, anchor.Latitude, anchor.Longitude) <= radiusM {
				applyAnchorToObservation(observation, anchor)
			}
			continue
		}
		anchor = driverAnchor{
			Latitude: point.Latitude, Longitude: point.Longitude, GraphVersion: observation.GraphVersion,
			TraversalKey: observation.TraversalKey, TrafficEligible: observation.TrafficEligible,
			RoadClass: observation.RoadClass, RoadClassLink: observation.RoadClassLink, MaxSpeedMPS: observation.MaxSpeedMPS,
		}
		hasAnchor = true
	}
	if !hasAnchor {
		return nil
	}
	return &anchor
}

func stationaryTraceUsesAnchor(trace Trace, observations []MatchedObservation, radiusM float64, seed *driverAnchor) bool {
	if seed == nil || seed.TraversalKey == nil || radiusM <= 0 || len(observations) < 2 {
		return false
	}
	firstPointIndex := observations[0].PointIndex
	lastPointIndex := observations[len(observations)-1].PointIndex
	if firstPointIndex < 0 || firstPointIndex >= len(trace.Points) ||
		lastPointIndex < 0 || lastPointIndex >= len(trace.Points) {
		return false
	}
	firstRecordedAt := trace.Points[firstPointIndex].RecordedAt
	lastRecordedAt := trace.Points[lastPointIndex].RecordedAt
	if firstRecordedAt.IsZero() || lastRecordedAt.Sub(firstRecordedAt) < stationaryMinimumDuration {
		return false
	}
	for _, observation := range observations {
		if observation.PointIndex < 0 || observation.PointIndex >= len(trace.Points) {
			return false
		}
		point := trace.Points[observation.PointIndex]
		if point.Speed == nil || *point.Speed > stationarySpeedThresholdMPS ||
			haversineDistanceMeters(point.Latitude, point.Longitude, seed.Latitude, seed.Longitude) > radiusM {
			return false
		}
	}
	return true
}

func applyAnchorToObservation(observation *MatchedObservation, anchor driverAnchor) {
	observation.Matched = true
	observation.TrafficEligible = anchor.TrafficEligible
	observation.GraphVersion = anchor.GraphVersion
	observation.TraversalKey = anchor.TraversalKey
	observation.RoadClass = anchor.RoadClass
	observation.RoadClassLink = anchor.RoadClassLink
	observation.MaxSpeedMPS = anchor.MaxSpeedMPS
}

const earthRadiusMeters = 6371000.0

const (
	stationarySpeedThresholdMPS = 1.0
	stationaryMinimumDuration   = 10 * time.Second
)

func haversineDistanceMeters(lat1, lon1, lat2, lon2 float64) float64 {
	phi1 := lat1 * math.Pi / 180
	phi2 := lat2 * math.Pi / 180
	deltaPhi := (lat2 - lat1) * math.Pi / 180
	deltaLambda := (lon2 - lon1) * math.Pi / 180

	a := math.Sin(deltaPhi/2)*math.Sin(deltaPhi/2) +
		math.Cos(phi1)*math.Cos(phi2)*math.Sin(deltaLambda/2)*math.Sin(deltaLambda/2)
	return earthRadiusMeters * 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
}

// giải phóng ram
func (match *Match) removeInactiveDrivers(now time.Time) {
	if !match.lastCleanup.IsZero() && now.Sub(match.lastCleanup) < match.inactivityTimeout {
		return
	}
	for driverID, trace := range match.tracesByDriver {
		if now.Sub(trace.lastSeen) >= match.inactivityTimeout {
			match.resolveEvents(trace.points)
			delete(match.tracesByDriver, driverID)
			delete(match.driverAnchors, driverID)
			if match.metrics != nil {
				match.metrics.matchInactiveDriversRemoved.Add(1)
				match.metrics.matchPointsDroppedInactive.Add(uint64(len(trace.points)))
				match.metrics.matchBufferedDrivers.Add(-1)
				match.metrics.matchBufferedPoints.Add(-int64(len(trace.points)))
			}
		}
	}
	match.lastCleanup = now
}

func matchedObservationKey(observation MatchedObservation) []byte {
	if observation.TraversalKey == nil {
		return []byte(observation.DriverID)
	}
	return []byte(observation.GraphVersion + ":" + strconv.FormatInt(*observation.TraversalKey, 10))
}
