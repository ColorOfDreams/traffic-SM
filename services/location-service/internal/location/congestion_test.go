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

func TestFlushKeepsVehicleFallbackIndependent(t *testing.T) {
	store := &tileStoreStub{}
	metrics := NewPerformanceMetrics()
	key := congestionKey{graphVersion: "v1", traversalKey: 2}
	congestion := &Congestion{
		store: store, collections: []string{"hanoi"}, metrics: metrics,
		buckets: map[congestionKey]*congestionBucket{
			key: {
				vehicles: map[string]*vehicleCongestionBucket{
					"car": {
						samplesByDriver: map[string][]speedSample{"car-1": testSpeedSamples(speedMPS(10))},
						referenceSpeed:  speedMPS(50),
					},
					"bike": {
						samplesByDriver: map[string][]speedSample{
							"bike-1": testSpeedSamples(speedMPS(10)),
							"bike-2": testSpeedSamples(speedMPS(10)),
							"bike-3": testSpeedSamples(speedMPS(10)),
						},
						referenceSpeed: speedMPS(40),
					},
				},
			},
		},
	}
	congestion.publishTrafficStatus(key, "car", "FREE", time.Date(2026, 8, 12, 10, 0, 0, 0, time.UTC))

	if err := congestion.flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if store.calls != 1 {
		t.Fatalf("Tile38 calls=%d, want 1 fallback-state update", store.calls)
	}
	if got := metrics.Snapshot().Congestion.BucketsFlushed; got != 1 {
		t.Fatalf("flushed buckets=%d, want 1 fallback-state update", got)
	}
	state := congestion.displayStates[key]
	if state == nil || state.vehicles["car"] == nil || state.vehicles["car"].publishedStatus != "FREE" || state.vehicles["car"].dataSufficient {
		t.Fatalf("display state=%+v, want insufficient FREE car fallback state", state)
	}
	if state.vehicles["bike"] != nil {
		t.Fatalf("bike state=%+v, want no published state", state.vehicles["bike"])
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
					"car": {
						samplesByDriver: map[string][]speedSample{
							"car-1": testSpeedSamples(speedMPS(10)),
							"car-2": testSpeedSamples(speedMPS(10)),
							"car-3": testSpeedSamples(speedMPS(10)),
							"car-4": testSpeedSamples(speedMPS(10)),
							"car-5": testSpeedSamples(speedMPS(10)),
						},
						referenceSpeed: speedMPS(50),
					},
					"bike": {
						samplesByDriver: map[string][]speedSample{
							"bike-1": testSpeedSamples(speedMPS(10)),
							"bike-2": testSpeedSamples(speedMPS(20)),
							"bike-3": testSpeedSamples(speedMPS(20)),
							"bike-4": testSpeedSamples(speedMPS(30)),
						},
						referenceSpeed: speedMPS(40),
					},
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
	if got := argumentAfter(store.arguments[0], "traffic_status"); got != "0" {
		t.Fatalf("legacy traffic_status=%q, want cleared", got)
	}
}

func congestionWithOneBucket(store TileStore, metrics *PerformanceMetrics) *Congestion {
	return &Congestion{
		store: store, collections: []string{"hanoi", "hochiminh"}, metrics: metrics,
		buckets: map[congestionKey]*congestionBucket{
			{graphVersion: "v1", traversalKey: 2}: {
				vehicles: map[string]*vehicleCongestionBucket{
					"car": {
						samplesByDriver: map[string][]speedSample{
							"car-1": testSpeedSamples(speedMPS(30)),
							"car-2": testSpeedSamples(speedMPS(30)),
							"car-3": testSpeedSamples(speedMPS(30)),
							"car-4": testSpeedSamples(speedMPS(30)),
							"car-5": testSpeedSamples(speedMPS(30)),
						},
						referenceSpeed: speedMPS(50),
					},
					"bike": {
						samplesByDriver: map[string][]speedSample{
							"driver-1": testSpeedSamples(5),
							"driver-2": testSpeedSamples(5),
							"driver-3": testSpeedSamples(5),
							"driver-4": testSpeedSamples(5),
							"driver-5": testSpeedSamples(5),
						},
						referenceSpeed: speedMPS(30),
					},
				},
			},
		},
	}
}

func TestCalculateBucketCongestionKeepsVehicleTypesSeparate(t *testing.T) {
	tests := []struct {
		name        string
		vehicles    map[string]*vehicleCongestionBucket
		vehicleType string
		wantRatio   float64
		wantStatus  string
	}{
		{
			name: "one slow car and one fast bike have equal weight",
			vehicles: map[string]*vehicleCongestionBucket{
				"car":  {samplesByDriver: map[string][]speedSample{"car-1": testSpeedSamples(speedMPS(12.5))}, referenceSpeed: speedMPS(50)},
				"bike": {samplesByDriver: map[string][]speedSample{"bike-1": testSpeedSamples(speedMPS(36))}, referenceSpeed: speedMPS(40)},
			},
			vehicleType: "car", wantRatio: 0.25, wantStatus: "SLOW",
		},
		{
			name: "one slow bike and one fast car have equal weight",
			vehicles: map[string]*vehicleCongestionBucket{
				"car":  {samplesByDriver: map[string][]speedSample{"car-1": testSpeedSamples(speedMPS(40))}, referenceSpeed: speedMPS(50)},
				"bike": {samplesByDriver: map[string][]speedSample{"bike-1": testSpeedSamples(speedMPS(4))}, referenceSpeed: speedMPS(40)},
			},
			vehicleType: "bike", wantRatio: 0.1, wantStatus: "CONGESTED",
		},
		{
			name: "one available vehicle determines the result",
			vehicles: map[string]*vehicleCongestionBucket{
				"bike": {samplesByDriver: map[string][]speedSample{"shared": testSpeedSamples(speedMPS(24))}, referenceSpeed: speedMPS(40)},
			},
			vehicleType: "bike", wantRatio: 0.6, wantStatus: "MODERATE",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := calculateBucketCongestion(&congestionBucket{vehicles: test.vehicles})
			vehicleResult := result.vehicles[test.vehicleType]
			if math.Abs(vehicleResult.ratio-test.wantRatio) > 1e-9 || vehicleResult.status != test.wantStatus || vehicleResult.driverCount != 1 {
				t.Fatalf("unexpected %s congestion result: %+v", test.vehicleType, vehicleResult)
			}
		})
	}
}

