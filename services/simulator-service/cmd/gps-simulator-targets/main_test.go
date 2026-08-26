package main

import (
	"bytes"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ColorOfDreams/traffic-system/services/simulator-service/internal/routes"
	"github.com/ColorOfDreams/traffic-system/services/simulator-service/internal/simulation"
)

func TestWriteTargetsClosesEveryDriverInFinalBatch(t *testing.T) {
	engine, err := simulation.NewEngine(simulation.Config{
		RunID: "target", DriverCount: 4, BikePercent: 50, TickInterval: 5 * time.Second,
		Seed: 42, Scenario: simulation.ScenarioNormal,
	}, targetTestPool())
	if err != nil {
		t.Fatal(err)
	}
	cfg := config{targetURL: "http://location/locations", tickInterval: 5 * time.Second, ticks: 1}
	startedAt := time.Date(2026, 8, 12, 1, 2, 3, 400_000_000, time.UTC)
	var output bytes.Buffer
	if err := writeTargets(&output, engine, cfg, startedAt); err != nil {
		t.Fatal(err)
	}

	var encoded struct {
		Method string              `json:"method"`
		URL    string              `json:"url"`
		Header map[string][]string `json:"header"`
		Body   string              `json:"body"`
	}
	if err := json.Unmarshal(output.Bytes(), &encoded); err != nil {
		t.Fatal(err)
	}
	body, err := base64.StdEncoding.DecodeString(encoded.Body)
	if err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(bytes.NewReader(body)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if encoded.Method != "POST" || encoded.URL != cfg.targetURL || len(records) != 9 {
		t.Fatalf("target=%+v rows=%d", encoded, len(records))
	}
	vehicleTypes := map[string]int{}
	for _, record := range records[1:5] {
		vehicleTypes[record[12]]++
		if !strings.HasPrefix(record[0], "sim-target-") || record[11] != "IN TRIP" || record[13] != "8/12/2026 08:02" || record[14] != "1786496523400" {
			t.Fatalf("unexpected record: %#v", record)
		}
		for _, field := range []int{5, 6, 8, 18} {
			value, parseErr := strconv.ParseFloat(record[field], 64)
			if parseErr != nil || value < 0 {
				t.Fatalf("record field %d must be a non-negative number: %#v", field, record)
			}
		}
	}
	if vehicleTypes["car"] != 2 || vehicleTypes["bike"] != 2 {
		t.Fatalf("vehicle mix=%v", vehicleTypes)
	}
	for index, record := range records[5:] {
		if record[0] != records[index+1][0] || record[11] != "ONLINE" || record[7] != "0.0000" || record[14] != "1786496523401" {
			t.Fatalf("unexpected trip closure: %#v", record)
		}
	}
}

func TestWriteTargetsOnlyClosesTripsInLastBatch(t *testing.T) {
	engine, err := simulation.NewEngine(simulation.Config{
		RunID: "target", DriverCount: 2, BikePercent: 50, TickInterval: 5 * time.Second,
		Seed: 42, Scenario: simulation.ScenarioNormal,
	}, targetTestPool())
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := writeTargets(&output, engine, config{targetURL: "http://location/locations", tickInterval: 5 * time.Second, ticks: 2}, time.Now()); err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSpace(output.Bytes()), []byte("\n"))
	if len(lines) != 2 {
		t.Fatalf("targets=%d, want 2", len(lines))
	}
	for index, line := range lines {
		var encoded struct {
			Body string `json:"body"`
		}
		if err := json.Unmarshal(line, &encoded); err != nil {
			t.Fatal(err)
		}
		body, err := base64.StdEncoding.DecodeString(encoded.Body)
		if err != nil {
			t.Fatal(err)
		}
		records, err := csv.NewReader(bytes.NewReader(body)).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		wantRows := 3
		if index == 1 {
			wantRows = 5
		}
		if len(records) != wantRows {
			t.Fatalf("batch %d rows=%d, want %d", index, len(records), wantRows)
		}
	}
}

func targetTestPool() routes.Pool {
	coordinates := []routes.Coordinate{{105.84, 21.02}, {105.85, 21.02}, {105.85, 21.03}, {105.84, 21.02}}
	return routes.Pool{City: "hanoi", Routes: []routes.Template{
		{ID: "car", VehicleType: "car", DistanceM: 3000, DurationMS: 300_000, Coordinates: coordinates},
		{ID: "bike", VehicleType: "bike", DistanceM: 3000, DurationMS: 400_000, Coordinates: coordinates},
	}}
}
