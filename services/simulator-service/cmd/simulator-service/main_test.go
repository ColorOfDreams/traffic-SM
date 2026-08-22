package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ColorOfDreams/traffic-system/services/simulator-service/internal/simulation"
)

type blockingRunner struct {
	started chan struct{}
}

func (r blockingRunner) Run(ctx context.Context, _ string, _ runInput, phase func(string)) (json.RawMessage, error) {
	phase("running_load")
	close(r.started)
	<-ctx.Done()
	return nil, ctx.Err()
}

type successfulRunner struct{}

func (successfulRunner) Run(context.Context, string, runInput, func(string)) (json.RawMessage, error) {
	return json.RawMessage(`{"requests":12,"success":1}`), nil
}

func TestStartRunValidatesOptions(t *testing.T) {
	server := newController(successfulRunner{}).routes()
	request := httptest.NewRequest(http.MethodPost, "/runs", strings.NewReader(`{
		"driver_count": 3,
		"duration_seconds": 300,
		"requests_per_minute": 12
	}`))
	recorder := httptest.NewRecorder()

	server.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status=%d, want %d; body=%s", recorder.Code, http.StatusBadRequest, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "driver_count") {
		t.Fatalf("body=%q, want driver_count validation", recorder.Body.String())
	}
}

func TestRunLifecycleAndSingleActiveRun(t *testing.T) {
	runner := blockingRunner{started: make(chan struct{})}
	controller := newController(runner)
	controller.now = func() time.Time { return time.Date(2026, 8, 11, 9, 0, 0, 0, time.UTC) }
	server := controller.routes()
	body := `{"city":"hanoi","driver_count":1000,"duration_seconds":300,"requests_per_minute":12,"bike_percent":70,"scenario":"stop_go","seed":99}`

	startRecorder := httptest.NewRecorder()
	server.ServeHTTP(startRecorder, httptest.NewRequest(http.MethodPost, "/runs", strings.NewReader(body)))
	if startRecorder.Code != http.StatusAccepted {
		t.Fatalf("start status=%d, want %d; body=%s", startRecorder.Code, http.StatusAccepted, startRecorder.Body.String())
	}
	<-runner.started

	duplicateRecorder := httptest.NewRecorder()
	server.ServeHTTP(duplicateRecorder, httptest.NewRequest(http.MethodPost, "/runs", strings.NewReader(body)))
	if duplicateRecorder.Code != http.StatusConflict {
		t.Fatalf("duplicate status=%d, want %d", duplicateRecorder.Code, http.StatusConflict)
	}

	statusRecorder := httptest.NewRecorder()
	server.ServeHTTP(statusRecorder, httptest.NewRequest(http.MethodGet, "/runs/current", nil))
	var snapshot runSnapshot
	if err := json.Unmarshal(statusRecorder.Body.Bytes(), &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.Status != "running" || snapshot.Phase != "running_load" || snapshot.ExpectedPoints != 60000 {
		t.Fatalf("snapshot=%+v, want running with 60000 points", snapshot)
	}

	stopRecorder := httptest.NewRecorder()
	server.ServeHTTP(stopRecorder, httptest.NewRequest(http.MethodPost, "/runs/current/stop", nil))
	if stopRecorder.Code != http.StatusAccepted {
		t.Fatalf("stop status=%d, want %d", stopRecorder.Code, http.StatusAccepted)
	}

	deadline := time.Now().Add(time.Second)
	for {
		statusRecorder = httptest.NewRecorder()
		server.ServeHTTP(statusRecorder, httptest.NewRequest(http.MethodGet, "/runs/current", nil))
		if err := json.Unmarshal(statusRecorder.Body.Bytes(), &snapshot); err != nil {
			t.Fatal(err)
		}
		if snapshot.Status == "stopped" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("run did not stop; snapshot=%+v", snapshot)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestExpectedPointsUsesDriverCountRateAndDuration(t *testing.T) {
	input := runInput{
		City:              "hanoi",
		DriverCount:       5000,
		DurationSeconds:   900,
		RequestsPerMinute: 30,
		BikePercent:       70,
		Scenario:          "normal",
	}
	if got := expectedPoints(input); got != 2_250_000 {
		t.Fatalf("expectedPoints()=%d, want 2250000", got)
	}
}

func TestExpectedPointsDoublesDriversForAllCities(t *testing.T) {
	input := runInput{
		City:              "all",
		DriverCount:       1000,
		DurationSeconds:   300,
		RequestsPerMinute: 30,
		BikePercent:       50,
		Scenario:          "rush_hour",
	}
	if got := actualDriverCount(input); got != 2000 {
		t.Fatalf("actualDriverCount()=%d, want 2000", got)
	}
	if got := expectedPoints(input); got != 300_000 {
		t.Fatalf("expectedPoints()=%d, want 300000", got)
	}
}

func TestRunAcceptsCustomDemoDurationAndRealisticScenario(t *testing.T) {
	capturedInput := make(chan runInput, 1)
	runner := runnerFunc(func(_ context.Context, _ string, input runInput, _ func(string)) (json.RawMessage, error) {
		capturedInput <- input
		return json.RawMessage(`{"success":1}`), nil
	})
	server := newController(runner).routes()
	body := `{"driver_count":1000,"duration_seconds":125,"requests_per_minute":12,"scenario":"realistic"}`
	recorder := httptest.NewRecorder()
	server.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/runs", strings.NewReader(body)))
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	select {
	case input := <-capturedInput:
		if input.DurationSeconds != 125 || input.Scenario != simulation.ScenarioRealistic {
			t.Fatalf("input=%+v", input)
		}
	case <-time.After(time.Second):
		t.Fatal("runner did not receive custom demo input")
	}
}

func TestRunAcceptsHoChiMinh(t *testing.T) {
	capturedInput := make(chan runInput, 1)
	runner := runnerFunc(func(_ context.Context, _ string, input runInput, _ func(string)) (json.RawMessage, error) {
		capturedInput <- input
		return json.RawMessage(`{"success":1}`), nil
	})
	server := newController(runner).routes()
	body := `{"city":"hochiminh","driver_count":1000,"duration_seconds":60,"requests_per_minute":12,"scenario":"rush_hour"}`
	recorder := httptest.NewRecorder()
	server.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/runs", strings.NewReader(body)))
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	select {
	case input := <-capturedInput:
		if input.City != "hochiminh" {
			t.Fatalf("city=%q, want hochiminh", input.City)
		}
	case <-time.After(time.Second):
		t.Fatal("runner did not receive Ho Chi Minh input")
	}
}

func TestRunAcceptsAllCities(t *testing.T) {
	capturedInput := make(chan runInput, 1)
	runner := runnerFunc(func(_ context.Context, _ string, input runInput, _ func(string)) (json.RawMessage, error) {
		capturedInput <- input
		return json.RawMessage(`{"success":1}`), nil
	})
	server := newController(runner).routes()
	body := `{"city":"all","driver_count":1000,"duration_seconds":60,"requests_per_minute":12,"bike_percent":50,"scenario":"rush_hour"}`
	recorder := httptest.NewRecorder()
	server.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/runs", strings.NewReader(body)))
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	select {
	case input := <-capturedInput:
		if input.City != "all" || actualDriverCount(input) != 2000 {
			t.Fatalf("input=%+v, want all cities and 2000 actual drivers", input)
		}
	case <-time.After(time.Second):
		t.Fatal("runner did not receive all-cities input")
	}
}

func TestRunRejectsDurationOutsideDemoRange(t *testing.T) {
	server := newController(successfulRunner{}).routes()
	for _, duration := range []int{14, 301} {
		body := fmt.Sprintf(`{"driver_count":1000,"duration_seconds":%d,"requests_per_minute":12}`, duration)
		recorder := httptest.NewRecorder()
		server.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/runs", strings.NewReader(body)))
		if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), "duration_seconds") {
			t.Fatalf("duration=%d status=%d body=%s", duration, recorder.Code, recorder.Body.String())
		}
	}
}

func TestReplayRejectsDurationOutsideDemoRange(t *testing.T) {
	for _, duration := range []int{14, 301} {
		controller := newController(successfulRunner{})
		controller.replayConfig.Paths = []string{"unused.csv"}
		body := fmt.Sprintf(`{"source_start":"2026-07-23T08:28:00+07:00","duration_seconds":%d}`, duration)
		recorder := httptest.NewRecorder()
		controller.routes().ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/replays", strings.NewReader(body)))
		if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), "duration_seconds") {
			t.Fatalf("duration=%d status=%d body=%s", duration, recorder.Code, recorder.Body.String())
		}
	}
}