func TestCalculateBucketCongestionGivesEachDriverEqualWeight(t *testing.T) {
	stationarySpeeds := make([]float64, 30)
	bucket := &congestionBucket{vehicles: map[string]*vehicleCongestionBucket{
		"car": {
			samplesByDriver: map[string][]speedSample{
				"stationary-driver": testSpeedSamples(stationarySpeeds...),
				"moving-driver-1":   testSpeedSamples(speedMPS(30)),
				"moving-driver-2":   testSpeedSamples(speedMPS(30)),
			},
			referenceSpeed: speedMPS(50),
		},
	}}

	result := calculateBucketCongestion(bucket).vehicles["car"]
	if result.currentSpeed != speedMPS(30) || result.driverCount != 3 || result.sampleCount != 32 ||
		result.ratio != 0.6 || result.status != "MODERATE" {
		t.Fatalf("unexpected equal-driver-weight car result: %+v", result)
	}
}

func TestCalculateBucketCongestionUsesMedianWithinEachDriver(t *testing.T) {
	bucket := &congestionBucket{vehicles: map[string]*vehicleCongestionBucket{
		"bike": {
			samplesByDriver: map[string][]speedSample{
				"driver-1": testSpeedSamples(speedMPS(0), speedMPS(10), speedMPS(20)),
				"driver-2": testSpeedSamples(speedMPS(20)),
				"driver-3": testSpeedSamples(speedMPS(30)),
			},
			referenceSpeed: speedMPS(40),
		},
	}}

	result := calculateBucketCongestion(bucket).vehicles["bike"]
	if result.currentSpeed != speedMPS(20) || result.driverCount != 3 || result.ratio != 0.5 || result.status != "MODERATE" {
		t.Fatalf("unexpected per-driver median congestion result: %+v", result)
	}
}

