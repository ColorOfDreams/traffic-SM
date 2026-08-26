package simulation

import (
	"math"
	"testing"
	"time"

	"github.com/ColorOfDreams/traffic-system/services/simulator-service/internal/routes"
)

func TestEngineCreatesExactStableVehicleMix(t *testing.T) {
	engine, err := NewEngine(Config{
		RunID: "mix", DriverCount: 10, BikePercent: 70, TickInterval: 5 * time.Second,
		Seed: 42, Scenario: ScenarioNormal,
	}, testPool())
	if err != nil {
		t.Fatal(err)
	}
	observations := engine.Advance(time.Unix(100, 0))
	bikes := 0
	ids := make(map[string]struct{}, len(observations))
	for _, observation := range observations {
		if observation.VehicleType == "bike" {
			bikes++
		}
		ids[observation.DriverID] = struct{}{}
		if observation.Latitude < 20 || observation.Latitude > 22 ||
			observation.Longitude < 105 || observation.Longitude > 107 {
			t.Fatalf("invalid coordinate: %+v", observation)
		}
	}
	if len(observations) != 10 || len(ids) != 10 || bikes != 7 {
		t.Fatalf("observations=%d ids=%d bikes=%d", len(observations), len(ids), bikes)
	}
}

func TestEngineSplitsDriversExactlyAcrossBothCities(t *testing.T) {
	engine, err := NewEngine(Config{
		RunID: "both-cities", DriverCount: 2000, BikePercent: 50, TickInterval: 5 * time.Second,
		Seed: 42, Scenario: ScenarioRushHour,
	}, dualCityPool())
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]map[string]int{
		"hanoi":     {"bike": 0, "car": 0},
		"hochiminh": {"bike": 0, "car": 0},
	}
	for _, driver := range engine.drivers {
		counts[driver.route.template.City][driver.vehicleType]++
	}
	for city, vehicles := range counts {
		if vehicles["bike"] != 500 || vehicles["car"] != 500 {
			t.Fatalf("%s counts=%v, want 500 bike and 500 car", city, vehicles)
		}
	}
}

func TestEngineIsDeterministicAndContinuous(t *testing.T) {
	config := Config{
		RunID: "same", DriverCount: 20, BikePercent: 50, TickInterval: 5 * time.Second,
		Seed: 99, Scenario: ScenarioNormal,
	}
	left, err := NewEngine(config, testPool())
	if err != nil {
		t.Fatal(err)
	}
	right, err := NewEngine(config, testPool())
	if err != nil {
		t.Fatal(err)
	}
	first := left.Advance(time.Unix(100, 0))
	firstCopy := right.Advance(time.Unix(100, 0))
	second := left.Advance(time.Unix(105, 0))
	for index := range first {
		if first[index] != firstCopy[index] {
			t.Fatalf("seed is not deterministic at driver %d", index)
		}
		distance := distanceMeters(
			routes.Coordinate{first[index].Longitude, first[index].Latitude},
			routes.Coordinate{second[index].Longitude, second[index].Latitude},
		)
		if distance > 150 {
			t.Fatalf("driver %d jumped %.2f meters", index, distance)
		}
		if second[index].RecordedAt.Unix() != 105 || math.IsNaN(second[index].BearingDegrees) {
			t.Fatalf("invalid second observation: %+v", second[index])
		}
	}
}

func TestStopGoDriversAreNotSynchronized(t *testing.T) {
	engine, err := NewEngine(Config{
		RunID: "stop", DriverCount: 100, BikePercent: 80, TickInterval: time.Second,
		Seed: 7, Scenario: ScenarioStopGo,
	}, testPool())
	if err != nil {
		t.Fatal(err)
	}
	observations := engine.Advance(time.Unix(100, 0))
	stopped, moving := 0, 0
	for _, observation := range observations {
		if observation.SpeedMPS < 0.1 {
			stopped++
		} else {
			moving++
		}
	}
	if stopped == 0 || moving == 0 {
		t.Fatalf("stop-go drivers synchronized: stopped=%d moving=%d", stopped, moving)
	}
}

func TestRealisticScenarioHasIndependentStopsAndPlausibleSensors(t *testing.T) {
	engine, err := NewEngine(Config{
		RunID: "realistic", DriverCount: 500, BikePercent: 70, TickInterval: 5 * time.Second,
		Seed: 17, Scenario: ScenarioRealistic,
	}, testPool())
	if err != nil {
		t.Fatal(err)
	}
	stopped, moving := 0, 0
	for tick := 0; tick < 12; tick++ {
		observations := engine.Advance(time.Unix(int64(100+tick*5), 0))
		for _, observation := range observations {
			if observation.SpeedMPS < 0.1 {
				stopped++
			} else {
				moving++
			}
			if observation.HorizontalAccuracy < 3 || observation.HorizontalAccuracy >= 20 ||
				observation.SpeedAccuracyMPS <= 0 || observation.SpeedAccuracyMPS > 5 ||
				observation.BearingAccuracy <= 0 || observation.DistanceM < 0 {
				t.Fatalf("implausible realistic observation: %+v", observation)
			}
		}
	}
	if stopped == 0 || moving == 0 {
		t.Fatalf("realistic scenario needs stopped and moving samples: stopped=%d moving=%d", stopped, moving)
	}
}

