package location

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

type tileStoreStub struct {
	errors    []error
	calls     int
	arguments [][]string
}

func TestNewCongestionRequiresFixedFiveMinuteContract(t *testing.T) {
	for _, config := range []CongestionConfig{
		{Window: 3 * time.Minute, UpdateInterval: 3 * time.Minute},
		{Window: 5 * time.Minute, UpdateInterval: time.Minute},
	} {
		if _, err := NewCongestion(config, &tileStoreStub{}, NewPerformanceMetrics()); err == nil {
			t.Fatalf("config=%+v, want fixed-window validation error", config)
		}
	}
}

func (store *tileStoreStub) Do(arguments ...string) (string, error) {
	store.arguments = append(store.arguments, append([]string(nil), arguments...))
	var err error
	if store.calls < len(store.errors) {
		err = store.errors[store.calls]
	}
	store.calls++
	return "", err
}

func TestTrackPendingKeepsOnlyLatestOffsetPerPartition(t *testing.T) {
	congestion := &Congestion{}
	records := []*kgo.Record{
		{Topic: "gps.matched.v2", Partition: 0, Offset: 10},
		{Topic: "gps.matched.v2", Partition: 0, Offset: 12},
		{Topic: "gps.matched.v2", Partition: 0, Offset: 11},
		{Topic: "gps.matched.v2", Partition: 1, Offset: 7},
	}
	for _, record := range records {
		congestion.trackPending(record)
	}

	if congestion.pendingCount != len(records) {
		t.Fatalf("pending count=%d, want %d", congestion.pendingCount, len(records))
	}
	if len(congestion.pending) != 2 {
		t.Fatalf("retained records=%d, want one per partition", len(congestion.pending))
	}
	partitionZero := congestion.pending[congestionTopicPartition{topic: "gps.matched.v2", partition: 0}]
	if partitionZero == nil || partitionZero.Offset != 12 {
		t.Fatalf("partition 0 latest record=%+v, want offset 12", partitionZero)
	}
}

func TestBuildCongestionSafeCommitPlansStopsBeforeActiveAccumulator(t *testing.T) {
	partitionZero := congestionTopicPartition{topic: "gps.matched.v2", partition: 0}
	partitionOne := congestionTopicPartition{topic: "gps.matched.v2", partition: 1}
	plans := buildCongestionSafeCommitPlans(
		map[congestionTopicPartition]*kgo.Record{
			partitionZero: {Topic: partitionZero.topic, Partition: partitionZero.partition, Offset: 20},
			partitionOne:  {Topic: partitionOne.topic, Partition: partitionOne.partition, Offset: 9},
		},
		map[congestionTopicPartition]int64{partitionZero: 10, partitionOne: 7},
		map[congestionTopicPartition]int64{partitionZero: 15},
	)
	got := make(map[congestionTopicPartition]congestionOffsetCommitPlan, len(plans))
	for _, plan := range plans {
		got[plan.key] = plan
	}
	if plan := got[partitionZero]; plan.safeOffset != 14 || plan.count != 5 {
		t.Fatalf("partition zero plan=%+v, want safe offset 14 and count 5", plan)
	}
	if plan := got[partitionOne]; plan.safeOffset != 9 || plan.count != 3 {
		t.Fatalf("partition one plan=%+v, want safe offset 9 and count 3", plan)
	}
}

func TestBuildCongestionSafeCommitPlansKeepsFirstActiveRecordUncommitted(t *testing.T) {
	partition := congestionTopicPartition{topic: "gps.matched.v2", partition: 0}
	plans := buildCongestionSafeCommitPlans(
		map[congestionTopicPartition]*kgo.Record{partition: {Offset: 20}},
		map[congestionTopicPartition]int64{partition: 10},
		map[congestionTopicPartition]int64{partition: 10},
	)
	if len(plans) != 0 {
		t.Fatalf("plans=%+v, want no commit while the first pending record is active", plans)
	}
}

func TestCongestionFinalizationUsesNinetySecondGrace(t *testing.T) {
	windowStart := time.Date(2026, 8, 12, 10, 0, 0, 0, time.UTC)
	windowEnd := windowStart.Add(5 * time.Minute)
	if got := latestFinalizableCongestionWindowStart(windowEnd.Add(89*time.Second), 5*time.Minute); !got.Equal(windowStart.Add(-5 * time.Minute)) {
		t.Fatalf("finalizable window before grace=%s", got)
	}
	if got := latestFinalizableCongestionWindowStart(windowEnd.Add(90*time.Second), 5*time.Minute); !got.Equal(windowStart) {
		t.Fatalf("finalizable window at grace=%s, want %s", got, windowStart)
	}
	if got := nextCongestionFinalization(windowStart.Add(2*time.Minute), 5*time.Minute); !got.Equal(windowEnd.Add(90 * time.Second)) {
		t.Fatalf("next finalization=%s, want %s", got, windowEnd.Add(90*time.Second))
	}
}

func TestFlushContinuesWhenEdgeExistsInAnotherCollection(t *testing.T) {
	store := &tileStoreStub{errors: []error{errors.New("read Tile38 response: ERR id not found"), nil}}
	metrics := NewPerformanceMetrics()
	congestion := congestionWithOneBucket(store, metrics)

	if err := congestion.flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	snapshot := metrics.Snapshot().Congestion
	if snapshot.Tile38Updates != 1 || snapshot.Tile38MissingEdges != 0 || snapshot.FlushFailed != 0 {
		t.Fatalf("unexpected metrics: %+v", snapshot)
	}
}

