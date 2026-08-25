package ui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/graphhopper"
	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/location"
)

type storeStub struct {
	arguments []string
	response  string
}

type matcherStub struct {
	trace  location.Trace
	result graphhopper.PreviewResult
	err    error
}

type trafficStoreStub struct {
	commands  [][]string
	responses []string
}

func (store *trafficStoreStub) Do(_ ...string) (string, error) {
	return "", nil
}

func (store *trafficStoreStub) DoBatch(commands [][]string) ([]string, error) {
	store.commands = commands
	return store.responses, nil
}

func (matcher *matcherStub) Preview(_ context.Context, trace location.Trace) (graphhopper.PreviewResult, error) {
	matcher.trace = trace
	return matcher.result, matcher.err
}

func TestGraphHopperMapMatchReturnsRawAndMatchedGeometry(t *testing.T) {
	traversalKey := int64(42)
	snappedLat := 21.0001
	snappedLon := 105.8001
	snapDistance := 2.5
	matcher := &matcherStub{result: graphhopper.PreviewResult{
		Geometry: json.RawMessage(`{"type":"LineString","coordinates":[[105.8001,21.0001],[105.8101,21.0101]]}`),
		Points: []graphhopper.PreviewPoint{
			{PointIndex: 0, Matched: true, TraversalKey: &traversalKey, SnappedLat: &snappedLat, SnappedLon: &snappedLon, SnapDistanceM: &snapDistance},
			{PointIndex: 1, Matched: true, TraversalKey: &traversalKey},
		},
		DistanceM: 120.5, DurationMS: 9000, OriginalDistanceM: 135.25,
	}}
	handler := NewHandler(Config{Matcher: matcher})
	request := httptest.NewRequest(
		http.MethodPost,
		"/ui/map-match/graphhopper",
		strings.NewReader(`{
			"driver_id":"driver-1",
			"vehicle_type":"bike",
			"points":[
				{"lat":21.0,"lng":105.8,"recorded_at":"2026-08-07T10:00:00Z","speed_mps":4.2},
				{"lat":21.01,"lng":105.81,"recorded_at":"2026-08-07T10:00:05Z","speed_mps":4.4}
			]
		}`),
	)
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", response.Code, response.Body.String())
	}
	if matcher.trace.DriverID != "driver-1" || len(matcher.trace.Points) != 2 ||
		matcher.trace.Points[0].VehicleType == nil || *matcher.trace.Points[0].VehicleType != "bike" ||
		matcher.trace.Points[0].Longitude != 105.8 {
		t.Fatalf("unexpected matcher trace: %+v", matcher.trace)
	}
	var result MapMatchResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Raw.Coordinates[0] != (Coordinate{105.8, 21}) || result.Matched == nil ||
		result.Matched.Coordinates[0] != (Coordinate{105.8001, 21.0001}) {
		t.Fatalf("unexpected geometries: %+v", result)
	}
	if result.Stats.MatchedPointCount != 2 || result.Points[0].Snapped == nil ||
		result.Points[0].TraversalKey == nil || *result.Points[0].TraversalKey != 42 {
		t.Fatalf("unexpected match details: %+v", result)
	}
}

func TestGraphHopperMapMatchRejectsSinglePoint(t *testing.T) {
	matcher := &matcherStub{}
	handler := NewHandler(Config{Matcher: matcher})
	request := httptest.NewRequest(
		http.MethodPost,
		"/ui/map-match/graphhopper",
		strings.NewReader(`{
			"driver_id":"driver-1",
			"vehicle_type":"car",
			"points":[{"lat":21.0,"lng":105.8,"recorded_at":"2026-08-07T10:00:00Z"}]
		}`),
	)
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusBadRequest || len(matcher.trace.Points) != 0 {
		t.Fatalf("unexpected response %d: %s", response.Code, response.Body.String())
	}
}

