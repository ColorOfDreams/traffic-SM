package ui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/location"
)

const (
	defaultE2EDriverCount           = 5
	maxE2EDriverCount               = 60
	maxE2ESamples                   = 12
	maxE2EDebugDecisions            = 200
	e2eCongestionMinimumDriverCount = 15
	e2eRunLifetime                  = 30 * time.Minute
)

type E2ETestHandler struct {
	producer         location.EventProducer
	store            TileStore
	collections      map[string]string
	defaultCity      string
	graphVersion     string
	congestionWindow time.Duration
	updateInterval   time.Duration

	mu          sync.RWMutex
	runs        map[string]*e2eRun
	driverToRun map[string]string
	sequence    atomic.Uint64
}

type e2eRun struct {
	id                    string
	city                  string
	collection            string
	startedAt             time.Time
	driverCount           int
	preserveSourceDrivers bool
	driverIDs             []string
	vehicleTypes          []string
	expectedTraversalKey  *int64
	sourceRows            int
	validSourceRows       int
	rejectedRows          int
	eventTimeShift        time.Duration
	uploadedRows          int
	expectedMatchedRows   int
	rawPublished          int
	rawPublishFailed      int
	traceCount            int
	droppedTraceCount     int
	droppedPointCount     int
	matchedMessages       int
	matchedPointCount     int
	rawSamples            []location.CanonicalEvent
	matchedSamples        []location.MatchedObservation
	traversalCounts       map[int64]int
	stationaryCounts      map[int64]int
	inputDecisions        []location.CSVDecision
}

type E2ERunResponse struct {
	RunID      string             `json:"run_id"`
	Status     string             `json:"status"`
	StartedAt  time.Time          `json:"started_at"`
	DriverIDs  []string           `json:"driver_ids"`
	Stages     []E2EStageResponse `json:"stages"`
	Tile38     map[string]any     `json:"tile38,omitempty"`
	DebugTrace *E2EDebugTrace     `json:"debug_trace,omitempty"`
	NextPollMS int64              `json:"next_poll_ms,omitempty"`
}

type E2EDebugTrace struct {
	InputDecisions []location.CSVDecision `json:"input_decisions"`
}

type E2EStageResponse struct {
	Key         string `json:"key"`
	Title       string `json:"title"`
	Status      string `json:"status"`
	Description string `json:"description"`
	Count       int    `json:"count,omitempty"`
	Expected    int    `json:"expected,omitempty"`
	Details     any    `json:"details,omitempty"`
}

type e2ePublishTracker struct {
	waitGroup sync.WaitGroup
	published atomic.Int64
	failed    atomic.Int64
}

func NewE2ETestHandler(
	producer location.EventProducer,
	store TileStore,
	collections map[string]string,
	defaultCity string,
	graphVersion string,
	congestionWindow time.Duration,
	updateInterval time.Duration,
) *E2ETestHandler {
	return &E2ETestHandler{
		producer: producer, store: store, collections: collections, defaultCity: defaultCity,
		graphVersion: graphVersion, congestionWindow: congestionWindow, updateInterval: updateInterval,
		runs:        make(map[string]*e2eRun),
		driverToRun: make(map[string]string),
	}
}