func TestFlushSkipsEdgeMissingFromEveryCollection(t *testing.T) {
	store := &tileStoreStub{errors: []error{
		errors.New("ERR id not found"), errors.New("ERR ID NOT FOUND"),
	}}
	metrics := NewPerformanceMetrics()
	congestion := congestionWithOneBucket(store, metrics)

	if err := congestion.flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	snapshot := metrics.Snapshot().Congestion
	if snapshot.Tile38Updates != 0 || snapshot.Tile38MissingEdges != 1 || snapshot.FlushFailed != 0 {
		t.Fatalf("unexpected metrics: %+v", snapshot)
	}
}

func TestFlushOnRequestRunsInsideWorkerStateOwner(t *testing.T) {
	store := &tileStoreStub{}
	metrics := NewPerformanceMetrics()
	congestion := congestionWithOneBucket(store, metrics)
	congestion.flushRequests = make(chan congestionFlushRequest, 1)
	result := make(chan error, 1)
	congestion.flushRequests <- congestionFlushRequest{result: result}

	flushed, err := congestion.flushOnRequest(context.Background())
	if err != nil || !flushed {
		t.Fatalf("flushed=%v err=%v", flushed, err)
	}
	if requestErr := <-result; requestErr != nil {
		t.Fatal(requestErr)
	}
	if store.calls == 0 || metrics.Snapshot().Congestion.Flushes != 1 {
		t.Fatalf("store calls=%d metrics=%+v", store.calls, metrics.Snapshot().Congestion)
	}
}

func TestDemoFlushPublishesCurrentWindowWithoutFinalizingIt(t *testing.T) {
	store := &tileStoreStub{}
	now := time.Date(2026, 8, 25, 10, 2, 0, 0, time.UTC)
	windowStart := now.Truncate(5 * time.Minute)
	key := congestionKey{graphVersion: "v1", traversalKey: 22}
	congestion := &Congestion{
		store: store, collections: []string{"hanoi"}, metrics: NewPerformanceMetrics(), now: func() time.Time { return now },
		buckets: map[congestionKey]*congestionBucket{
			key: {vehicles: map[string]*vehicleCongestionBucket{
				"bike": testVehicleBucket(windowStart, speedMPS(50), map[string][]float64{
					"bike-1": {speedMPS(5)}, "bike-2": {speedMPS(5)}, "bike-3": {speedMPS(5)},
					"bike-4": {speedMPS(5)}, "bike-5": {speedMPS(5)},
				}),
			}},
		},
		displayStates: make(map[congestionKey]*congestionDisplayState),
		pending:       make(map[congestionTopicPartition]*kgo.Record),
		pendingFirst:  make(map[congestionTopicPartition]int64),
	}

	if err := congestion.flushWindow(context.Background(), windowStart, false); err != nil {
		t.Fatal(err)
	}
	if store.calls != 1 {
		t.Fatalf("Tile38 calls=%d, want 1 current-window update", store.calls)
	}
	if got := argumentAfter(store.arguments[0], "bike_traffic_status"); got != "CONGESTED" {
		t.Fatalf("bike_traffic_status=%q, want CONGESTED", got)
	}
	if congestion.lastFinalizedWindowStart != 0 {
		t.Fatalf("last finalized window=%d, want unchanged", congestion.lastFinalizedWindowStart)
	}
	if congestion.buckets[key].vehicles["bike"].windows[windowStart.Unix()] == nil {
		t.Fatal("demo flush removed the active production window")
	}
}

func TestFlushNowQueuesTheCurrentFiveMinuteWindow(t *testing.T) {
	now := time.Date(2026, 8, 25, 10, 2, 31, 0, time.UTC)
	congestion := &Congestion{
		window:        5 * time.Minute,
		now:           func() time.Time { return now },
		flushRequests: make(chan congestionFlushRequest, 1),
	}
	completed := make(chan error, 1)
	go func() {
		completed <- congestion.FlushNow(context.Background())
	}()

	request := <-congestion.flushRequests
	if request.windowStart == nil || !request.windowStart.Equal(now.Truncate(5*time.Minute)) {
		t.Fatalf("window start=%v, want %s", request.windowStart, now.Truncate(5*time.Minute))
	}
	request.result <- nil
	if err := <-completed; err != nil {
		t.Fatal(err)
	}
}

func TestFlushKeepsLastPublishedVehicleStateWhenDataIsInsufficient(t *testing.T) {
	store := &tileStoreStub{}
	metrics := NewPerformanceMetrics()
	key := congestionKey{graphVersion: "v1", traversalKey: 2}
	congestion := &Congestion{
		store: store, collections: []string{"hanoi"}, metrics: metrics,
		buckets: map[congestionKey]*congestionBucket{
			key: {
				vehicles: map[string]*vehicleCongestionBucket{
					"car":  testVehicleBucket(time.Time{}, speedMPS(50), map[string][]float64{"car-1": {speedMPS(10)}}),
					"bike": testVehicleBucket(time.Time{}, speedMPS(40), map[string][]float64{"bike-1": {speedMPS(10)}, "bike-2": {speedMPS(10)}, "bike-3": {speedMPS(10)}}),
				},
			},
		},
	}
	congestion.publishTrafficStatus(key, "car", "FREE", time.Date(2026, 8, 12, 10, 0, 0, 0, time.UTC))

	if err := congestion.flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if store.calls != 1 {
		t.Fatalf("Tile38 calls=%d, want 1 coverage update", store.calls)
	}
	if got := metrics.Snapshot().Congestion.BucketsFlushed; got != 1 {
		t.Fatalf("flushed buckets=%d, want 1 coverage update", got)
	}
	if state := congestion.displayStates[key]; state != nil {
		t.Fatalf("display state=%+v, want finalized FREE state released from RAM", state)
	}
	if got := argumentAfter(store.arguments[0], "car_traffic_status"); got != "" {
		t.Fatalf("car_traffic_status=%q, want the last published status left unchanged", got)
	}
	if got := argumentAfter(store.arguments[0], "car_data_sufficient"); got != "0" {
		t.Fatalf("car_data_sufficient=%q, want 0", got)
	}
}