func TestInputFilterPreviewUsesCanonicalRulesWithoutPublishing(t *testing.T) {
	handler := NewHandler(Config{})
	csv, err := os.ReadFile("../../../../data/gps-fake/demo_hard_bridge_filter.csv")
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/ui/input-filter/preview", strings.NewReader(string(csv)))
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", response.Code, response.Body.String())
	}
	var result InputFilterPreviewResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Stats.Received != 10 || result.Stats.Accepted != 2 || result.Stats.MatchingCandidates != 1 ||
		result.Stats.LifecycleControls != 1 || result.Stats.Filtered != 7 || result.Stats.Rejected != 1 ||
		result.Stats.FilteredHorizontalAccuracy != 2 {
		t.Fatalf("unexpected stats: %+v", result.Stats)
	}
	if len(result.Decisions) != 10 || result.Decisions[0].Reason != "trip_gate_cancelled_before_start" ||
		result.Decisions[1].Reason != "lifecycle_control" ||
		result.Decisions[2].Reason != "horizontal_accuracy_above_20m" ||
		result.Decisions[3].Reason != "status_not_in_trip" ||
		result.Decisions[4].Reason != "horizontal_accuracy_above_20m" ||
		result.Decisions[5].Reason != "speed_accuracy_above_5mps" ||
		result.Decisions[6].Reason != "vertical_accuracy_above_30m" ||
		result.Decisions[8].Reason != "unknown_vehicle_type" ||
		result.Decisions[9].Decision != "rejected" {
		t.Fatalf("unexpected decisions: %+v", result.Decisions)
	}
}

func TestInputFilterPreviewMarksPendingStartPointsFilteredWhenOnlineArrives(t *testing.T) {
	handler := NewHandler(Config{})
	csv := strings.Join([]string{
		"driver_id,t_timestamp,lat,lng,bearing,bearing_acc,horizontal_acc,speed,speed_acc,time_delta,vertical_acc,status,vehicle_type,time,timestamp,altitude,side,delta_time,distance",
		"driver-1,00:00.0,21.0086670,105.8257310,114,5,5,0.4,0.5,0,3,IN TRIP,bike,8/25/2026 16:00,1787648400,10,,0,0",
		"driver-1,00:05.0,21.0086643,105.8257370,114,5,5,0.4,0.5,5,3,IN TRIP,bike,8/25/2026 16:00,1787648405,10,,5,0.7",
		"driver-1,00:10.0,21.0086643,105.8257370,114,5,5,0,0.5,5,3,ONLINE,bike,8/25/2026 16:00,1787648410,10,,5,0",
	}, "\n")
	request := httptest.NewRequest(http.MethodPost, "/ui/input-filter/preview", strings.NewReader(csv))
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", response.Code, response.Body.String())
	}
	var result InputFilterPreviewResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Stats.MatchingCandidates != 0 || result.Stats.LifecycleControls != 1 || result.Stats.Filtered != 2 ||
		result.Decisions[0].Reason != "trip_gate_cancelled_before_start" || result.Decisions[1].Decision != "filtered" {
		t.Fatalf("unexpected pending-start preview: %+v", result)
	}
}

func (store *storeStub) Do(arguments ...string) (string, error) {
	store.arguments = append([]string(nil), arguments...)
	return store.response, nil
}

func TestGraphEdgesReadsSelectedCityAndReturnsGeoJSON(t *testing.T) {
	store := &storeStub{response: `{
		"ok":true,
		"fields":["graph_version","traversal_key","road_class"],
		"objects":[{
			"id":"vietnam-20260730-motorcycle-v1_e5935570_f",
			"object":{"type":"LineString","coordinates":[[106.7011,10.7781],[106.7021,10.7791]]},
			"fields":["vietnam-20260730-motorcycle-v1",11871140,"primary"]
		}]
	}`}
	handler := NewHandler(Config{
		Store: store,
		Collections: map[string]string{
			"hanoi": "hanoi_edges", "hochiminh": "hochiminh_edges",
		},
		DefaultCity: "hanoi",
	})
	request := httptest.NewRequest(
		http.MethodGet,
		"/ui/graph-edges?city=hochiminh&bbox=106.68,10.76,106.72,10.80&limit=100",
		nil,
	)
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", response.Code, response.Body.String())
	}
	wantArguments := []string{
		"INTERSECTS", "hochiminh_edges", "LIMIT", "100", "BOUNDS", "10.76", "106.68", "10.8", "106.72",
	}
	if !reflect.DeepEqual(store.arguments, wantArguments) {
		t.Fatalf("unexpected Tile38 arguments: %#v", store.arguments)
	}
	body := response.Body.String()
	if !strings.Contains(body, `"type":"FeatureCollection"`) ||
		!strings.Contains(body, `"id":"vietnam-20260730-motorcycle-v1_e5935570_f"`) {
		t.Fatalf("unexpected response: %s", body)
	}
}