func (handler *E2ETestHandler) CreateRun(responseWriter http.ResponseWriter, request *http.Request) {
	if handler.producer == nil {
		writeJSON(responseWriter, http.StatusServiceUnavailable, ErrorResponse{
			Code: "e2e_unavailable", Message: "the production GPS publisher is not configured",
		})
		return
	}
	driverCount, err := queryInt(request, "driver_count", defaultE2EDriverCount, 1, maxE2EDriverCount)
	if err != nil {
		writeJSON(responseWriter, http.StatusBadRequest, ErrorResponse{Code: "invalid_driver_count", Message: err.Error()})
		return
	}
	preserveSourceDrivers, err := queryBool(request, "preserve_source_drivers", false)
	if err != nil {
		writeJSON(responseWriter, http.StatusBadRequest, ErrorResponse{Code: "invalid_preserve_source_drivers", Message: err.Error()})
		return
	}
	city := strings.TrimSpace(request.URL.Query().Get("city"))
	if city == "" {
		city = handler.defaultCity
	}
	collection, ok := handler.collections[city]
	if !ok {
		writeJSON(responseWriter, http.StatusBadRequest, ErrorResponse{Code: "invalid_city", Message: "unknown city " + city})
		return
	}
	expectedTraversalKey, err := optionalInt64(request.URL.Query().Get("expected_traversal_key"))
	if err != nil {
		writeJSON(responseWriter, http.StatusBadRequest, ErrorResponse{Code: "invalid_traversal_key", Message: err.Error()})
		return
	}

	request.Body = http.MaxBytesReader(responseWriter, request.Body, 10<<20)
	var sourceEvents []location.CanonicalEvent
	var inputDecisions []location.CSVDecision
	stats, inputError := location.ProcessCSVWithDecisions(request.Body, func(event location.CanonicalEvent) {
		sourceEvents = append(sourceEvents, event)
	}, func(decision location.CSVDecision) {
		if len(inputDecisions) < maxE2EDebugDecisions {
			inputDecisions = append(inputDecisions, decision)
		}
	})
	if inputError != nil {
		writeJSON(responseWriter, http.StatusBadRequest, map[string]any{
			"code": inputError.Code, "message": inputError.Message, "row": inputError.Row,
		})
		return
	}
	if len(sourceEvents) == 0 {
		writeJSON(responseWriter, http.StatusUnprocessableEntity, ErrorResponse{
			Code: "all_records_rejected", Message: "all GPS records failed canonical validation",
		})
		return
	}

	now := time.Now().UTC()
	eventTimeShift := rebaseRecordedAt(sourceEvents, now)
	vehicleTypeSet := make(map[string]struct{}, 2)
	for _, event := range sourceEvents {
		if event.VehicleType != nil {
			vehicleTypeSet[*event.VehicleType] = struct{}{}
		}
	}
	vehicleTypes := make([]string, 0, len(vehicleTypeSet))
	for vehicleType := range vehicleTypeSet {
		vehicleTypes = append(vehicleTypes, vehicleType)
	}
	sort.Strings(vehicleTypes)
	runID := fmt.Sprintf("e2e-%s-%03d", now.Format("20060102-150405"), handler.sequence.Add(1)%1000)
	if preserveSourceDrivers {
		driverCount = countSourceDrivers(sourceEvents)
		if driverCount > maxE2EDriverCount {
			writeJSON(responseWriter, http.StatusBadRequest, ErrorResponse{
				Code: "too_many_source_drivers", Message: fmt.Sprintf("source CSV must contain at most %d drivers", maxE2EDriverCount),
			})
			return
		}
	}
	run := &e2eRun{
		id: runID, city: city, collection: collection, startedAt: now, driverCount: driverCount,
		preserveSourceDrivers: preserveSourceDrivers,
		vehicleTypes:          vehicleTypes,
		expectedTraversalKey:  expectedTraversalKey, sourceRows: stats.Received,
		validSourceRows: len(sourceEvents), rejectedRows: stats.Rejected, eventTimeShift: eventTimeShift,
		traversalCounts:  make(map[int64]int),
		stationaryCounts: make(map[int64]int),
		inputDecisions:   inputDecisions,
	}
	events := buildE2EEvents(run, sourceEvents, preserveSourceDrivers)
	run.uploadedRows = len(events)
	run.expectedMatchedRows = expectedE2EMatchedRows(events)
	handler.register(run)

	tracker := &e2ePublishTracker{}
	for _, event := range events {
		tracker.waitGroup.Add(1)
		handler.producer.Produce(request.Context(), event, func(produceErr error) {
			if produceErr == nil {
				tracker.published.Add(1)
			} else {
				tracker.failed.Add(1)
			}
			tracker.waitGroup.Done()
		})
	}
	tracker.waitGroup.Wait()
	handler.mu.Lock()
	run.rawPublished = int(tracker.published.Load())
	run.rawPublishFailed = int(tracker.failed.Load())
	handler.mu.Unlock()

	status := http.StatusAccepted
	if run.rawPublishFailed > 0 {
		status = http.StatusServiceUnavailable
	}
	response := handler.snapshot(runID)
	writeJSON(responseWriter, status, response)
}

