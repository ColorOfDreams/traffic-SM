package ui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/location"
)

type e2eProducerStub struct {
	events []location.CanonicalEvent
}

func (producer *e2eProducerStub) Produce(
	_ context.Context,
	event location.CanonicalEvent,
	completed func(error),
) {
	producer.events = append(producer.events, event)
	completed(nil)
}

func TestE2ERunTracksProductionPipelineByGeneratedDriver(t *testing.T) {
	producer := &e2eProducerStub{}
	store := &storeStub{response: `{
		"ok":true,
		"fields":{"traversal_key":42,"traffic_status":"CONGESTED","bike_driver_count":2,"bike_updated_at":9999999999999}
	}`}
	e2e := NewE2ETestHandler(
		producer,
		store,
		map[string]string{"hanoi": "hanoi_edges"},
		"hanoi",
		"graph-v1",
		3*time.Minute,
		30*time.Second,
	)
	handler := NewHandler(Config{E2ETest: e2e})
	csv := strings.Join([]string{
		"driver_id,t_timestamp,lat,lng,bearing,bearing_acc,horizontal_acc,speed,speed_acc,time_delta,vertical_acc,status,vehicle_type,time,timestamp,altitude,side,delta_time,distance",
		"source-driver,00:00.0,21.0281951,105.8435717,225,5,10,0,0.5,0,3,IN TRIP,bike,8/10/2026 15:00,1786348800,10,,0,0",
	}, "\n")
	createRequest := httptest.NewRequest(
		http.MethodPost,
		"/ui/e2e-test/runs?driver_count=2&expected_traversal_key=42",
		strings.NewReader(csv),
	)
	createResponse := httptest.NewRecorder()

	handler.ServeHTTP(createResponse, createRequest)

	if createResponse.Code != http.StatusAccepted {
		t.Fatalf("unexpected create status %d: %s", createResponse.Code, createResponse.Body.String())
	}
	var created E2ERunResponse
	if err := json.Unmarshal(createResponse.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if len(producer.events) != 2 || len(created.DriverIDs) != 2 ||
		producer.events[0].DriverID != created.DriverIDs[0] || producer.events[1].DriverID != created.DriverIDs[1] {
		t.Fatalf("events were not cloned with run-specific drivers: events=%+v response=%+v", producer.events, created)
	}
	if created.DebugTrace == nil || len(created.DebugTrace.InputDecisions) != 1 ||
		created.DebugTrace.InputDecisions[0].Decision != "accepted" {
		t.Fatalf("unexpected debug trace: %#v", created.DebugTrace)
	}

	traversalKey := int64(42)
	for _, driverID := range created.DriverIDs {
		e2e.Matched(location.Trace{DriverID: driverID}, []location.MatchedObservation{{
			GraphVersion: "graph-v1", DriverID: driverID, PointIndex: 0, Speed: floatPointer(0),
			Matched: true, TrafficEligible: true, TraversalKey: &traversalKey,
		}}, time.Millisecond)
	}
	e2e.Matched(location.Trace{DriverID: "unrelated-driver"}, []location.MatchedObservation{{
		DriverID: "unrelated-driver", Matched: true, TraversalKey: &traversalKey,
	}}, time.Millisecond)

	getRequest := httptest.NewRequest(http.MethodGet, "/ui/e2e-test/runs/"+created.RunID, nil)
	getRequest.SetPathValue("runID", created.RunID)
	getResponse := httptest.NewRecorder()
	handler.ServeHTTP(getResponse, getRequest)

	if getResponse.Code != http.StatusOK {
		t.Fatalf("unexpected get status %d: %s", getResponse.Code, getResponse.Body.String())
	}
	var result E2ERunResponse
	if err := json.Unmarshal(getResponse.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Status != "complete" || len(result.Stages) != 6 || result.Stages[3].Count != 2 {
		t.Fatalf("unexpected E2E result: %+v", result)
	}
	congestionDetails, ok := result.Stages[4].Details.(map[string]any)
	if !ok || congestionDetails["aggregation_method"] != "5m_event_time_weighted_ratio_average" {
		t.Fatalf("unexpected congestion details: %#v", result.Stages[4].Details)
	}
	wantTileArguments := []string{"GET", "hanoi_edges", "graph-v1_e21_f", "WITHFIELDS"}
	if strings.Join(store.arguments, "|") != strings.Join(wantTileArguments, "|") {
		t.Fatalf("unexpected Tile38 arguments: %#v", store.arguments)
	}
}

func TestE2ERunPreservesSourceDriverGroupsWithoutMultiplyingRows(t *testing.T) {
	producer := &e2eProducerStub{}
	e2e := NewE2ETestHandler(
		producer, &storeStub{}, map[string]string{"hanoi": "hanoi_edges"},
		"hanoi", "graph-v1", 3*time.Minute, 30*time.Second,
	)
	handler := NewHandler(Config{E2ETest: e2e})
	csv := strings.Join([]string{
		"driver_id,t_timestamp,lat,lng,bearing,bearing_acc,horizontal_acc,speed,speed_acc,time_delta,vertical_acc,status,vehicle_type,time,timestamp,altitude,side,delta_time,distance",
		"source-a,00:00.0,21.0281,105.8435,225,5,10,3,0.5,0,3,IN TRIP,bike,8/10/2026 15:00,1786348800,10,,0,0",
		"source-a,00:05.0,21.0282,105.8436,225,5,10,3,0.5,5,3,IN TRIP,bike,8/10/2026 15:00,1786348805,10,,5,15",
		"source-a,00:10.0,21.0283,105.8437,225,5,10,3,0.5,5,3,IN TRIP,bike,8/10/2026 15:00,1786348810,10,,5,15",
		"source-a,00:15.0,21.0284,105.8438,225,5,10,3,0.5,5,3,IN TRIP,bike,8/10/2026 15:00,1786348815,10,,5,15",
		"source-a,00:20.0,21.0285,105.8439,225,5,10,3,0.5,5,3,IN TRIP,bike,8/10/2026 15:00,1786348820,10,,5,15",
		"source-b,00:20.0,21.0281,105.8435,225,5,10,0,0.5,0,3,ONLINE,bike,8/10/2026 15:00,1786348820,10,,0,0",
	}, "\n")
	request := httptest.NewRequest(
		http.MethodPost,
		"/ui/e2e-test/runs?driver_count=20&preserve_source_drivers=true",
		strings.NewReader(csv),
	)
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusAccepted {
		t.Fatalf("unexpected create status %d: %s", response.Code, response.Body.String())
	}
	var created E2ERunResponse
	if err := json.Unmarshal(response.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if len(producer.events) != 6 || len(created.DriverIDs) != 2 {
		t.Fatalf("source rows or driver groups were multiplied: events=%d drivers=%d", len(producer.events), len(created.DriverIDs))
	}
	if created.Stages[1].Expected != 6 || created.Stages[2].Expected != 5 || created.Stages[3].Expected != 5 {
		t.Fatalf("raw and matching expectations were not separated: %+v", created.Stages)
	}
	if producer.events[0].DriverID != producer.events[4].DriverID || producer.events[0].DriverID == producer.events[5].DriverID {
		t.Fatalf("source driver grouping was not preserved: %+v", producer.events)
	}
	e2e.Dropped(created.DriverIDs[0], 5, "test_terminal_drop")
	resolved := e2e.snapshot(created.RunID)
	if resolved.Stages[2].Status != "complete" || resolved.Stages[2].Count != 5 || resolved.Stages[3].Expected != 0 {
		t.Fatalf("dropped points did not resolve matching stage: %+v", resolved.Stages)
	}
}

func TestE2ERunWithSourceDriversCompletesAtProductionCongestionMinimum(t *testing.T) {
	store := &storeStub{response: `{
		"ok":true,
		"fields":{"bike_driver_count":5,"bike_updated_at":2000}
	}`}
	handler := NewE2ETestHandler(
		&e2eProducerStub{}, store, map[string]string{"hanoi": "hanoi_edges"},
		"hanoi", "graph-v1", 3*time.Minute, 30*time.Second,
	)
	traversalKey := int64(42)
	_, fresh := handler.readTile38(e2eRun{
		collection: "hanoi_edges", startedAt: time.UnixMilli(1000), driverCount: 10,
		preserveSourceDrivers: true, vehicleTypes: []string{"bike"},
	}, &traversalKey)
	if !fresh {
		t.Fatal("preserved multi-route run did not complete at the production minimum of five drivers")
	}
}

func floatPointer(value float64) *float64 { return &value }

func TestE2ERunRejectsInvalidDriverCountBeforePublishing(t *testing.T) {
	producer := &e2eProducerStub{}
	e2e := NewE2ETestHandler(
		producer, &storeStub{}, map[string]string{"hanoi": "hanoi_edges"},
		"hanoi", "graph-v1", 3*time.Minute, 30*time.Second,
	)
	handler := NewHandler(Config{E2ETest: e2e})
	request := httptest.NewRequest(http.MethodPost, "/ui/e2e-test/runs?driver_count=0", strings.NewReader("ignored"))
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusBadRequest || len(producer.events) != 0 {
		t.Fatalf("unexpected response %d, events=%d", response.Code, len(producer.events))
	}
}
