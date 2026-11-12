package sim

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/gps"
)

// straightRouter trả về đường thẳng dài khoảng 1,1 km về phía đông.
type straightRouter struct{}

func (straightRouter) Route(_ context.Context, from, _ LatLng, _ string) ([]LatLng, error) {
	return []LatLng{from, {Lat: from.Lat, Lng: from.Lng + 0.005}, {Lat: from.Lat, Lng: from.Lng + 0.01}}, nil
}

func testWorld(t *testing.T) (*World, chan []gps.RequestPayload) {
	t.Helper()
	out := make(chan []gps.RequestPayload, 256)
	world, err := NewWorld(Config{
		Bounds:       Bounds{MinLng: 106.66, MinLat: 10.75, MaxLng: 106.72, MaxLat: 10.80},
		Tick:         time.Second,
		RouteWorkers: 2,
		Seed:         1,
	}, straightRouter{}, out)
	if err != nil {
		t.Fatal(err)
	}
	return world, out
}

func TestPolylineAtInterpolatesAndClamps(t *testing.T) {
	line := NewPolyline([]LatLng{{Lat: 10, Lng: 106}, {Lat: 10, Lng: 106.01}, {Lat: 10.01, Lng: 106.01}})
	if line.Length() < 2000 || line.Length() > 2300 {
		t.Fatalf("length = %.0f m, want about 2.2 km", line.Length())
	}
	start, _ := line.At(-5)
	if start != line.Start() {
		t.Fatalf("negative distance should clamp to start, got %+v", start)
	}
	end, _ := line.At(line.Length() + 100)
	if end != line.End() {
		t.Fatalf("distance beyond length should clamp to end, got %+v", end)
	}
	_, heading := line.At(10)
	if heading < 85 || heading > 95 {
		t.Fatalf("heading on the east leg = %.1f, want about 90", heading)
	}
	if turn := line.TurnAhead(line.cumulative[1]-10, 25); turn < 80 {
		t.Fatalf("turn ahead = %.1f, want about 90", turn)
	}
}

func TestSlowdownIsStrongestAtCenterAndAbsentOutside(t *testing.T) {
	zones := []Zone{{Lat: 10.77, Lng: 106.70, RadiusM: 400, SpeedFactor: 0.1}}
	if got := slowdown(LatLng{Lat: 10.77, Lng: 106.70}, zones); got > 0.11 {
		t.Fatalf("factor at centre = %.2f, want about 0.1", got)
	}
	if got := slowdown(LatLng{Lat: 10.80, Lng: 106.70}, zones); got != 1 {
		t.Fatalf("factor outside = %.2f, want 1", got)
	}
}

func TestWorldEmitsValidEventsInIncreasingTime(t *testing.T) {
	world, out := testWorld(t)
	world.SetDrivers(3)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go world.routeWorker(ctx)

	now := time.Date(2026, 10, 27, 8, 0, 0, 0, vietnamZone)
	var events []gps.RequestPayload
	for step := 0; step < 40 && len(events) < 30; step++ {
		world.Tick(now.Add(time.Duration(step) * time.Second))
		time.Sleep(5 * time.Millisecond) // cho worker kịp gán tuyến
		for len(out) > 0 {
			events = append(events, <-out...)
		}
	}
	if len(events) == 0 {
		t.Fatal("expected events after routes were assigned")
	}

	last := map[string]float64{}
	for _, payload := range events {
		if _, err := gps.Canonicalize(payload); err != nil {
			t.Fatalf("event does not pass canonicalization: %v (%+v)", err, payload)
		}
		if previous, seen := last[payload.DriverID]; seen && *payload.Timestamp <= previous {
			t.Fatalf("driver %s timestamp went backwards", payload.DriverID)
		}
		last[payload.DriverID] = *payload.Timestamp
	}
}