func (handler *E2ETestHandler) GetRun(responseWriter http.ResponseWriter, request *http.Request) {
	runID := request.PathValue("runID")
	handler.cleanup(time.Now())
	handler.mu.RLock()
	_, ok := handler.runs[runID]
	handler.mu.RUnlock()
	if !ok {
		writeJSON(responseWriter, http.StatusNotFound, ErrorResponse{Code: "run_not_found", Message: "E2E run was not found or expired"})
		return
	}
	writeJSON(responseWriter, http.StatusOK, handler.snapshot(runID))
}

func (handler *E2ETestHandler) Matched(trace location.Trace, observations []location.MatchedObservation, _ time.Duration) {
	handler.mu.Lock()
	defer handler.mu.Unlock()
	run := handler.runForDriverLocked(trace.DriverID)
	if run == nil {
		return
	}
	run.traceCount++
	run.matchedMessages += len(observations)
	for _, observation := range observations {
		if observation.Matched {
			run.matchedPointCount++
		}
		if observation.TraversalKey != nil {
			run.traversalCounts[*observation.TraversalKey]++
			if observation.Speed != nil && *observation.Speed == 0 {
				run.stationaryCounts[*observation.TraversalKey]++
			}
		}
		if len(run.matchedSamples) < maxE2ESamples {
			run.matchedSamples = append(run.matchedSamples, observation)
		}
	}
}

func (handler *E2ETestHandler) Dropped(driverID string, pointCount int, _ string) {
	handler.mu.Lock()
	defer handler.mu.Unlock()
	if run := handler.runForDriverLocked(driverID); run != nil {
		run.droppedTraceCount++
		run.droppedPointCount += pointCount
	}
}

func (handler *E2ETestHandler) register(run *e2eRun) {
	handler.mu.Lock()
	defer handler.mu.Unlock()
	handler.cleanupLocked(time.Now())
	handler.runs[run.id] = run
	for _, driverID := range run.driverIDs {
		handler.driverToRun[driverID] = run.id
	}
}

func (handler *E2ETestHandler) runForDriverLocked(driverID string) *e2eRun {
	runID := handler.driverToRun[driverID]
	return handler.runs[runID]
}

func (handler *E2ETestHandler) cleanup(now time.Time) {
	handler.mu.Lock()
	defer handler.mu.Unlock()
	handler.cleanupLocked(now)
}

func (handler *E2ETestHandler) cleanupLocked(now time.Time) {
	for runID, run := range handler.runs {
		if now.Sub(run.startedAt) <= e2eRunLifetime {
			continue
		}
		for _, driverID := range run.driverIDs {
			delete(handler.driverToRun, driverID)
		}
		delete(handler.runs, runID)
	}
}