func TestFlushPublishesCarWithoutWaitingForBike(t *testing.T) {
	store := &tileStoreStub{errors: []error{nil}}
	key := congestionKey{graphVersion: "v1", traversalKey: 2}
	congestion := &Congestion{
		store: store, collections: []string{"hanoi"}, metrics: NewPerformanceMetrics(),
		buckets: map[congestionKey]*congestionBucket{
			key: {
				vehicles: map[string]*vehicleCongestionBucket{
					"car": testVehicleBucket(time.Time{}, speedMPS(50), map[string][]float64{
						"car-1": {speedMPS(10)}, "car-2": {speedMPS(10)}, "car-3": {speedMPS(10)}, "car-4": {speedMPS(10)}, "car-5": {speedMPS(10)},
					}),
					"bike": testVehicleBucket(time.Time{}, speedMPS(40), map[string][]float64{
						"bike-1": {speedMPS(10)}, "bike-2": {speedMPS(20)}, "bike-3": {speedMPS(20)}, "bike-4": {speedMPS(30)},
					}),
				},
			},
		},
	}
	if err := congestion.flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if store.calls != 1 {
		t.Fatalf("Tile38 calls=%d, want 1", store.calls)
	}
	if got := argumentAfter(store.arguments[0], "car_data_sufficient"); got != "1" {
		t.Fatalf("car_data_sufficient=%q, want 1 with five car drivers", got)
	}
	if got := argumentAfter(store.arguments[0], "bike_data_sufficient"); got != "0" {
		t.Fatalf("bike_data_sufficient=%q, want 0 with four bike drivers", got)
	}
	if got := argumentAfter(store.arguments[0], "bike_traffic_status"); got != "" {
		t.Fatalf("bike_traffic_status=%q, want any existing Tile38 status left unchanged", got)
	}
	if got := argumentAfter(store.arguments[0], "traffic_status"); got != "0" {
		t.Fatalf("legacy traffic_status=%q, want cleared", got)
	}
}

func TestFlushKeepsSufficientVehicleFieldsWhenNextWindowHasNoObservations(t *testing.T) {
	store := &tileStoreStub{errors: []error{nil}}
	key := congestionKey{graphVersion: "v1", traversalKey: 2}
	congestion := &Congestion{
		store: store, collections: []string{"hanoi"}, metrics: NewPerformanceMetrics(),
		buckets: map[congestionKey]*congestionBucket{},
		displayStates: map[congestionKey]*congestionDisplayState{
			key: {
				vehicles: map[string]*congestionStatusState{
					"bike": {publishedStatus: "SLOW", dataSufficient: true},
				},
			},
		},
	}

	if err := congestion.flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if store.calls != 1 {
		t.Fatalf("Tile38 calls=%d, want 1", store.calls)
	}
	if got := argumentAfter(store.arguments[0], "bike_driver_count"); got != "" {
		t.Fatalf("bike_driver_count=%q, want previous sufficient value preserved", got)
	}
	if got := argumentAfter(store.arguments[0], "bike_data_sufficient"); got != "" {
		t.Fatalf("bike_data_sufficient=%q, want previous sufficient value preserved", got)
	}
}

func congestionWithOneBucket(store TileStore, metrics *PerformanceMetrics) *Congestion {
	return &Congestion{
		store: store, collections: []string{"hanoi", "hochiminh"}, metrics: metrics,
		buckets: map[congestionKey]*congestionBucket{
			{graphVersion: "v1", traversalKey: 2}: {
				vehicles: map[string]*vehicleCongestionBucket{
					"car": testVehicleBucket(time.Time{}, speedMPS(50), map[string][]float64{
						"car-1": {speedMPS(30)}, "car-2": {speedMPS(30)}, "car-3": {speedMPS(30)}, "car-4": {speedMPS(30)}, "car-5": {speedMPS(30)},
					}),
					"bike": testVehicleBucket(time.Time{}, speedMPS(30), map[string][]float64{
						"driver-1": {5}, "driver-2": {5}, "driver-3": {5}, "driver-4": {5}, "driver-5": {5},
					}),
				},
			},
		},
	}
}

func TestCalculateBucketCongestionKeepsVehicleTypesSeparate(t *testing.T) {
	windowEnd := time.Date(2026, 8, 12, 10, 5, 0, 0, time.UTC)
	windowStart := windowEnd.Add(-5 * time.Minute)
	bucket := &congestionBucket{vehicles: map[string]*vehicleCongestionBucket{
		"car":  testVehicleBucket(windowStart.Add(time.Minute), speedMPS(50), testDrivers(20, speedMPS(10))),
		"bike": testVehicleBucket(windowStart.Add(time.Minute), speedMPS(40), testDrivers(20, speedMPS(36))),
	}}

	result := calculateBucketCongestion(bucket, windowStart.Unix(), nil, 5*time.Minute)
	if math.Abs(result.vehicles["car"].ratio-0.2) > 1e-9 || result.vehicles["car"].status != "SLOW" {
		t.Fatalf("unexpected car result: %+v", result.vehicles["car"])
	}
	if math.Abs(result.vehicles["bike"].ratio-0.9) > 1e-9 || result.vehicles["bike"].status != "FREE" {
		t.Fatalf("unexpected bike result: %+v", result.vehicles["bike"])
	}
}