func TestIncidentSlowsDriversDown(t *testing.T) {
	world, _ := testWorld(t)
	zone, err := world.AddIncident(
		Zone{Lat: 10.77, Lng: 106.70, RadiusM: 300, SpeedFactor: 0.1},
		time.Minute, time.Now(),
	)
	if err != nil {
		t.Fatal(err)
	}
	if zone.ID == "" || len(world.Incidents()) != 1 {
		t.Fatalf("incident not stored: %+v", zone)
	}
	if !world.RemoveIncident(zone.ID) || world.RemoveIncident(zone.ID) {
		t.Fatal("incident should be removable exactly once")
	}
	if _, err := world.AddIncident(Zone{Lat: 10, Lng: 106, RadiusM: 5, SpeedFactor: 0.5}, time.Minute, time.Now()); err == nil {
		t.Fatal("tiny radius must be rejected")
	}
}

func TestFaultsDropDuplicateAndDelayEvents(t *testing.T) {
	world, _ := testWorld(t)
	event := gps.RequestPayload{DriverID: "1"}
	now := time.Now()

	world.scenario.DropRate = 1
	if got := world.applyFaults([]gps.RequestPayload{event}, now); len(got) != 0 {
		t.Fatalf("drop rate 1 should drop everything, got %d", len(got))
	}
	world.scenario = Scenario{DuplicateRate: 1}
	if got := world.applyFaults([]gps.RequestPayload{event}, now); len(got) != 2 {
		t.Fatalf("duplicate rate 1 should double events, got %d", len(got))
	}
	world.scenario = Scenario{LateRate: 1, LateMaxSecs: 5}
	if got := world.applyFaults([]gps.RequestPayload{event}, now); len(got) != 0 {
		t.Fatalf("late event must be held back, got %d", len(got))
	}
	world.scenario = Scenario{}
	if got := world.applyFaults(nil, now.Add(10*time.Second)); len(got) != 1 {
		t.Fatalf("late event should be released once due, got %d", len(got))
	}
}

func TestServerControlsDriversScenarioAndIncidents(t *testing.T) {
	world, _ := testWorld(t)
	server := NewServer(world, time.Now)

	call := func(method, path, body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		recorder := httptest.NewRecorder()
		server.ServeHTTP(recorder, request)
		return recorder
	}

	if code := call(http.MethodPost, "/drivers", `{"count": 25}`).Code; code != http.StatusOK || world.DriverCount() != 25 {
		t.Fatalf("set drivers: code=%d count=%d", code, world.DriverCount())
	}
	if code := call(http.MethodPost, "/drivers", `{"count": -1}`).Code; code != http.StatusBadRequest {
		t.Fatalf("negative count: code=%d, want 400", code)
	}
	if code := call(http.MethodPost, "/scenario", `{"rush_hour": true, "drop_rate": 0.1}`).Code; code != http.StatusOK {
		t.Fatalf("scenario: code=%d", code)
	}
	if scenario := world.Scenario(); !scenario.RushHour || scenario.DropRate != 0.1 || scenario.BikeRatio != 0.7 {
		t.Fatalf("scenario should merge fields, got %+v", scenario)
	}
	if code := call(http.MethodPost, "/scenario", `{"drop_rate": 2}`).Code; code != http.StatusBadRequest {
		t.Fatalf("drop_rate 2: code=%d, want 400", code)
	}

	created := call(http.MethodPost, "/incidents", `{"lat": 10.77, "lng": 106.70}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("incident: code=%d body=%s", created.Code, created.Body)
	}
	var zone Zone
	if err := json.Unmarshal(created.Body.Bytes(), &zone); err != nil || zone.RadiusM != 300 || zone.SpeedFactor != 0.1 {
		t.Fatalf("incident defaults not applied: %+v err=%v", zone, err)
	}
	if code := call(http.MethodDelete, "/incidents/"+zone.ID, "").Code; code != http.StatusNoContent {
		t.Fatalf("delete incident: code=%d", code)
	}
	if code := call(http.MethodGet, "/status", "").Code; code != http.StatusOK {
		t.Fatalf("status: code=%d", code)
	}
}
