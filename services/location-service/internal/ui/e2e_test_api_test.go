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
		"fields":{"traversal_key":42,"traffic_status":"CONGESTED","driver_count":2,"updated_at":9999999999999}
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
	wantTileArguments := []string{"GET", "hanoi_edges", "graph-v1_e21_f", "WITHFIELDS"}
	if strings.Join(store.arguments, "|") != strings.Join(wantTileArguments, "|") {
		t.Fatalf("unexpected Tile38 arguments: %#v", store.arguments)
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