func (handler *E2ETestHandler) snapshot(runID string) E2ERunResponse {
	handler.mu.RLock()
	run := handler.runs[runID]
	if run == nil {
		handler.mu.RUnlock()
		return E2ERunResponse{RunID: runID, Status: "not_found"}
	}
	copyRun := *run
	copyRun.driverIDs = append([]string(nil), run.driverIDs...)
	copyRun.vehicleTypes = append([]string(nil), run.vehicleTypes...)
	copyRun.rawSamples = append([]location.CanonicalEvent(nil), run.rawSamples...)
	copyRun.matchedSamples = append([]location.MatchedObservation(nil), run.matchedSamples...)
	copyRun.traversalCounts = cloneCounts(run.traversalCounts)
	copyRun.stationaryCounts = cloneCounts(run.stationaryCounts)
	copyRun.inputDecisions = append([]location.CSVDecision(nil), run.inputDecisions...)
	handler.mu.RUnlock()

	traversalKey := copyRun.expectedTraversalKey
	if traversalKey == nil {
		traversalKey = mostFrequentKey(copyRun.stationaryCounts)
		if traversalKey == nil {
			traversalKey = mostFrequentKey(copyRun.traversalCounts)
		}
	}
	tileFields, tileFresh := handler.readTile38(copyRun, traversalKey)
	expectedRawMessages := copyRun.uploadedRows
	expectedMatchedMessages := copyRun.expectedMatchedRows
	resolvedMatchingMessages := copyRun.matchedMessages + copyRun.droppedPointCount
	expectedPublishedMessages := max(0, expectedMatchedMessages-copyRun.droppedPointCount)
	rawStatus := stageStatus(copyRun.rawPublished, expectedRawMessages, copyRun.rawPublishFailed > 0)
	matchedStatus := stageStatus(resolvedMatchingMessages, expectedMatchedMessages, false)
	congestionStatus := "waiting"
	status := "running"
	if tileFresh {
		congestionStatus = "complete"
		status = "complete"
	} else if copyRun.rawPublishFailed > 0 {
		status = "failed"
	}

	keyDetails := map[string]any{"counts_by_traversal": sortedCounts(copyRun.traversalCounts)}
	if traversalKey != nil {
		keyDetails["selected_traversal_key"] = *traversalKey
	}
	stages := []E2EStageResponse{
		{Key: "input", Title: "1. CSV input và canonical validation", Status: "complete", Count: copyRun.validSourceRows, Expected: copyRun.sourceRows,
			Description: "Đọc CSV thật, kiểm tra schema rồi dịch toàn bộ recorded_at cùng một lượng để kết thúc tại thời điểm chạy; khoảng cách thời gian trong fixture được giữ nguyên.",
			Details: map[string]any{
				"source_rows": copyRun.sourceRows, "valid_rows": copyRun.validSourceRows,
				"rejected_rows": copyRun.rejectedRows, "driver_count": copyRun.driverCount,
				"event_time_rebased": true, "event_time_shift_seconds": copyRun.eventTimeShift.Seconds(),
			}},
		{Key: "kafka_raw", Title: "2. Kafka gps.raw.v2", Status: rawStatus, Count: copyRun.rawPublished, Expected: expectedRawMessages,
			Description: "CanonicalEvent đã được Kafka xác nhận ghi thành công; đây là đầu vào thật của matcher.",
			Details:     map[string]any{"publish_failed": copyRun.rawPublishFailed, "samples": copyRun.rawSamples}},
		{Key: "map_matching", Title: "3. Buffer trace và GraphHopper", Status: matchedStatus, Count: resolvedMatchingMessages, Expected: expectedMatchedMessages,
			Description: "Matcher gom điểm theo driver, giữ overlap, gọi GraphHopper và áp dụng stationary anchor khi đủ điều kiện.",
			Details: map[string]any{
				"trace_count": copyRun.traceCount, "dropped_trace_count": copyRun.droppedTraceCount,
				"dropped_point_count": copyRun.droppedPointCount, "matched_points": copyRun.matchedPointCount,
			}},
		{Key: "kafka_matched", Title: "4. Kafka gps.matched.v2", Status: matchedStatus, Count: copyRun.matchedMessages, Expected: expectedPublishedMessages,
			Description: "Chỉ tăng bộ đếm sau khi ProduceSync ghi MatchedObservation thành công.",
			Details:     map[string]any{"samples": copyRun.matchedSamples, "traversals": keyDetails}},
		{Key: "congestion", Title: "5. Cửa sổ tính tắc nghẽn", Status: congestionStatus,
			Description: fmt.Sprintf("Consumer dùng event-time window %s; màn demo có thể tính cửa sổ hiện tại ngay sau khi Kafka matched hoàn tất. Nhịp production vẫn là %s.", handler.congestionWindow, handler.updateInterval),
			Details: map[string]any{
				"minimum_driver_count": e2eCongestionMinimumDriverCount, "window_seconds": int(handler.congestionWindow.Seconds()),
				"update_interval_seconds": int(handler.updateInterval.Seconds()),
				"aggregation_method":      "5m_driver_block_transition_asymmetric_smoothing",
				"vehicle_types":           copyRun.vehicleTypes,
			}},
		{Key: "tile38", Title: "6. Tile38 traffic fields", Status: congestionStatus,
			Description: "Hoàn thành khi object đúng traversal có updated_at mới hơn lúc run bắt đầu.", Details: tileFields},
	}
	return E2ERunResponse{
		RunID: copyRun.id, Status: status, StartedAt: copyRun.startedAt, DriverIDs: copyRun.driverIDs,
		Stages: stages, Tile38: tileFields,
		DebugTrace: &E2EDebugTrace{InputDecisions: copyRun.inputDecisions}, NextPollMS: 250,
	}
}

