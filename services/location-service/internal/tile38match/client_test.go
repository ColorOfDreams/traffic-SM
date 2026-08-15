package tile38match

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/location"
)

type storeStub struct {
	responses []string
	errs      []error
	calls     int
	commands  [][]string
}

func (store *storeStub) Do(arguments ...string) (string, error) {
	store.commands = append(store.commands, append([]string(nil), arguments...))
	if len(arguments) > 0 && arguments[0] == "OUTPUT" {
		return `{"ok":true}`, nil
	}
	index := store.calls
	store.calls++
	var response string
	if index < len(store.responses) {
		response = store.responses[index]
	}
	var err error
	if index < len(store.errs) {
		err = store.errs[index]
	}
	return response, err
}

func newTestClient(t *testing.T, store TileStore, collections []string) *Client {
	t.Helper()
	client, err := NewClient(Config{
		Collections: collections, GraphVersion: "test-v1", SearchLimit: 8,
		MinRadiusM: 15, MaxRadiusM: 60, RadiusMultiplier: 4,
	}, store)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func testPoint(driverID string, latitude, longitude, bearing float64) location.CanonicalEvent {
	return location.CanonicalEvent{
		DriverID: driverID, Latitude: latitude, Longitude: longitude, Bearing: testFloatPointer(bearing),
		HorizontalAcc: 3, Speed: testFloatPointer(1.5), Status: "IN TRIP", VehicleType: testStringPointer("bike"),
		RecordedAt: time.Unix(0, 0).UTC(),
	}
}

func testFloatPointer(value float64) *float64 { return &value }
func testStringPointer(value string) *string  { return &value }

func TestMatchSelectsNearestCandidateWithinRadius(t *testing.T) {
	// Response thật lấy từ Tile38 đang chạy (NEARBY hochiminh_graph_edges... POINT 10.7783785 106.70171 30).
	store := &storeStub{responses: []string{
		`{"ok":true,"fields":["car_access","distance_m","edge_id","forward","graph_version","motorcycle_access","name","osm_way_id","road_class","traffic_status","traversal_key"],` +
			`"objects":[{"id":"vietnam-20260730-motorcycle-v1_e5958428_f","object":{"type":"LineString","coordinates":[[106.7012979,10.7782399],[106.701738,10.7787207]]},` +
			`"fields":[true,71.898,5958428,true,"vietnam-20260730-motorcycle-v1",true,"Lý Tự Trọng",329878181,"tertiary","unknown",11916856],"distance":0}],"count":1,"cursor":0}`,
	}}
	client := newTestClient(t, store, []string{"hochiminh"})

	observations, err := client.Match(context.Background(), location.Trace{
		DriverID: "driver-1", Points: []location.CanonicalEvent{testPoint("driver-1", 10.7783785, 106.70171, -1)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(observations) != 1 {
		t.Fatalf("expected one observation, got %d", len(observations))
	}
	observation := observations[0]
	if !observation.Matched || !observation.TrafficEligible {
		t.Fatalf("expected matched+eligible observation, got %+v", observation)
	}
	if observation.MatchStatus != location.MatchStatusMatched {
		t.Fatalf("expected MATCHED status, got %q", observation.MatchStatus)
	}
	if observation.TraversalKey == nil || *observation.TraversalKey != 11916856 {
		t.Fatalf("expected traversal key 11916856, got %+v", observation.TraversalKey)
	}
	if observation.GraphVersion != "vietnam-20260730-motorcycle-v1" {
		t.Fatalf("expected graph_version from candidate field, got %s", observation.GraphVersion)
	}
}

func TestMatchUsesBearingToBreakDistanceTie(t *testing.T) {
	// Cặp forward/reverse cùng khoảng cách của cùng một đoạn "Hai Bà Trưng",
	// lấy từ response thật (NEARBY ... POINT 10.7783785 106.70171 100).
	// Điểm r đi từ [106.702175,10.7791968] -> [106.7025362,10.7788726]: hướng
	// đông-nam. Điểm f đi ngược lại: hướng tây-bắc.
	store := &storeStub{responses: []string{
		`{"ok":true,"fields":["car_access","distance_m","edge_id","forward","graph_version","motorcycle_access","name","osm_way_id","road_class","traffic_status","traversal_key"],` +
			`"objects":[` +
			`{"id":"vietnam-20260730-motorcycle-v1_e5958349_r","object":{"type":"LineString","coordinates":[[106.702175,10.7791968],[106.7025362,10.7788726]]},` +
			`"fields":[true,53.444,5958349,false,"vietnam-20260730-motorcycle-v1",true,"Hai Bà Trưng",1278461437,"primary","unknown",11916699],"distance":74.82},` +
			`{"id":"vietnam-20260730-motorcycle-v1_e5958349_f","object":{"type":"LineString","coordinates":[[106.7025362,10.7788726],[106.702175,10.7791968]]},` +
			`"fields":[true,53.444,5958349,true,"vietnam-20260730-motorcycle-v1",true,"Hai Bà Trưng",1278461437,"primary","unknown",11916698],"distance":74.82}` +
			`],"count":2,"cursor":2}`,
	}}
	client := newTestClient(t, store, []string{"hochiminh"})

	// Bearing ~130 (đông-nam) phải khớp với chiều "r" (traversal_key 11916699).
	observations, err := client.Match(context.Background(), location.Trace{
		DriverID: "driver-1", Points: []location.CanonicalEvent{testPoint("driver-1", 10.77918, 106.70218, 130)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if observations[0].TraversalKey == nil || *observations[0].TraversalKey != 11916699 {
		t.Fatalf("expected reverse-direction traversal key 11916699, got %+v", observations[0].TraversalKey)
	}
}

func TestMatchExcludesCandidateWithoutVehicleAccess(t *testing.T) {
	store := &storeStub{responses: []string{
		`{"ok":true,"fields":["car_access","distance_m","edge_id","forward","graph_version","motorcycle_access","name","osm_way_id","road_class","traffic_status","traversal_key"],` +
			`"objects":[{"id":"v1_e1_f","object":{"type":"LineString","coordinates":[[106.70,10.77],[106.701,10.771]]},` +
			`"fields":[true,50,1,true,"v1",false,"Car Only Road",1,"primary","unknown",2],"distance":5}],"count":1,"cursor":1}`,
	}}
	client := newTestClient(t, store, []string{"hochiminh"})

	point := testPoint("driver-1", 10.77, 106.70, -1)
	point.VehicleType = testStringPointer("bike")
	observations, err := client.Match(context.Background(), location.Trace{
		DriverID: "driver-1", Points: []location.CanonicalEvent{point},
	})
	if err != nil {
		t.Fatal(err)
	}
	if observations[0].Matched || observations[0].TrafficEligible {
		t.Fatalf("expected unmatched observation for inaccessible candidate, got %+v", observations[0])
	}
}

func TestMatchReturnsUnmatchedWhenNoCandidateFound(t *testing.T) {
	store := &storeStub{responses: []string{`{"ok":true,"fields":[],"objects":[],"count":0,"cursor":0}`}}
	client := newTestClient(t, store, []string{"hochiminh"})

	observations, err := client.Match(context.Background(), location.Trace{
		DriverID: "driver-1", Points: []location.CanonicalEvent{testPoint("driver-1", 21.03, 105.85, -1)},
	})
	if err != nil {
		t.Fatal(err)
	}
	observation := observations[0]
	if observation.Matched || observation.TrafficEligible || observation.TraversalKey != nil {
		t.Fatalf("expected unmatched observation, got %+v", observation)
	}
	if observation.MatchStatus != location.MatchStatusUnmatched {
		t.Fatalf("expected UNMATCHED status, got %q", observation.MatchStatus)
	}
}

func TestMatchSkipsOverlapPoints(t *testing.T) {
	emptyResponse := `{"ok":true,"fields":[],"objects":[],"count":0,"cursor":0}`
	store := &storeStub{responses: []string{emptyResponse, emptyResponse}}
	client := newTestClient(t, store, []string{"hochiminh"})

	points := []location.CanonicalEvent{
		testPoint("driver-1", 21.03, 105.85, -1),
		testPoint("driver-1", 21.031, 105.851, -1),
		testPoint("driver-1", 21.032, 105.852, -1),
	}
	observations, err := client.Match(context.Background(), location.Trace{
		DriverID: "driver-1", Points: points, OverlapPoints: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(observations) != 2 {
		t.Fatalf("expected two non-overlap observations, got %d", len(observations))
	}
	if observations[0].PointIndex != 1 || observations[1].PointIndex != 2 {
		t.Fatalf("unexpected point indexes: %+v", observations)
	}
	if store.calls != 2 {
		t.Fatalf("expected one Tile38 call per non-overlap point, got %d", store.calls)
	}
}

func TestMatchWrapsStoreErrorAsRetryable(t *testing.T) {
	store := &storeStub{errs: []error{errors.New("connection reset")}}
	client := newTestClient(t, store, []string{"hochiminh"})

	_, err := client.Match(context.Background(), location.Trace{
		DriverID: "driver-1", Points: []location.CanonicalEvent{testPoint("driver-1", 21.03, 105.85, -1)},
	})
	if err == nil {
		t.Fatal("expected error")
	}
	var retryable interface{ Retryable() bool }
	if !errors.As(err, &retryable) || !retryable.Retryable() {
		t.Fatalf("expected retryable error, got %v", err)
	}
}