func TestRushHourConcentratesDriversOnWeightedHotspot(t *testing.T) {
	pool := weightedRushHourPool()
	engine, err := NewEngine(Config{
		RunID: "rush-weight", DriverCount: 1000, BikePercent: 100, TickInterval: 5 * time.Second,
		Seed: 42, Scenario: ScenarioRushHour,
	}, pool)
	if err != nil {
		t.Fatal(err)
	}
	hotspotDrivers := 0
	for _, driver := range engine.drivers {
		if driver.route.template.RushHourWeight == 8 {
			hotspotDrivers++
		}
	}
	if hotspotDrivers < 700 || hotspotDrivers > 850 {
		t.Fatalf("hotspot drivers=%d, want a strong but non-exclusive 70-85%% concentration", hotspotDrivers)
	}
}

func TestRushHourFactorsCoverAllCongestionBands(t *testing.T) {
	tests := []struct {
		weight float64
		min    float64
		max    float64
	}{
		{weight: 1, min: 0.7, max: 1},
		{weight: 3, min: 0.5, max: 0.7},
		{weight: 4, min: 0.2, max: 0.5},
		{weight: 6, min: 0, max: 0.2},
	}
	for _, test := range tests {
		factor := scenarioFactor(ScenarioRushHour, 30, test.weight)
		if factor < test.min || factor >= test.max {
			t.Fatalf("weight %.0f factor=%.3f, want [%.1f, %.1f)", test.weight, factor, test.min, test.max)
		}
	}
}

func TestRushHourHotspotProducesStopAndGoCongestionSpeed(t *testing.T) {
	pool := weightedRushHourPool()
	pool.Routes = []routes.Template{pool.Routes[1]}
	engine, err := NewEngine(Config{
		RunID: "rush-speed", DriverCount: 200, BikePercent: 100, TickInterval: 5 * time.Second,
		Seed: 7, Scenario: ScenarioRushHour,
	}, pool)
	if err != nil {
		t.Fatal(err)
	}
	totalSpeed := 0.0
	stopped := 0
	count := 0
	for tick := 0; tick < 12; tick++ {
		for _, observation := range engine.Advance(time.Unix(int64(100+tick*5), 0)) {
			totalSpeed += observation.SpeedMPS
			count++
			if observation.SpeedMPS < 0.1 {
				stopped++
			}
		}
	}
	if averageSpeed := totalSpeed / float64(count); averageSpeed >= 3 {
		t.Fatalf("average hotspot speed=%.2f m/s, want below 3", averageSpeed)
	}
	if stopped == 0 {
		t.Fatal("rush-hour hotspot must include stopped observations")
	}
}

func testPool() routes.Pool {
	coordinates := []routes.Coordinate{
		{105.84, 21.02},
		{105.85, 21.02},
		{105.85, 21.03},
		{105.84, 21.03},
		{105.84, 21.02},
	}
	return routes.Pool{City: "hanoi", Routes: []routes.Template{
		{ID: "car", VehicleType: "car", DistanceM: 4000, DurationMS: 400_000, Coordinates: coordinates},
		{ID: "bike", VehicleType: "bike", DistanceM: 4000, DurationMS: 500_000, Coordinates: coordinates},
	}}
}

func weightedRushHourPool() routes.Pool {
	coordinates := []routes.Coordinate{
		{105.80, 21.03}, {105.81, 21.03}, {105.81, 21.04}, {105.80, 21.04}, {105.80, 21.03},
	}
	return routes.Pool{City: "hanoi", Routes: []routes.Template{
		{ID: "regular-bike", VehicleType: "bike", DistanceM: 4000, DurationMS: 500_000, RushHourWeight: 1, Coordinates: coordinates},
		{ID: "hotspot-bike", VehicleType: "bike", DistanceM: 4000, DurationMS: 500_000, RushHourWeight: 8, Coordinates: coordinates},
	}}
}

func dualCityPool() routes.Pool {
	hanoi := testPool().Routes
	hochiminhCoordinates := []routes.Coordinate{
		{106.70, 10.77}, {106.71, 10.77}, {106.71, 10.78}, {106.70, 10.78}, {106.70, 10.77},
	}
	return routes.Pool{City: "all", Routes: []routes.Template{
		{ID: "hanoi-car", City: "hanoi", VehicleType: "car", DistanceM: 4000, DurationMS: 400_000, RushHourWeight: 3, Coordinates: hanoi[0].Coordinates},
		{ID: "hanoi-bike", City: "hanoi", VehicleType: "bike", DistanceM: 4000, DurationMS: 500_000, RushHourWeight: 3, Coordinates: hanoi[1].Coordinates},
		{ID: "hochiminh-car", City: "hochiminh", VehicleType: "car", DistanceM: 4000, DurationMS: 400_000, RushHourWeight: 3, Coordinates: hochiminhCoordinates},
		{ID: "hochiminh-bike", City: "hochiminh", VehicleType: "bike", DistanceM: 4000, DurationMS: 500_000, RushHourWeight: 3, Coordinates: hochiminhCoordinates},
	}}
}