func rebaseRecordedAt(events []location.CanonicalEvent, targetEnd time.Time) time.Duration {
	if len(events) == 0 {
		return 0
	}
	latest := events[0].RecordedAt
	for _, event := range events[1:] {
		if event.RecordedAt.After(latest) {
			latest = event.RecordedAt
		}
	}
	shift := targetEnd.Sub(latest)
	for index := range events {
		events[index].RecordedAt = events[index].RecordedAt.Add(shift)
	}
	return shift
}

func (handler *E2ETestHandler) readTile38(run e2eRun, traversalKey *int64) (map[string]any, bool) {
	if handler.store == nil || traversalKey == nil {
		return nil, false
	}
	objectID := location.EdgeObjectID(handler.graphVersion, *traversalKey)
	response, err := handler.store.Do("GET", run.collection, objectID, "WITHFIELDS")
	if err != nil {
		return map[string]any{"object_id": objectID, "error": err.Error()}, false
	}
	var decoded struct {
		OK     bool           `json:"ok"`
		Fields map[string]any `json:"fields"`
	}
	if err := json.Unmarshal([]byte(response), &decoded); err != nil || !decoded.OK {
		return map[string]any{"object_id": objectID, "error": "Tile38 object is not available yet"}, false
	}
	fields := decoded.Fields
	if fields == nil {
		fields = make(map[string]any)
	}
	fields["object_id"] = objectID
	fields["collection"] = run.collection
	updatedAt := numberAsInt64(fields["updated_at"])
	driverCount := numberAsInt64(fields["driver_count"])
	if updatedAt >= run.startedAt.UnixMilli() && driverCount >= int64(run.driverCount) {
		return fields, true
	}
	for _, vehicleType := range run.vehicleTypes {
		vehicleUpdatedAt := numberAsInt64(fields[vehicleType+"_updated_at"])
		dataSufficient := numberAsInt64(fields[vehicleType+"_data_sufficient"])
		if vehicleUpdatedAt >= run.startedAt.UnixMilli() && dataSufficient == 1 {
			return fields, true
		}
	}
	return fields, false
}

func queryInt(request *http.Request, name string, fallback, minimum, maximum int) (int, error) {
	raw := strings.TrimSpace(request.URL.Query().Get(name))
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < minimum || value > maximum {
		return 0, fmt.Errorf("%s must be between %d and %d", name, minimum, maximum)
	}
	return value, nil
}

func queryBool(request *http.Request, name string, fallback bool) (bool, error) {
	raw := strings.TrimSpace(request.URL.Query().Get(name))
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("%s must be true or false", name)
	}
	return value, nil
}

func countSourceDrivers(events []location.CanonicalEvent) int {
	driverIDs := make(map[string]struct{}, len(events))
	for _, event := range events {
		driverIDs[event.DriverID] = struct{}{}
	}
	return len(driverIDs)
}

func expectedE2EMatchedRows(events []location.CanonicalEvent) int {
	gate := location.NewTripGateStore()
	count := 0
	for _, event := range events {
		action := gate.Handle(event, nil)
		for _, emitted := range action.Events {
			if emitted.MatchingCandidate {
				count++
			}
		}
	}
	return count
}