func TestCalculateBucketCongestionWeightsRecentObservationMore(t *testing.T) {
	windowEnd := time.Date(2026, 8, 12, 10, 5, 0, 0, time.UTC)
	windowStart := windowEnd.Add(-5 * time.Minute)
	vehicleBucket := testVehicleBucket(windowStart, speedMPS(50), testDrivers(10, 0))
	mergeTestVehicleBucket(vehicleBucket, testVehicleBucket(windowEnd.Add(-30*time.Second), speedMPS(50), testDrivers(6, speedMPS(40))))

	result := calculateBucketCongestion(&congestionBucket{vehicles: map[string]*vehicleCongestionBucket{"car": vehicleBucket}}, windowStart.Unix(), nil, 5*time.Minute).vehicles["car"]
	wantRatio := 0.24
	if math.Abs(result.ratio-wantRatio) > 1e-9 || result.sampleCount != 16 {
		t.Fatalf("recent weighted result=%+v, want ratio %f", result, wantRatio)
	}
}

func TestCongestionDriverCountDoesNotChangeSeverity(t *testing.T) {
	windowEnd := time.Date(2026, 8, 12, 10, 5, 0, 0, time.UTC)
	windowStart := windowEnd.Add(-5 * time.Minute)
	for _, test := range []struct{ drivers int }{{drivers: 5}, {drivers: 20}, {drivers: 60}} {
		vehicleBucket := testVehicleBucket(windowStart.Add(time.Minute), speedMPS(50), testDrivers(test.drivers, 0))
		result := calculateBucketCongestion(&congestionBucket{vehicles: map[string]*vehicleCongestionBucket{"car": vehicleBucket}}, windowStart.Unix(), nil, 5*time.Minute).vehicles["car"]
		if (test.drivers <= congestionExactDriverCapacity && result.driverCount != test.drivers) || result.driverCount < test.drivers-2 || result.driverCount > test.drivers+2 || result.score != 1 || result.status != "CONGESTED" {
			t.Fatalf("drivers=%d result=%+v", test.drivers, result)
		}
	}
}

func TestCongestionWindowRatioAcceptsOneMotorwayBlock(t *testing.T) {
	blockRatios := []float64{1, 1, 1, 0.55}
	blockDrivers := []map[string]struct{}{
		testBlockDrivers("old-0", 4),
		testBlockDrivers("old-1", 4),
		testBlockDrivers("old-2", 4),
		testBlockDrivers("new", 4),
	}

	ratio, transition := congestionWindowRatio(blockRatios, blockDrivers, 15, 1)
	if !transition || math.Abs(ratio-0.55) > 1e-9 {
		t.Fatalf("ratio=%f transition=%t, want 0.55 and true", ratio, transition)
	}
}

func TestCongestionWindowRatioRejectsOnePrimarySignalBlock(t *testing.T) {
	blockRatios := []float64{1, 1, 0.55, 1}
	blockDrivers := []map[string]struct{}{
		testBlockDrivers("free-0", 4),
		testBlockDrivers("free-1", 4),
		testBlockDrivers("signal", 4),
		testBlockDrivers("free-2", 4),
	}

	ratio, transition := congestionWindowRatio(blockRatios, blockDrivers, 15, 2)
	if transition || math.Abs(ratio-0.8875) > 1e-9 {
		t.Fatalf("ratio=%f transition=%t, want 0.8875 and false", ratio, transition)
	}
}

func TestCongestionWindowRatioAcceptsTwoPrimaryCongestedBlocks(t *testing.T) {
	blockRatios := []float64{1, 1, 0.55, 0.45}
	blockDrivers := []map[string]struct{}{
		testBlockDrivers("free-0", 4),
		testBlockDrivers("free-1", 4),
		testBlockDrivers("slow-0", 4),
		testBlockDrivers("slow-1", 4),
	}

	ratio, transition := congestionWindowRatio(blockRatios, blockDrivers, 15, 2)
	if !transition || math.Abs(ratio-0.5) > 1e-9 {
		t.Fatalf("ratio=%f transition=%t, want 0.5 and true", ratio, transition)
	}
}

func TestCongestionTransitionChangeDetectsRelativeDropAtLowRatio(t *testing.T) {
	if !congestionTransitionChange(0.2, 0.05) {
		t.Fatal("0.2 to 0.05 should be a transition despite absolute change below 0.25")
	}
	if congestionTransitionChange(0.2, 0.14) {
		t.Fatal("absolute changes below the minimum should not trigger a transition")
	}
}

func TestCongestionTimestampBlockIndexUsesPingTime(t *testing.T) {
	windowStart := time.Date(2026, 8, 25, 10, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		offset time.Duration
		want   int
	}{
		{offset: 0, want: 0},
		{offset: 74 * time.Second, want: 0},
		{offset: 75 * time.Second, want: 1},
		{offset: 299 * time.Second, want: 3},
	} {
		if got := congestionTimestampBlockIndex(windowStart.Add(test.offset), windowStart, 5*time.Minute, 4); got != test.want {
			t.Fatalf("offset=%s block=%d, want %d", test.offset, got, test.want)
		}
	}
}