func TestGraphEdgesRejectsInvalidBoundsWithoutQueryingTile38(t *testing.T) {
	store := &storeStub{}
	handler := NewHandler(Config{
		Store: store, Collections: map[string]string{"hanoi": "hanoi_edges"}, DefaultCity: "hanoi",
	})
	request := httptest.NewRequest(http.MethodGet, "/ui/graph-edges?bbox=105.9,21.1,105.8,21.0", nil)
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusBadRequest {
		t.Fatalf("unexpected status %d: %s", response.Code, response.Body.String())
	}
	if len(store.arguments) != 0 {
		t.Fatalf("Tile38 should not be queried for invalid bounds")
	}
}

func TestTrafficQueryReturnsOnlyRequestedVehicleFields(t *testing.T) {
	store := &trafficStoreStub{responses: []string{
		`{"ok":true,"fields":{"traffic_status":"FREE","car_traffic_status":"CONGESTED","car_raw_traffic_status":"SLOW","car_current_speed":2.5,"car_reference_speed":13.9,"car_ratio":0.18,"car_sample_count":20,"car_driver_count":5,"car_updated_at":1786435200000,"car_status_updated_at":1786435200001,"car_data_sufficient":1,"car_minimum_driver_count":8,"minimum_driver_count":5,"window_seconds":300,"update_interval_seconds":300,"bike_traffic_status":"FREE"}}`,
		`{"ok":true,"fields":{"traffic_status":"unknown"}}`,
	}}
	handler := NewHandler(Config{
		Store: store, Collections: map[string]string{"hanoi": "hanoi_edges"}, DefaultCity: "hanoi",
		GraphVersion: "graph-v1",
	})
	request := httptest.NewRequest(
		http.MethodPost,
		"/ui/manager/traffic/query",
		strings.NewReader(`{"city":"hanoi","vehicle_type":"car","traversal_keys":[42,43]}`),
	)
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", response.Code, response.Body.String())
	}
	wantCommands := [][]string{
		{"GET", "hanoi_edges", "graph-v1_e21_f", "WITHFIELDS"},
		{"GET", "hanoi_edges", "graph-v1_e21_r", "WITHFIELDS"},
	}
	if !reflect.DeepEqual(store.commands, wantCommands) {
		t.Fatalf("unexpected Tile38 batch: %#v", store.commands)
	}
	var result TrafficQueryResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Items) != 2 || result.Items[0].VehicleType != "car" || result.Items[0].TrafficStatus != "CONGESTED" ||
		result.Items[0].DriverCount == nil || *result.Items[0].DriverCount != 5 ||
		result.Items[0].RawTrafficStatus != "SLOW" || result.Items[0].SampleCount == nil || *result.Items[0].SampleCount != 20 ||
		result.Items[0].MinimumDriverCount == nil || *result.Items[0].MinimumDriverCount != 8 ||
		result.Items[0].WindowSeconds == nil || *result.Items[0].WindowSeconds != 300 ||
		result.Items[0].UpdateIntervalSeconds == nil || *result.Items[0].UpdateIntervalSeconds != 300 ||
		result.Items[0].DataSufficient == nil || !*result.Items[0].DataSufficient || result.Items[1].TrafficStatus != "UNKNOWN" {
		t.Fatalf("unexpected traffic response: %+v", result)
	}
}