func TestExpectedGeneratorCloseRecognizesSignalText(t *testing.T) {
	if !expectedGeneratorClose(errors.New("signal: broken pipe"), "") {
		t.Fatal("broken pipe signal must be treated as normal Vegeta shutdown")
	}
	if expectedGeneratorClose(errors.New("exit status 2"), "invalid route pool") {
		t.Fatal("real generator failure must not be ignored")
	}
}

func TestCompletedRunExposesVegetaReport(t *testing.T) {
	controller := newController(successfulRunner{})
	server := controller.routes()
	body := `{"driver_count":5000,"duration_seconds":60,"requests_per_minute":30}`
	recorder := httptest.NewRecorder()
	server.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/runs", strings.NewReader(body)))
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("start status=%d, want %d", recorder.Code, http.StatusAccepted)
	}

	deadline := time.Now().Add(time.Second)
	for {
		statusRecorder := httptest.NewRecorder()
		server.ServeHTTP(statusRecorder, httptest.NewRequest(http.MethodGet, "/runs/current", nil))
		var snapshot runSnapshot
		if err := json.Unmarshal(statusRecorder.Body.Bytes(), &snapshot); err != nil {
			t.Fatal(err)
		}
		if snapshot.Status == "completed" {
			if string(snapshot.VegetaReport) != `{"requests":12,"success":1}` {
				t.Fatalf("report=%s", snapshot.VegetaReport)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("run did not complete; snapshot=%+v", snapshot)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestRunDefaultsHanoiNormalSeventyPercentBikeAndSeed(t *testing.T) {
	capturedInput := make(chan runInput, 1)
	runner := runnerFunc(func(_ context.Context, _ string, input runInput, _ func(string)) (json.RawMessage, error) {
		capturedInput <- input
		return json.RawMessage(`{"success":1}`), nil
	})
	server := newController(runner).routes()
	body := `{"driver_count":1000,"duration_seconds":60,"requests_per_minute":12}`
	recorder := httptest.NewRecorder()
	server.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/runs", strings.NewReader(body)))
	if recorder.Code != http.StatusAccepted {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var captured runInput
	select {
	case captured = <-capturedInput:
	case <-time.After(time.Second):
		t.Fatal("runner did not receive input")
	}
	if captured.City != "hanoi" || captured.BikePercent != 70 || captured.Scenario != "normal" || captured.Seed != 42 {
		t.Fatalf("defaults=%+v", captured)
	}
}

type runnerFunc func(context.Context, string, runInput, func(string)) (json.RawMessage, error)

func (runner runnerFunc) Run(ctx context.Context, runID string, input runInput, phase func(string)) (json.RawMessage, error) {
	return runner(ctx, runID, input, phase)
}