func TestFlushFinalizesOnlyTheEligibleEventTimeWindow(t *testing.T) {
	windowStart := time.Date(2026, 8, 12, 10, 0, 0, 0, time.UTC)
	now := windowStart.Add(5*time.Minute + congestionGracePeriod)
	old := windowStart.Add(-time.Second)
	recent := windowStart.Add(4 * time.Minute)
	store := &tileStoreStub{errors: []error{nil}}
	carBucket := testVehicleBucket(old, speedMPS(50), testDrivers(5, 0))
	mergeTestVehicleBucket(carBucket, testVehicleBucket(recent, speedMPS(50), testDrivers(5, speedMPS(30))))
	bikeBucket := testVehicleBucket(old, speedMPS(40), testDrivers(5, 0))
	mergeTestVehicleBucket(bikeBucket, testVehicleBucket(recent, speedMPS(40), testDrivers(5, speedMPS(30))))
	congestion := &Congestion{
		store: store, collections: []string{"hanoi"}, metrics: NewPerformanceMetrics(),
		window: 5 * time.Minute, updateInterval: 5 * time.Minute, now: func() time.Time { return now },
		buckets: map[congestionKey]*congestionBucket{
			{graphVersion: "v1", traversalKey: 2}: {
				vehicles: map[string]*vehicleCongestionBucket{
					"car": carBucket, "bike": bikeBucket,
				},
			},
		},
	}

	if err := congestion.flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := argumentAfter(store.arguments[0], "car_sample_count"); got != "5" {
		t.Fatalf("car_sample_count=%q, want 5 recent samples", got)
	}
	if got := argumentAfter(store.arguments[0], "car_current_speed"); got != strconv.FormatFloat(speedMPS(30), 'f', -1, 64) {
		t.Fatalf("car_current_speed=%q, want 30 km/h", got)
	}
	if got := argumentAfter(store.arguments[0], "window_seconds"); got != "300" {
		t.Fatalf("window_seconds=%q, want 300", got)
	}
	if got := argumentAfter(store.arguments[0], "update_interval_seconds"); got != "300" {
		t.Fatalf("update_interval_seconds=%q, want 300", got)
	}
}

func TestTrafficStatusPublishesEachSufficientResultImmediately(t *testing.T) {
	key := congestionKey{graphVersion: "v1", traversalKey: 2}
	congestion := &Congestion{}
	now := time.Date(2026, 8, 12, 10, 0, 0, 0, time.UTC)

	state := congestion.publishTrafficStatus(key, "car", "FREE", now)
	if state.publishedStatus != "FREE" || !state.dataSufficient {
		t.Fatalf("initial state=%+v, want sufficient FREE", state)
	}
	state = congestion.publishTrafficStatus(key, "car", "CONGESTED", now.Add(5*time.Minute))
	if state.publishedStatus != "CONGESTED" || !state.dataSufficient || state.lastSupportedAt != now.Add(5*time.Minute) {
		t.Fatalf("next state=%+v, want directly published CONGESTED", state)
	}
}

func TestCongestionFallbackWaitsSixMinutesThenDropsEveryThreeMinutes(t *testing.T) {
	startedAt := time.Date(2026, 8, 12, 10, 0, 0, 0, time.UTC)
	state := congestionStatusState{publishedStatus: "CONGESTED", lastSupportedAt: startedAt}
	tests := []struct {
		elapsed  time.Duration
		want     string
		wantStep int
	}{
		{elapsed: 5*time.Minute + 59*time.Second, want: "CONGESTED", wantStep: 0},
		{elapsed: 6 * time.Minute, want: "SLOW", wantStep: 1},
		{elapsed: 8*time.Minute + 59*time.Second, want: "SLOW", wantStep: 1},
		{elapsed: 9 * time.Minute, want: "MODERATE", wantStep: 2},
		{elapsed: 12 * time.Minute, want: "FREE", wantStep: 3},
	}
	for _, test := range tests {
		applyCongestionFallback(&state, startedAt.Add(test.elapsed))
		if state.publishedStatus != test.want || state.fallbackSteps != test.wantStep {
			t.Fatalf("after %s state=%+v, want status=%s step=%d", test.elapsed, state, test.want, test.wantStep)
		}
	}
}

func TestCongestionFallbackDoesNotChangeFree(t *testing.T) {
	startedAt := time.Date(2026, 8, 12, 10, 0, 0, 0, time.UTC)
	state := congestionStatusState{publishedStatus: "FREE", lastSupportedAt: startedAt}
	applyCongestionFallback(&state, startedAt.Add(30*time.Minute))
	if state.publishedStatus != "FREE" {
		t.Fatalf("state=%+v, want FREE", state)
	}
}

func TestCongestionFallbackCatchesUpAfterMissedTicks(t *testing.T) {
	startedAt := time.Date(2026, 8, 12, 10, 0, 0, 0, time.UTC)
	state := congestionStatusState{publishedStatus: "CONGESTED", lastSupportedAt: startedAt}
	applyCongestionFallback(&state, startedAt.Add(12*time.Minute))
	if state.publishedStatus != "FREE" || state.fallbackSteps != 3 {
		t.Fatalf("state=%+v, want three fallback steps applied at once", state)
	}
}

func TestFallbackSchedulerDoesNotChangeInsufficientTraffic(t *testing.T) {
	startedAt := time.Date(2026, 8, 12, 10, 0, 0, 0, time.UTC)
	key := congestionKey{graphVersion: "v1", traversalKey: 2}
	store := &tileStoreStub{}
	congestion := &Congestion{
		store: store, collections: []string{"hanoi"},
		displayStates: map[congestionKey]*congestionDisplayState{
			key: {
				vehicles: map[string]*congestionStatusState{
					"car": {
						publishedStatus: "CONGESTED",
						lastSupportedAt: startedAt,
						dataSufficient:  false,
					},
				},
			},
		},
	}

	if err := congestion.flushDueFallbacks(startedAt.Add(5*time.Minute + 59*time.Second)); err != nil {
		t.Fatal(err)
	}
	if store.calls != 0 {
		t.Fatalf("Tile38 calls=%d before six minutes, want 0", store.calls)
	}
	if err := congestion.flushDueFallbacks(startedAt.Add(6 * time.Minute)); err != nil {
		t.Fatal(err)
	}
	if store.calls != 0 {
		t.Fatalf("Tile38 calls=%d at six minutes, want no fallback writes", store.calls)
	}
}