func buildE2EEvents(run *e2eRun, sourceEvents []location.CanonicalEvent, preserveSourceDrivers bool) []location.CanonicalEvent {
	if !preserveSourceDrivers {
		events := make([]location.CanonicalEvent, 0, len(sourceEvents)*run.driverCount)
		for driverIndex := 1; driverIndex <= run.driverCount; driverIndex++ {
			driverID := fmt.Sprintf("%s-d%02d", run.id, driverIndex)
			run.driverIDs = append(run.driverIDs, driverID)
			for _, sourceEvent := range sourceEvents {
				event := sourceEvent
				event.DriverID = driverID
				events = append(events, event)
				if len(run.rawSamples) < maxE2ESamples {
					run.rawSamples = append(run.rawSamples, event)
				}
			}
		}
		return appendE2ETripClosures(run, events)
	}

	driverIDs := make(map[string]string, run.driverCount)
	events := make([]location.CanonicalEvent, 0, len(sourceEvents))
	for _, sourceEvent := range sourceEvents {
		driverID, ok := driverIDs[sourceEvent.DriverID]
		if !ok {
			driverID = run.id + "-" + sourceEvent.DriverID
			driverIDs[sourceEvent.DriverID] = driverID
			run.driverIDs = append(run.driverIDs, driverID)
		}
		event := sourceEvent
		event.DriverID = driverID
		events = append(events, event)
		if len(run.rawSamples) < maxE2ESamples {
			run.rawSamples = append(run.rawSamples, event)
		}
	}
	return appendE2ETripClosures(run, events)
}

func appendE2ETripClosures(run *e2eRun, events []location.CanonicalEvent) []location.CanonicalEvent {
	lastByDriver := make(map[string]location.CanonicalEvent, len(run.driverIDs))
	for _, event := range events {
		lastByDriver[event.DriverID] = event
	}
	for _, driverID := range run.driverIDs {
		last, ok := lastByDriver[driverID]
		if !ok || !strings.EqualFold(strings.TrimSpace(last.Status), "IN TRIP") {
			continue
		}
		closure := last
		closure.RecordedAt = last.RecordedAt.Add(time.Millisecond)
		closure.Status = "ONLINE"
		closure.MatchingCandidate = false
		closure.LifecycleControl = true
		closure.SpeedObservationCandidate = false
		events = append(events, closure)
	}
	return events
}

func optionalInt64(raw string) (*int64, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	value, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || value <= 0 {
		return nil, fmt.Errorf("expected_traversal_key must be a positive integer")
	}
	return &value, nil
}

func stageStatus(count, expected int, failed bool) string {
	if failed {
		return "failed"
	}
	if expected > 0 && count >= expected {
		return "complete"
	}
	if count > 0 {
		return "processing"
	}
	return "waiting"
}

func cloneCounts(source map[int64]int) map[int64]int {
	result := make(map[int64]int, len(source))
	for key, count := range source {
		result[key] = count
	}
	return result
}

func mostFrequentKey(counts map[int64]int) *int64 {
	var selected int64
	maximum := 0
	for key, count := range counts {
		if count > maximum || count == maximum && key < selected {
			selected, maximum = key, count
		}
	}
	if maximum == 0 {
		return nil
	}
	return &selected
}

func sortedCounts(counts map[int64]int) []map[string]any {
	keys := make([]int64, 0, len(counts))
	for key := range counts {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(left, right int) bool { return counts[keys[left]] > counts[keys[right]] })
	result := make([]map[string]any, 0, len(keys))
	for _, key := range keys {
		result = append(result, map[string]any{"traversal_key": key, "count": counts[key]})
	}
	return result
}

func numberAsInt64(value any) int64 {
	switch number := value.(type) {
	case float64:
		return int64(number)
	case json.Number:
		result, _ := number.Int64()
		return result
	case string:
		result, _ := strconv.ParseInt(number, 10, 64)
		return result
	default:
		return 0
	}
}

var _ location.MatchResultSink = (*E2ETestHandler)(nil)
