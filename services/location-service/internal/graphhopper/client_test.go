package graphhopper

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/location"
)

func testPointer[T any](value T) *T { return &value }

func TestPreviewRequestsDecodedGeometryAndSnappedPoints(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(responseWriter http.ResponseWriter, request *http.Request) {
		query := request.URL.Query()
		if query.Get("calc_points") != "true" || query.Get("points_encoded") != "false" ||
			query.Get("traversal_keys") != "true" || query.Get("profile") != "motorcycle" {
			http.Error(responseWriter, "unexpected preview query: "+request.URL.RawQuery, http.StatusBadRequest)
			return
		}
		if !strings.Contains(request.Header.Get("Content-Type"), "application/gpx+xml") {
			http.Error(responseWriter, "unexpected content type", http.StatusBadRequest)
			return
		}
		responseWriter.Header().Set("Content-Type", "application/json")
		_, _ = responseWriter.Write([]byte(`{
			"paths":[{"points":{"type":"LineString","coordinates":[[105.8,21.0],[105.81,21.01]]}}],
			"map_matching":{"distance":120.5,"time":9000,"original_distance":135.25},
			"matched_points":[
				{"point_index":0,"matched":true,"eligible_for_traffic":true,"traversal_key":42,"road_class":"primary","road_class_link":false,"max_speed_kmh":60,"snapped_lat":21.0,"snapped_lon":105.8,"snap_distance_m":2.5},
				{"point_index":1,"matched":true,"eligible_for_traffic":true,"traversal_key":44,"road_class":"primary","road_class_link":true,"max_speed_kmh":60,"snapped_lat":21.01,"snapped_lon":105.81,"snap_distance_m":3.5}
			]
		}`))
	}))
	defer server.Close()

	client, err := NewClient(Config{
		BaseURLs: []string{server.URL}, CarProfile: "car", MotorcycleProfile: "motorcycle",
		GraphVersion: "test-v1", GPSAccuracy: 6, Timeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	preview, err := client.Preview(context.Background(), location.Trace{
		DriverID: "driver-1",
		Points: []location.CanonicalEvent{
			{Latitude: 21, Longitude: 105.8, RecordedAt: time.Unix(1, 0).UTC(), VehicleType: testPointer("bike")},
			{Latitude: 21.01, Longitude: 105.81, RecordedAt: time.Unix(2, 0).UTC(), VehicleType: testPointer("bike")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Points) != 2 || preview.Points[0].TraversalKey == nil || *preview.Points[0].TraversalKey != 42 {
		t.Fatalf("unexpected preview points: %+v", preview.Points)
	}
	if preview.Points[0].RoadClass != "primary" || preview.Points[0].RoadClassLink || !preview.Points[1].RoadClassLink {
		t.Fatalf("unexpected preview road classes: %+v", preview.Points)
	}
	if preview.DistanceM != 120.5 || preview.DurationMS != 9000 || preview.OriginalDistanceM != 135.25 {
		t.Fatalf("unexpected preview stats: %+v", preview)
	}
	if !strings.Contains(string(preview.Geometry), `"LineString"`) {
		t.Fatalf("unexpected preview geometry: %s", preview.Geometry)
	}
}

func TestMatchConvertsBrokenSequenceToUnmatchedObservations(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(responseWriter http.ResponseWriter, request *http.Request) {
		responseWriter.Header().Set("Content-Type", "application/json")
		responseWriter.WriteHeader(http.StatusBadRequest)
		_, _ = responseWriter.Write([]byte(`{"message":"Sequence is broken for submitted track at initial time step."}`))
	}))
	defer server.Close()

	client, err := NewClient(Config{
		BaseURLs: []string{server.URL}, Profile: "traffic",
		GraphVersion: "test-v1", GPSAccuracy: 10, Timeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}

	points := make([]location.CanonicalEvent, 5)
	for index := range points {
		points[index] = location.CanonicalEvent{
			DriverID: "driver-1", Latitude: 21, Longitude: 105,
			Speed: testPointer(float64(index)), Status: "IN TRIP", VehicleType: testPointer("bike"),
			RecordedAt: time.Unix(int64(index), 0).UTC(),
		}
	}
	observations, err := client.Match(context.Background(), location.Trace{
		DriverID: "driver-1", Points: points, OverlapPoints: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(observations) != 4 {
		t.Fatalf("expected four non-overlap observations, got %d", len(observations))
	}
	for index, observation := range observations {
		expectedPointIndex := index + 1
		if observation.Matched || observation.TrafficEligible {
			t.Fatalf("observation %d was unexpectedly matched", expectedPointIndex)
		}
		if observation.MatchStatus != location.MatchStatusUnmatched {
			t.Fatalf("observation %d match_status = %q, want UNMATCHED", expectedPointIndex, observation.MatchStatus)
		}
		if observation.PointIndex != expectedPointIndex || observation.Speed == nil || *observation.Speed != float64(expectedPointIndex) {
			t.Fatalf("unexpected observation %d: %+v", expectedPointIndex, observation)
		}
	}
}

func TestToObservationsPreservesGraphHopperMatchStatus(t *testing.T) {
	client := &Client{graphVersion: "test-v1"}
	input := location.Trace{
		DriverID: "driver-1",
		Points: []location.CanonicalEvent{
			{RecordedAt: time.Unix(1, 0).UTC()},
			{RecordedAt: time.Unix(2, 0).UTC()},
			{RecordedAt: time.Unix(3, 0).UTC()},
			{RecordedAt: time.Unix(4, 0).UTC()},
		},
	}
	response := matchResponse{MatchedPoints: []matchedPointResponse{
		{PointIndex: 0, MatchStatus: location.MatchStatusMatched, Matched: true, RoadClass: "primary_link"},
		{PointIndex: 1, MatchStatus: location.MatchStatusFiltered},
		{PointIndex: 2, MatchStatus: location.MatchStatusUnmatched},
		{PointIndex: 3, Matched: true},
	}}

	observations, err := client.toObservations(input, response)
	if err != nil {
		t.Fatal(err)
	}
	want := []location.MatchStatus{
		location.MatchStatusMatched,
		location.MatchStatusFiltered,
		location.MatchStatusUnmatched,
		location.MatchStatusMatched,
	}
	for index, observation := range observations {
		if observation.MatchStatus != want[index] {
			t.Fatalf("observation %d match_status = %q, want %q", index, observation.MatchStatus, want[index])
		}
	}
	if observations[0].RoadClass != "primary" || !observations[0].RoadClassLink {
		t.Fatalf("road class was not normalized: %+v", observations[0])
	}
}

func TestMatchClassifiesTemporaryHTTPStatusAsRetryable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(responseWriter http.ResponseWriter, request *http.Request) {
		responseWriter.WriteHeader(http.StatusServiceUnavailable)
		_, _ = responseWriter.Write([]byte("temporarily unavailable"))
	}))
	defer server.Close()

	client, err := NewClient(Config{
		BaseURLs: []string{server.URL}, Profile: "traffic",
		GraphVersion: "test-v1", GPSAccuracy: 10, Timeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Match(context.Background(), location.Trace{
		DriverID: "driver-1", Points: pointsForVehicle("bike", 5),
	})
	if err == nil {
		t.Fatal("expected GraphHopper error")
	}
	var retryable interface{ Retryable() bool }
	if !errors.As(err, &retryable) || !retryable.Retryable() {
		t.Fatalf("expected retryable error, got %v", err)
	}
}

func TestMatchDoesNotClassifyPermanentHTTPStatusAsRetryable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(responseWriter http.ResponseWriter, request *http.Request) {
		responseWriter.WriteHeader(http.StatusNotFound)
		_, _ = responseWriter.Write([]byte("profile not found"))
	}))
	defer server.Close()

	client, err := NewClient(Config{
		BaseURLs: []string{server.URL}, Profile: "traffic",
		GraphVersion: "test-v1", GPSAccuracy: 10, Timeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Match(context.Background(), location.Trace{
		DriverID: "driver-1", Points: pointsForVehicle("car", 5),
	})
	if err == nil {
		t.Fatal("expected GraphHopper error")
	}
	var retryable interface{ Retryable() bool }
	if errors.As(err, &retryable) {
		t.Fatalf("expected permanent error, got %v", err)
	}
}

func TestMatchSelectsProfileByVehicleTypeAndRejectsMixedTrace(t *testing.T) {
	var requestedProfiles []string
	server := httptest.NewServer(http.HandlerFunc(func(responseWriter http.ResponseWriter, request *http.Request) {
		requestedProfiles = append(requestedProfiles, request.URL.Query().Get("profile"))
		responseWriter.Header().Set("Content-Type", "application/json")
		_, _ = responseWriter.Write([]byte(`{"matched_points":[]}`))
	}))
	defer server.Close()

	client, err := NewClient(Config{
		BaseURLs: []string{server.URL}, CarProfile: "car", MotorcycleProfile: "motorcycle",
		GraphVersion: "test-v1", GPSAccuracy: 10, Timeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, vehicleType := range []string{"car", "bike"} {
		if _, err := client.Match(context.Background(), location.Trace{
			DriverID: "driver-1", Points: pointsForVehicle(vehicleType, 2),
		}); err != nil {
			t.Fatal(err)
		}
	}
	mixed := pointsForVehicle("car", 2)
	mixed[1].VehicleType = testPointer("bike")
	if _, err := client.Match(context.Background(), location.Trace{DriverID: "driver-1", Points: mixed}); err == nil {
		t.Fatal("expected mixed vehicle trace to be rejected")
	}
	if len(requestedProfiles) != 2 || requestedProfiles[0] != "car" || requestedProfiles[1] != "motorcycle" {
		t.Fatalf("unexpected requested profiles: %v", requestedProfiles)
	}
}

func pointsForVehicle(vehicleType string, count int) []location.CanonicalEvent {
	points := make([]location.CanonicalEvent, count)
	for index := range points {
		points[index] = location.CanonicalEvent{
			DriverID: "driver-1", VehicleType: testPointer(vehicleType),
			Latitude: 21, Longitude: 105, RecordedAt: time.Unix(int64(index+1), 0).UTC(),
		}
	}
	return points
}