func TestBikeFallbackSchedulerDoesNotOverwriteSufficientCarState(t *testing.T) {
	startedAt := time.Date(2026, 8, 12, 10, 0, 0, 0, time.UTC)
	key := congestionKey{graphVersion: "v1", traversalKey: 2}
	store := &tileStoreStub{}
	congestion := &Congestion{
		store: store, collections: []string{"hanoi"},
		displayStates: map[congestionKey]*congestionDisplayState{
			key: {
				vehicles: map[string]*congestionStatusState{
					"car": {
						publishedStatus: "FREE", lastSupportedAt: startedAt.Add(5 * time.Minute), dataSufficient: true,
					},
					"bike": {
						publishedStatus: "CONGESTED", lastSupportedAt: startedAt, dataSufficient: false,
					},
				},
			},
		},
	}

	if err := congestion.flushDueFallbacks(startedAt.Add(6 * time.Minute)); err != nil {
		t.Fatal(err)
	}
	if store.calls != 0 {
		t.Fatalf("Tile38 calls=%d, want no fallback writes", store.calls)
	}
	if !congestion.displayStates[key].vehicles["car"].dataSufficient {
		t.Fatal("sufficient car state was changed by bike fallback")
	}
}

func TestCongestionAddDeduplicatesInsideFixedWindowAccumulator(t *testing.T) {
	now := time.Date(2026, 8, 12, 10, 0, 0, 0, time.UTC)
	key := int64(2)
	observation := MatchedObservation{
		GraphVersion: "v1", DriverID: "driver-1", RecordedAt: now, Speed: float64Pointer(speedMPS(20)),
		Status: "IN TRIP", VehicleType: "car", Matched: true, TrafficEligible: true,
		SpeedObservationCandidate: true, TraversalKey: &key, RoadClass: "primary",
	}
	value, err := json.Marshal(observation)
	if err != nil {
		t.Fatal(err)
	}
	congestion := &Congestion{window: 5 * time.Minute, buckets: make(map[congestionKey]*congestionBucket)}
	for range 2 {
		if err := congestion.add(&kgo.Record{Value: value}); err != nil {
			t.Fatal(err)
		}
	}
	bucket := congestion.buckets[congestionKey{graphVersion: "v1", traversalKey: key}]
	if bucket == nil || len(bucket.vehicles["car"].windows) != 1 {
		t.Fatalf("window accumulator was not created: %+v", bucket)
	}
	for _, accumulator := range bucket.vehicles["car"].windows {
		if accumulator.sampleCount != 1 || len(accumulator.drivers) != 1 {
			t.Fatalf("aggregate=%+v, want one observation and one distinct driver", accumulator)
		}
	}
}

func TestCongestionAddAppliesObservationTimeWeightImmediately(t *testing.T) {
	windowStart := time.Date(2026, 8, 12, 10, 0, 0, 0, time.UTC)
	traversalKey := int64(2)
	congestion := &Congestion{
		window: 5 * time.Minute, buckets: make(map[congestionKey]*congestionBucket),
		now: func() time.Time { return windowStart.Add(4 * time.Minute) },
	}
	observations := []MatchedObservation{
		{
			GraphVersion: "v1", DriverID: "driver-1", RecordedAt: windowStart, Speed: float64Pointer(0),
			Status: "IN TRIP", VehicleType: "car", Matched: true, TrafficEligible: true,
			SpeedObservationCandidate: true, TraversalKey: &traversalKey, RoadClass: "primary",
		},
		{
			GraphVersion: "v1", DriverID: "driver-2", RecordedAt: windowStart.Add(4 * time.Minute), Speed: float64Pointer(speedMPS(50)),
			Status: "IN TRIP", VehicleType: "car", Matched: true, TrafficEligible: true,
			SpeedObservationCandidate: true, TraversalKey: &traversalKey, RoadClass: "primary",
		},
	}
	for offset, observation := range observations {
		value, err := json.Marshal(observation)
		if err != nil {
			t.Fatal(err)
		}
		if err := congestion.add(&kgo.Record{Topic: "gps.matched.v2", Partition: 0, Offset: int64(offset), Value: value}); err != nil {
			t.Fatal(err)
		}
	}
	result := calculateBucketCongestion(
		congestion.buckets[congestionKey{graphVersion: "v1", traversalKey: traversalKey}],
		windowStart.Unix(),
		nil,
		5*time.Minute,
	).vehicles["car"]
	if result.ratio != 0 || result.status != "" || result.sampleCount != 1 || result.driverCount != 1 {
		t.Fatalf("insufficient result=%+v, want one valid positive-speed sample and no status", result)
	}
}

func TestCongestionColdStartReferenceSpeeds(t *testing.T) {
	tests := []struct {
		vehicleType   string
		roadClass     string
		roadClassLink bool
		wantKMH       float64
		wantOK        bool
	}{
		{vehicleType: "car", roadClass: "motorway", wantKMH: 80, wantOK: true},
		{vehicleType: "car", roadClass: "motorway", roadClassLink: true, wantKMH: 40, wantOK: true},
		{vehicleType: "bike", roadClass: "motorway", wantKMH: 80, wantOK: true},
		{vehicleType: "bike", roadClass: "motorway", roadClassLink: true, wantKMH: 40, wantOK: true},
		{vehicleType: "car", roadClass: "trunk", wantKMH: 60, wantOK: true},
		{vehicleType: "car", roadClass: "trunk", roadClassLink: true, wantKMH: 30, wantOK: true},
		{vehicleType: "bike", roadClass: "trunk", wantKMH: 60, wantOK: true},
		{vehicleType: "bike", roadClass: "trunk", roadClassLink: true, wantKMH: 30, wantOK: true},
		{vehicleType: "car", roadClass: "primary", wantKMH: 50, wantOK: true},
		{vehicleType: "car", roadClass: "primary", roadClassLink: true, wantKMH: 25, wantOK: true},
		{vehicleType: "bike", roadClass: "primary", wantKMH: 50, wantOK: true},
		{vehicleType: "bike", roadClass: "primary", roadClassLink: true, wantKMH: 25, wantOK: true},
		{vehicleType: "car", roadClass: "secondary", wantKMH: 40, wantOK: true},
		{vehicleType: "car", roadClass: "secondary", roadClassLink: true, wantKMH: 20, wantOK: true},
		{vehicleType: "bike", roadClass: "secondary", wantKMH: 40, wantOK: true},
		{vehicleType: "bike", roadClass: "secondary", roadClassLink: true, wantKMH: 20, wantOK: true},
		{vehicleType: "car", roadClass: "tertiary", wantKMH: 35, wantOK: true},
		{vehicleType: "car", roadClass: "tertiary", roadClassLink: true, wantKMH: 17.5, wantOK: true},
		{vehicleType: "bike", roadClass: "tertiary", wantKMH: 35, wantOK: true},
		{vehicleType: "bike", roadClass: "tertiary", roadClassLink: true, wantKMH: 17.5, wantOK: true},
	}

	for _, test := range tests {
		got, ok := congestionColdStartReferenceSpeed(test.vehicleType, test.roadClass, test.roadClassLink)
		if ok != test.wantOK || (ok && math.Abs(got-speedMPS(test.wantKMH)) > 1e-9) {
			t.Fatalf(
				"reference speed for vehicle=%s road_class=%s link=%t: got=%f ok=%t, want=%f ok=%t",
				test.vehicleType, test.roadClass, test.roadClassLink, got, ok, speedMPS(test.wantKMH), test.wantOK,
			)
		}
	}
}