func TestVehicleResultsDoNotInfluenceEachOther(t *testing.T) {
	bucket := &congestionBucket{vehicles: map[string]*vehicleCongestionBucket{
		"car": {
			samplesByDriver: map[string][]speedSample{"slow-car": testSpeedSamples(speedMPS(10))},
			referenceSpeed:  speedMPS(50),
		},
		"bike": {
			samplesByDriver: map[string][]speedSample{
				"fast-bike-1": testSpeedSamples(speedMPS(32)),
				"fast-bike-2": testSpeedSamples(speedMPS(36)),
			},
			referenceSpeed: speedMPS(40),
		},
	}}

	result := calculateBucketCongestion(bucket)
	if math.Abs(result.vehicles["car"].ratio-0.2) > 1e-9 || result.vehicles["car"].status != "SLOW" {
		t.Fatalf("car result=%+v, want independent ratio 0.2 and SLOW", result.vehicles["car"])
	}
	if math.Abs(result.vehicles["bike"].ratio-0.85) > 1e-9 || result.vehicles["bike"].status != "FREE" {
		t.Fatalf("bike result=%+v, want independent ratio 0.85 and FREE", result.vehicles["bike"])
	}
}

func TestFlushUsesOnlySamplesInsideRollingWindow(t *testing.T) {
	now := time.Date(2026, 8, 12, 10, 0, 0, 0, time.UTC)
	old := now.Add(-5*time.Minute - time.Second)
	recent := now.Add(-time.Minute)
	store := &tileStoreStub{errors: []error{nil}}
	congestion := &Congestion{
		store: store, collections: []string{"hanoi"}, metrics: NewPerformanceMetrics(),
		window: 5 * time.Minute, updateInterval: 5 * time.Minute, now: func() time.Time { return now },
		buckets: map[congestionKey]*congestionBucket{
			{graphVersion: "v1", traversalKey: 2}: {
				vehicles: map[string]*vehicleCongestionBucket{
					"car": {
						samplesByDriver: map[string][]speedSample{
							"driver-1": {{speed: 0, recordedAtUnixNano: old.UnixNano()}, {speed: speedMPS(30), recordedAtUnixNano: recent.UnixNano()}},
							"driver-2": {{speed: 0, recordedAtUnixNano: old.UnixNano()}, {speed: speedMPS(30), recordedAtUnixNano: recent.UnixNano()}},
							"driver-3": {{speed: 0, recordedAtUnixNano: old.UnixNano()}, {speed: speedMPS(30), recordedAtUnixNano: recent.UnixNano()}},
							"driver-4": {{speed: 0, recordedAtUnixNano: old.UnixNano()}, {speed: speedMPS(30), recordedAtUnixNano: recent.UnixNano()}},
							"driver-5": {{speed: 0, recordedAtUnixNano: old.UnixNano()}, {speed: speedMPS(30), recordedAtUnixNano: recent.UnixNano()}},
						},
						referenceSpeed: speedMPS(50),
					},
					"bike": {
						samplesByDriver: map[string][]speedSample{
							"bike-1": {{speed: 0, recordedAtUnixNano: old.UnixNano()}, {speed: speedMPS(30), recordedAtUnixNano: recent.UnixNano()}},
							"bike-2": {{speed: 0, recordedAtUnixNano: old.UnixNano()}, {speed: speedMPS(30), recordedAtUnixNano: recent.UnixNano()}},
							"bike-3": {{speed: 0, recordedAtUnixNano: old.UnixNano()}, {speed: speedMPS(30), recordedAtUnixNano: recent.UnixNano()}},
							"bike-4": {{speed: 0, recordedAtUnixNano: old.UnixNano()}, {speed: speedMPS(30), recordedAtUnixNano: recent.UnixNano()}},
							"bike-5": {{speed: 0, recordedAtUnixNano: old.UnixNano()}, {speed: speedMPS(30), recordedAtUnixNano: recent.UnixNano()}},
						},
						referenceSpeed: speedMPS(40),
					},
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

func TestFallbackSchedulerWritesFirstStepAtSixMinutes(t *testing.T) {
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
	if store.calls != 1 {
		t.Fatalf("Tile38 calls=%d at six minutes, want 1", store.calls)
	}
	if got := argumentAfter(store.arguments[0], "car_traffic_status"); got != "SLOW" {
		t.Fatalf("car_traffic_status=%q, want SLOW", got)
	}
}

func TestBikeFallbackDoesNotOverwriteSufficientCarState(t *testing.T) {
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
	if store.calls != 1 {
		t.Fatalf("Tile38 calls=%d, want one bike fallback update", store.calls)
	}
	if got := argumentAfter(store.arguments[0], "bike_traffic_status"); got != "SLOW" {
		t.Fatalf("bike_traffic_status=%q, want SLOW", got)
	}
	if got := argumentAfter(store.arguments[0], "car_traffic_status"); got != "" {
		t.Fatalf("car_traffic_status=%q, want car omitted from bike fallback write", got)
	}
	if !congestion.displayStates[key].vehicles["car"].dataSufficient {
		t.Fatal("sufficient car state was changed by bike fallback")
	}
}

func TestCongestionAddDeduplicatesDriverTimestamp(t *testing.T) {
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
	congestion := &Congestion{buckets: make(map[congestionKey]*congestionBucket), dirty: make(map[congestionKey]struct{})}
	for range 2 {
		if err := congestion.add(&kgo.Record{Value: value}); err != nil {
			t.Fatal(err)
		}
	}
	bucket := congestion.buckets[congestionKey{graphVersion: "v1", traversalKey: key}]
	if bucket == nil || len(bucket.vehicles["car"].samplesByDriver["driver-1"]) != 1 {
		t.Fatalf("duplicate observation was not removed: %+v", bucket)
	}
}

func TestAppendUniqueSpeedSampleKeepsOutOfOrderSamplesAndDeduplicates(t *testing.T) {
	samples := []speedSample{{speed: 20, recordedAtUnixNano: 200}}
	var added bool
	samples, added = appendUniqueSpeedSample(samples, speedSample{speed: 10, recordedAtUnixNano: 100})
	if !added {
		t.Fatal("out-of-order sample was rejected")
	}
	samples, added = appendUniqueSpeedSample(samples, speedSample{speed: 99, recordedAtUnixNano: 100})
	if added {
		t.Fatal("duplicate timestamp was accepted")
	}
	if len(samples) != 2 || samples[0].recordedAtUnixNano != 100 || samples[0].speed != 10 || samples[1].recordedAtUnixNano != 200 {
		t.Fatalf("samples not kept in timestamp order: %+v", samples)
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
		{vehicleType: "car", roadClass: "motorway", roadClassLink: true, wantKMH: 68, wantOK: true},
		{vehicleType: "bike", roadClass: "motorway"},
		{vehicleType: "bike", roadClass: "motorway", roadClassLink: true},
		{vehicleType: "car", roadClass: "trunk", wantKMH: 65, wantOK: true},
		{vehicleType: "car", roadClass: "trunk", roadClassLink: true, wantKMH: 55.25, wantOK: true},
		{vehicleType: "bike", roadClass: "trunk", wantKMH: 50, wantOK: true},
		{vehicleType: "bike", roadClass: "trunk", roadClassLink: true, wantKMH: 42.5, wantOK: true},
		{vehicleType: "car", roadClass: "primary", wantKMH: 50, wantOK: true},
		{vehicleType: "car", roadClass: "primary", roadClassLink: true, wantKMH: 42.5, wantOK: true},
		{vehicleType: "bike", roadClass: "primary", wantKMH: 40, wantOK: true},
		{vehicleType: "bike", roadClass: "primary", roadClassLink: true, wantKMH: 34, wantOK: true},
		{vehicleType: "car", roadClass: "secondary", wantKMH: 40, wantOK: true},
		{vehicleType: "car", roadClass: "secondary", roadClassLink: true, wantKMH: 34, wantOK: true},
		{vehicleType: "bike", roadClass: "secondary", wantKMH: 35, wantOK: true},
		{vehicleType: "bike", roadClass: "secondary", roadClassLink: true, wantKMH: 29.75, wantOK: true},
		{vehicleType: "car", roadClass: "tertiary", wantKMH: 35, wantOK: true},
		{vehicleType: "car", roadClass: "tertiary", roadClassLink: true, wantKMH: 29.75, wantOK: true},
		{vehicleType: "bike", roadClass: "tertiary", wantKMH: 30, wantOK: true},
		{vehicleType: "bike", roadClass: "tertiary", roadClassLink: true, wantKMH: 25.5, wantOK: true},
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
		{Matched: true, TrafficEligible: true, SpeedObservationCandidate: true, Speed: float64Pointer(1), Status: "IN TRIP", VehicleType: "car", TraversalKey: &traversalKey},
		{Matched: true, TrafficEligible: true, SpeedObservationCandidate: true, Speed: float64Pointer(1), Status: "IN TRIP", VehicleType: "bike", TraversalKey: &traversalKey, RoadClass: "motorway"},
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
	if snapshot.IgnoredReferenceSpeed != 2 || snapshot.Used != 0 || len(congestion.buckets) != 0 {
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

func TestCalculateCongestionUsesRatioLevelsAndMedian(t *testing.T) {
	referenceSpeed := speedMPS(60)
	tests := []struct {
		name      string
		speeds    []float64
		wantSpeed float64
		wantRatio float64
		wantLevel string
	}{
		{name: "free at point seven", speeds: []float64{speedMPS(42)}, wantSpeed: speedMPS(42), wantRatio: 0.7, wantLevel: "FREE"},
		{name: "moderate at point five", speeds: []float64{speedMPS(30)}, wantSpeed: speedMPS(30), wantRatio: 0.5, wantLevel: "MODERATE"},
		{name: "slow at point two", speeds: []float64{speedMPS(12)}, wantSpeed: speedMPS(12), wantRatio: 0.2, wantLevel: "SLOW"},
		{name: "congested below point two", speeds: []float64{speedMPS(11.9)}, wantSpeed: speedMPS(11.9), wantRatio: 11.9 / 60, wantLevel: "CONGESTED"},
		{name: "one driver sample still has a level", speeds: []float64{speedMPS(45)}, wantSpeed: speedMPS(45), wantRatio: 0.75, wantLevel: "FREE"},
		{name: "one fast sample does not override median", speeds: []float64{speedMPS(10), speedMPS(10), speedMPS(60)}, wantSpeed: speedMPS(10), wantRatio: 10.0 / 60, wantLevel: "CONGESTED"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			currentSpeed, ratio, _, level := calculateCongestion(test.speeds, referenceSpeed)
			if currentSpeed != test.wantSpeed || math.Abs(ratio-test.wantRatio) > 1e-9 || level != test.wantLevel {
				t.Fatalf(
					"got speed=%f ratio=%f level=%s, want speed=%f ratio=%f level=%s",
					currentSpeed, ratio, level, test.wantSpeed, test.wantRatio, test.wantLevel,
				)
			}
		})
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
	if got := argumentAfter(store.arguments[0], "aggregation_method"); got != "median_ratio_per_driver_then_median" {
		t.Fatalf("aggregation_method=%q", got)
	}
	if got := argumentAfter(store.arguments[0], "traffic_status"); got != "0" {
		t.Fatalf("legacy traffic_status=%q, want cleared", got)
	}
	if got := argumentAfter(store.arguments[0], "status_confirmation_count"); got != "0" {
		t.Fatalf("status_confirmation_count=%q, want cleared", got)
	}
	if got := argumentAfter(store.arguments[0], "car_traffic_status"); got != "MODERATE" {
		t.Fatalf("car_traffic_status=%q, want MODERATE", got)
	}
	if got := argumentAfter(store.arguments[0], "bike_traffic_status"); got != "MODERATE" {
		t.Fatalf("bike_traffic_status=%q, want MODERATE", got)
	}
}

func speedMPS(speedKMH float64) float64 {
	return speedKMH / 3.6
}

func testSpeedSamples(speeds ...float64) []speedSample {
	samples := make([]speedSample, len(speeds))
	for index, speed := range speeds {
		samples[index] = speedSample{speed: speed}
	}
	return samples
}

func argumentAfter(arguments []string, name string) string {
	for index := 0; index+1 < len(arguments); index++ {
		if arguments[index] == name {
			return arguments[index+1]
		}
	}
	return ""
}