func TestPublicTrafficQueryOmitsManagerFields(t *testing.T) {
	store := &trafficStoreStub{responses: []string{
		`{"ok":true,"fields":{"bike_traffic_status":"SLOW","bike_current_speed":2.5,"bike_driver_count":7,"bike_updated_at":1786435200000}}`,
	}}
	handler := NewHandler(Config{
		Store: store, Collections: map[string]string{"hanoi": "hanoi_edges"}, DefaultCity: "hanoi", GraphVersion: "graph-v1",
	})
	request := httptest.NewRequest(http.MethodPost, "/ui/traffic/query", strings.NewReader(`{"city":"hanoi","vehicle_type":"bike","traversal_keys":[42]}`))
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK || strings.Contains(response.Body.String(), "driver_count") || strings.Contains(response.Body.String(), "current_speed") {
		t.Fatalf("public response leaked manager fields: %d %s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"traffic_status":"SLOW"`) || !strings.Contains(response.Body.String(), `"updated_at":1786435200000`) {
		t.Fatalf("unexpected public response: %s", response.Body.String())
	}
}

func TestManagerTrafficSnapshotScansVehicleData(t *testing.T) {
	store := &storeStub{response: `{
		"ok":true,
		"fields":["bike_current_speed","bike_driver_count","bike_reference_speed","bike_traffic_status","bike_updated_at","traversal_key"],
		"objects":[{"id":"graph-v1_e21_f","object":{"type":"LineString","coordinates":[[105.8,21.0],[105.81,21.01]]},"fields":[2.5,7,13.9,"SLOW",1786435200000,42]}]
	}`}
	handler := NewHandler(Config{Store: store, Collections: map[string]string{"hanoi": "hanoi_edges"}, DefaultCity: "hanoi"})
	request := httptest.NewRequest(http.MethodGet, "/ui/manager/traffic/snapshot?city=hanoi&vehicle_type=bike&limit=100", nil)
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	wantArguments := []string{"SCAN", "hanoi_edges", "WHERE", "bike_updated_at", "1", "+inf", "LIMIT", "100"}
	if response.Code != http.StatusOK || !reflect.DeepEqual(store.arguments, wantArguments) {
		t.Fatalf("unexpected snapshot response=%d body=%s arguments=%#v", response.Code, response.Body.String(), store.arguments)
	}
	var result ManagerTrafficSnapshotResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Items) != 1 || result.Items[0].TraversalKey != 42 || result.Items[0].DriverCount == nil || *result.Items[0].DriverCount != 7 || result.Focus == nil || (*result.Focus)[0] != 105.8 {
		t.Fatalf("unexpected snapshot: %+v", result)
	}
}

func TestTrafficQueryRejectsNegativeTraversalKeyWithoutTile38Call(t *testing.T) {
	store := &trafficStoreStub{}
	handler := NewHandler(Config{
		Store: store, Collections: map[string]string{"hanoi": "hanoi_edges"}, DefaultCity: "hanoi",
		GraphVersion: "graph-v1",
	})
	request := httptest.NewRequest(
		http.MethodPost,
		"/ui/traffic/query",
		strings.NewReader(`{"city":"hanoi","vehicle_type":"bike","traversal_keys":[-1]}`),
	)
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusBadRequest || len(store.commands) != 0 {
		t.Fatalf("unexpected response %d: %s", response.Code, response.Body.String())
	}
}

func TestTrafficQueryRequiresVehicleType(t *testing.T) {
	store := &trafficStoreStub{}
	handler := NewHandler(Config{
		Store: store, Collections: map[string]string{"hanoi": "hanoi_edges"}, DefaultCity: "hanoi",
		GraphVersion: "graph-v1",
	})
	request := httptest.NewRequest(
		http.MethodPost,
		"/ui/traffic/query",
		strings.NewReader(`{"city":"hanoi","traversal_keys":[42]}`),
	)
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "vehicle_type must be car or bike") || len(store.commands) != 0 {
		t.Fatalf("unexpected response %d: %s", response.Code, response.Body.String())
	}
}

func TestTrafficQueryRejectsIncompleteBatchResponse(t *testing.T) {
	store := &trafficStoreStub{responses: []string{`{"ok":true,"fields":{"traffic_status":"FREE"}}`}}
	handler := NewHandler(Config{
		Store: store, Collections: map[string]string{"hanoi": "hanoi_edges"}, DefaultCity: "hanoi",
		GraphVersion: "graph-v1",
	})
	request := httptest.NewRequest(
		http.MethodPost,
		"/ui/traffic/query",
		strings.NewReader(`{"city":"hanoi","vehicle_type":"bike","traversal_keys":[42,43]}`),
	)
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusBadGateway || !strings.Contains(response.Body.String(), "1 responses for 2 traversal keys") {
		t.Fatalf("unexpected response %d: %s", response.Code, response.Body.String())
	}
}