func TestCongestionAddIgnoresObservationWithoutColdStartReference(t *testing.T) {
	metrics := NewPerformanceMetrics()
	congestion := &Congestion{buckets: make(map[congestionKey]*congestionBucket), metrics: metrics}
	traversalKey := int64(2)
	observations := []MatchedObservation{
		{Matched: true, TrafficEligible: true, SpeedObservationCandidate: true, RecordedAt: time.Now().UTC(), Speed: float64Pointer(1), Status: "IN TRIP", VehicleType: "car", TraversalKey: &traversalKey},
		{Matched: true, TrafficEligible: true, SpeedObservationCandidate: true, RecordedAt: time.Now().UTC(), Speed: float64Pointer(1), Status: "IN TRIP", VehicleType: "bike", TraversalKey: &traversalKey, RoadClass: "motorway"},
	}
	for _, observation := range observations {
		value, err := json.Marshal(observation)
		if err != nil {
			t.Fatal(err)
		}
		if err := congestion.add(&kgo.Record{Value: value}); err != nil {
			t.Fatal(err)
		}
	}

	snapshot := metrics.Snapshot().Congestion
	if snapshot.IgnoredReferenceSpeed != 1 || snapshot.Used != 1 || len(congestion.buckets) != 1 {
		t.Fatalf("unexpected congestion state: metrics=%+v buckets=%d", snapshot, len(congestion.buckets))
	}
}

func TestCongestionIgnoresNonCandidateSpeedObservation(t *testing.T) {
	metrics := NewPerformanceMetrics()
	traversalKey := int64(2)
	speed := speedMPS(20)
	observation := MatchedObservation{
		GraphVersion: "v1", DriverID: "driver-1", RecordedAt: time.Now().UTC(), Speed: &speed,
		Status: "IN TRIP", VehicleType: "car", Matched: true, TrafficEligible: true,
		SpeedObservationCandidate: false, TraversalKey: &traversalKey, RoadClass: "primary",
	}
	value, err := json.Marshal(observation)
	if err != nil {
		t.Fatal(err)
	}
	congestion := &Congestion{buckets: make(map[congestionKey]*congestionBucket), metrics: metrics}
	if err := congestion.add(&kgo.Record{Value: value}); err != nil {
		t.Fatal(err)
	}
	snapshot := metrics.Snapshot().Congestion
	if snapshot.Consumed != 1 || snapshot.IgnoredSpeed != 1 || snapshot.Used != 0 || len(congestion.buckets) != 0 {
		t.Fatalf("unexpected congestion state: metrics=%+v buckets=%d", snapshot, len(congestion.buckets))
	}
}

func TestCongestionIgnoresOutOfRangeSpeedFromKafka(t *testing.T) {
	metrics := NewPerformanceMetrics()
	traversalKey := int64(2)
	congestion := &Congestion{buckets: make(map[congestionKey]*congestionBucket), metrics: metrics}
	for index, speed := range []float64{-0.1, maxPlausibleSpeedMPS + 0.1} {
		observation := MatchedObservation{
			GraphVersion: "v1", DriverID: fmt.Sprintf("driver-%d", index), RecordedAt: time.Now().UTC(), Speed: &speed,
			Status: "IN TRIP", VehicleType: "car", Matched: true, TrafficEligible: true,
			SpeedObservationCandidate: true, TraversalKey: &traversalKey, RoadClass: "primary",
		}
		value, err := json.Marshal(observation)
		if err != nil {
			t.Fatal(err)
		}
		if err := congestion.add(&kgo.Record{Value: value}); err != nil {
			t.Fatal(err)
		}
	}
	snapshot := metrics.Snapshot().Congestion
	if snapshot.Consumed != 2 || snapshot.IgnoredSpeed != 2 || snapshot.Used != 0 || len(congestion.buckets) != 0 {
		t.Fatalf("unexpected congestion state: metrics=%+v buckets=%d", snapshot, len(congestion.buckets))
	}
}

func TestCongestionStatusUsesSeverityLevels(t *testing.T) {
	tests := []struct {
		score     float64
		wantLevel string
	}{
		{score: 0.29, wantLevel: "FREE"},
		{score: 0.3, wantLevel: "MODERATE"},
		{score: 0.49, wantLevel: "MODERATE"},
		{score: 0.5, wantLevel: "SLOW"},
		{score: 0.79, wantLevel: "SLOW"},
		{score: 0.8, wantLevel: "CONGESTED"},
		{score: 0.81, wantLevel: "CONGESTED"},
	}

	for _, test := range tests {
		if got := congestionStatusForScore(test.score); got != test.wantLevel {
			t.Fatalf("score=%f level=%s, want %s", test.score, got, test.wantLevel)
		}
	}
}

func TestFlushWritesColdStartReferenceSpeed(t *testing.T) {
	store := &tileStoreStub{errors: []error{nil, errors.New("ERR id not found")}}
	congestion := congestionWithOneBucket(store, NewPerformanceMetrics())

	if err := congestion.flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(store.arguments) == 0 {
		t.Fatal("expected a Tile38 FSET call")
	}
	wantBikeReference := strconv.FormatFloat(speedMPS(30), 'f', -1, 64)
	if got := argumentAfter(store.arguments[0], "bike_reference_speed"); got != wantBikeReference {
		t.Fatalf("bike_reference_speed=%s, want %s", got, wantBikeReference)
	}
	if got := argumentAfter(store.arguments[0], "level"); got != "0" {
		t.Fatalf("deprecated level=%q, want zero so Tile38 omits it", got)
	}
	if got := argumentAfter(store.arguments[0], "car_sample_count"); got != "5" {
		t.Fatalf("car_sample_count=%q, want 5", got)
	}
	if got := argumentAfter(store.arguments[0], "aggregation_method"); got != "5m_driver_block_transition_asymmetric_smoothing" {
		t.Fatalf("aggregation_method=%q", got)
	}
	if got := argumentAfter(store.arguments[0], "traffic_status"); got != "0" {
		t.Fatalf("legacy traffic_status=%q, want cleared", got)
	}
	if got := argumentAfter(store.arguments[0], "status_confirmation_count"); got != "0" {
		t.Fatalf("status_confirmation_count=%q, want cleared", got)
	}
	if got := argumentAfter(store.arguments[0], "car_traffic_status"); got != "MODERATE" {
		t.Fatalf("car_traffic_status=%q, want MODERATE from ratio 0.6", got)
	}
	if got := argumentAfter(store.arguments[0], "bike_traffic_status"); got != "MODERATE" {
		t.Fatalf("bike_traffic_status=%q, want MODERATE from ratio 0.6", got)
	}
}

func speedMPS(speedKMH float64) float64 {
	return speedKMH / 3.6
}

func testVehicleBucket(startedAt time.Time, referenceSpeed float64, speedsByDriver map[string][]float64) *vehicleCongestionBucket {
	if startedAt.IsZero() {
		windowStart := latestFinalizableCongestionWindowStart(time.Now().UTC(), 5*time.Minute)
		startedAt = windowStart.Add(time.Minute)
	}
	windowStart := startedAt.Truncate(5 * time.Minute)
	accumulator := &congestionWindowAccumulator{startedAtUnix: windowStart.Unix(), drivers: make(map[string]*congestionDriverVote)}
	for driverID, speeds := range speedsByDriver {
		vote := accumulator.drivers[driverID]
		if vote == nil {
			vote = &congestionDriverVote{blocks: make([]congestionDriverBlockVote, 1)}
			accumulator.drivers[driverID] = vote
		}
		for _, speed := range speeds {
			ratio := min(speed/referenceSpeed, 1)
			vote.blocks[0].ratioSum += ratio
			vote.blocks[0].pingCount++
			accumulator.sampleCount++
		}
	}
	return &vehicleCongestionBucket{
		windows:        map[int64]*congestionWindowAccumulator{accumulator.startedAtUnix: accumulator},
		referenceSpeed: referenceSpeed,
		parameters: congestionClassParameters{
			referenceSpeedMPS: referenceSpeed,
			blockCount:        1,
			minimumDrivers:    5,
		},
	}
}

func mergeTestVehicleBucket(target, source *vehicleCongestionBucket) {
	for startedAt, sourceAccumulator := range source.windows {
		targetAccumulator := target.windows[startedAt]
		if targetAccumulator == nil {
			target.windows[startedAt] = sourceAccumulator
			continue
		}
		targetAccumulator.sampleCount += sourceAccumulator.sampleCount
		targetAccumulator.lateEventCount += sourceAccumulator.lateEventCount
		if targetAccumulator.drivers == nil {
			targetAccumulator.drivers = make(map[string]*congestionDriverVote)
		}
		for driverID, sourceVote := range sourceAccumulator.drivers {
			targetVote := targetAccumulator.drivers[driverID]
			if targetVote == nil {
				targetAccumulator.drivers[driverID] = sourceVote
				continue
			}
			if len(targetVote.blocks) < len(sourceVote.blocks) {
				targetVote.blocks = append(targetVote.blocks, make([]congestionDriverBlockVote, len(sourceVote.blocks)-len(targetVote.blocks))...)
			}
			for blockIndex, sourceBlock := range sourceVote.blocks {
				targetVote.blocks[blockIndex].ratioSum += sourceBlock.ratioSum
				targetVote.blocks[blockIndex].pingCount += sourceBlock.pingCount
			}
		}
	}
}

func testDrivers(count int, speed float64) map[string][]float64 {
	drivers := make(map[string][]float64, count)
	for index := range count {
		drivers[fmt.Sprintf("driver-%d", index)] = []float64{speed}
	}
	return drivers
}

func testBlockDrivers(prefix string, count int) map[string]struct{} {
	drivers := make(map[string]struct{}, count)
	for index := range count {
		drivers[fmt.Sprintf("%s-%d", prefix, index)] = struct{}{}
	}
	return drivers
}

func argumentAfter(arguments []string, name string) string {
	for index := 0; index+1 < len(arguments); index++ {
		if arguments[index] == name {
			return arguments[index+1]
		}
	}
	return ""
}
