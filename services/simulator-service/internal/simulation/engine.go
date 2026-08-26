package simulation

import (
	"errors"
	"fmt"
	"math"
	"math/rand"
	"sort"
	"time"

	"github.com/ColorOfDreams/traffic-system/services/simulator-service/internal/routes"
)

const (
	ScenarioNormal    = "normal"
	ScenarioRushHour  = "rush_hour"
	ScenarioStopGo    = "stop_go"
	ScenarioRealistic = "realistic"
)

type Config struct {
	RunID        string
	DriverCount  int
	BikePercent  int
	TickInterval time.Duration
	Seed         int64
	Scenario     string
}

type Observation struct {
	DriverID           string
	VehicleType        string
	RecordedAt         time.Time
	Latitude           float64
	Longitude          float64
	BearingDegrees     float64
	BearingAccuracy    float64
	SpeedMPS           float64
	SpeedAccuracyMPS   float64
	HorizontalAccuracy float64
	DistanceM          float64
}

type preparedRoute struct {
	template   routes.Template
	cumulative []float64
	totalM     float64
	baseSpeed  float64
}

type driverState struct {
	id                   string
	vehicleType          string
	route                *preparedRoute
	progressM            float64
	speedMPS             float64
	phase                float64
	cruiseFactor         float64
	stopRemainingSeconds float64
	noiseEastM           float64
	noiseNorthM          float64
}

type Engine struct {
	config  Config
	random  *rand.Rand
	drivers []driverState
	tick    uint64
}

func NewEngine(config Config, pool routes.Pool) (*Engine, error) {
	if config.RunID == "" {
		return nil, errors.New("run ID is required")
	}
	if config.DriverCount < 1 || config.DriverCount > 100_000 {
		return nil, errors.New("driver count must be from 1 to 100000")
	}
	if config.BikePercent < 0 || config.BikePercent > 100 {
		return nil, errors.New("bike percent must be from 0 to 100")
	}
	if config.TickInterval <= 0 || config.TickInterval > time.Minute {
		return nil, errors.New("tick interval must be positive and at most one minute")
	}
	if config.Scenario != ScenarioNormal && config.Scenario != ScenarioRushHour &&
		config.Scenario != ScenarioStopGo && config.Scenario != ScenarioRealistic {
		return nil, errors.New("scenario must be normal, rush_hour, stop_go, or realistic")
	}

	preparedByCityVehicle := make(map[string]map[string][]*preparedRoute)
	for _, template := range pool.Routes {
		city := template.City
		if city == "" && pool.City != "all" {
			city = pool.City
		}
		if city != "hanoi" && city != "hochiminh" {
			return nil, fmt.Errorf("route %s has invalid city %q", template.ID, city)
		}
		template.City = city
		prepared, err := prepareRoute(template)
		if err != nil {
			return nil, fmt.Errorf("prepare route %s: %w", template.ID, err)
		}
		if preparedByCityVehicle[city] == nil {
			preparedByCityVehicle[city] = map[string][]*preparedRoute{"car": {}, "bike": {}}
		}
		preparedByCityVehicle[city][template.VehicleType] = append(preparedByCityVehicle[city][template.VehicleType], prepared)
	}
	cities := make([]string, 0, len(preparedByCityVehicle))
	for city, preparedByVehicle := range preparedByCityVehicle {
		if config.BikePercent > 0 && len(preparedByVehicle["bike"]) == 0 {
			return nil, fmt.Errorf("route pool has no bike routes for %s", city)
		}
		if config.BikePercent < 100 && len(preparedByVehicle["car"]) == 0 {
			return nil, fmt.Errorf("route pool has no car routes for %s", city)
		}
		cities = append(cities, city)
	}
	if len(cities) == 0 || config.DriverCount%len(cities) != 0 {
		return nil, errors.New("driver count must split evenly across route-pool cities")
	}
	sort.Strings(cities)

	random := rand.New(rand.NewSource(config.Seed))
	engine := &Engine{config: config, random: random, drivers: make([]driverState, config.DriverCount)}
	type driverAssignment struct {
		city        string
		vehicleType string
	}
	driversPerCity := config.DriverCount / len(cities)
	assignments := make([]driverAssignment, 0, config.DriverCount)
	for _, city := range cities {
		bikeCount := int(math.Round(float64(driversPerCity) * float64(config.BikePercent) / 100))
		for index := 0; index < driversPerCity; index++ {
			vehicleType := "car"
			if index < bikeCount {
				vehicleType = "bike"
			}
			assignments = append(assignments, driverAssignment{city: city, vehicleType: vehicleType})
		}
	}
	random.Shuffle(len(assignments), func(left, right int) {
		assignments[left], assignments[right] = assignments[right], assignments[left]
	})

	for index, assignment := range assignments {
		vehicleRoutes := preparedByCityVehicle[assignment.city][assignment.vehicleType]
		route := chooseRoute(vehicleRoutes, config.Scenario, random)
		phase := random.Float64() * 90
		engine.drivers[index] = driverState{
			id:           fmt.Sprintf("sim-%s-%s-%06d", config.RunID, assignment.city, index),
			vehicleType:  assignment.vehicleType,
			route:        route,
			progressM:    random.Float64() * route.totalM,
			cruiseFactor: 0.85 + random.Float64()*0.3,
			phase:        phase,
			noiseEastM:   random.NormFloat64(),
			noiseNorthM:  random.NormFloat64(),
		}
		engine.drivers[index].speedMPS = route.baseSpeed * engine.drivers[index].cruiseFactor *
			initialScenarioFactor(config.Scenario, phase, route.template.RushHourWeight)
	}
	return engine, nil
}

func (engine *Engine) Advance(recordedAt time.Time) []Observation {
	observations := make([]Observation, len(engine.drivers))
	deltaSeconds := engine.config.TickInterval.Seconds()
	elapsedSeconds := float64(engine.tick) * deltaSeconds
	for index := range engine.drivers {
		driver := &engine.drivers[index]
		previousSpeed := driver.speedMPS
		targetSpeed := driver.route.baseSpeed * driver.cruiseFactor *
			scenarioFactor(engine.config.Scenario, elapsedSeconds+driver.phase, driver.route.template.RushHourWeight)
		if engine.config.Scenario == ScenarioRealistic {
			switch {
			case driver.stopRemainingSeconds > 0:
				driver.stopRemainingSeconds = math.Max(0, driver.stopRemainingSeconds-deltaSeconds)
				targetSpeed = 0
			case engine.random.Float64() < math.Min(1, deltaSeconds/180):
				driver.stopRemainingSeconds = 8 + engine.random.Float64()*20
				targetSpeed = 0
			}
		}
		driver.speedMPS = approach(driver.speedMPS, targetSpeed, deltaSeconds)
		distanceM := math.Max(0, (previousSpeed+driver.speedMPS)*0.5*deltaSeconds)
		driver.progressM = math.Mod(driver.progressM+distanceM, driver.route.totalM)
		coordinate, nextCoordinate := coordinateAt(driver.route, driver.progressM)

		driver.noiseEastM = clamp(0.85*driver.noiseEastM+engine.random.NormFloat64()*0.8, -6, 6)
		driver.noiseNorthM = clamp(0.85*driver.noiseNorthM+engine.random.NormFloat64()*0.8, -6, 6)
		noisy := addMeterOffset(coordinate, driver.noiseEastM, driver.noiseNorthM)
		bearingNoise := engine.random.NormFloat64() * 1.5
		speedNoise := engine.random.NormFloat64() * 0.18
		observedSpeed := clamp(driver.speedMPS+speedNoise, 0, 40)
		if driver.speedMPS < 0.15 {
			observedSpeed = 0
		}
		observations[index] = Observation{
			DriverID:           driver.id,
			VehicleType:        driver.vehicleType,
			RecordedAt:         recordedAt,
			Latitude:           noisy[1],
			Longitude:          noisy[0],
			BearingDegrees:     math.Mod(bearingDegrees(coordinate, nextCoordinate)+bearingNoise+360, 360),
			BearingAccuracy:    2 + math.Abs(bearingNoise),
			SpeedMPS:           observedSpeed,
			SpeedAccuracyMPS:   0.35 + math.Abs(speedNoise),
			HorizontalAccuracy: math.Max(3, math.Hypot(driver.noiseEastM, driver.noiseNorthM)+2),
			DistanceM:          distanceM,
		}
	}
	engine.tick++
	return observations
}

func prepareRoute(template routes.Template) (*preparedRoute, error) {
	if template.VehicleType != "car" && template.VehicleType != "bike" {
		return nil, errors.New("vehicle type must be car or bike")
	}
	if len(template.Coordinates) < 3 || template.DistanceM <= 0 || template.DurationMS <= 0 {
		return nil, errors.New("route geometry, distance, and duration must be positive")
	}
	if distanceMeters(template.Coordinates[0], template.Coordinates[len(template.Coordinates)-1]) > 30 {
		return nil, errors.New("route must be closed")
	}
	cumulative := make([]float64, len(template.Coordinates))
	for index := 1; index < len(template.Coordinates); index++ {
		segmentM := distanceMeters(template.Coordinates[index-1], template.Coordinates[index])
		if !finite(segmentM) {
			return nil, errors.New("route contains a non-finite coordinate")
		}
		cumulative[index] = cumulative[index-1] + segmentM
	}
	totalM := cumulative[len(cumulative)-1]
	if totalM <= 10 {
		return nil, errors.New("route geometry is too short")
	}
	baseSpeed := template.DistanceM / (float64(template.DurationMS) / 1000)
	if template.VehicleType == "bike" {
		baseSpeed = clamp(baseSpeed, 3, 13)
	} else {
		baseSpeed = clamp(baseSpeed, 4, 18)
	}
	clone := template
	clone.Coordinates = append([]routes.Coordinate(nil), template.Coordinates...)
	return &preparedRoute{template: clone, cumulative: cumulative, totalM: totalM, baseSpeed: baseSpeed}, nil
}

func coordinateAt(route *preparedRoute, progressM float64) (routes.Coordinate, routes.Coordinate) {
	segmentEnd := sort.Search(len(route.cumulative), func(index int) bool {
		return route.cumulative[index] > progressM
	})
	if segmentEnd <= 0 {
		segmentEnd = 1
	}
	if segmentEnd >= len(route.cumulative) {
		segmentEnd = len(route.cumulative) - 1
	}
	segmentStart := segmentEnd - 1
	startDistance := route.cumulative[segmentStart]
	segmentLength := route.cumulative[segmentEnd] - startDistance
	fraction := 0.0
	if segmentLength > 0 {
		fraction = (progressM - startDistance) / segmentLength
	}
	start := route.template.Coordinates[segmentStart]
	end := route.template.Coordinates[segmentEnd]
	return routes.Coordinate{
		start[0] + (end[0]-start[0])*fraction,
		start[1] + (end[1]-start[1])*fraction,
	}, end
}

func chooseRoute(vehicleRoutes []*preparedRoute, scenario string, random *rand.Rand) *preparedRoute {
	if scenario != ScenarioRushHour {
		return vehicleRoutes[random.Intn(len(vehicleRoutes))]
	}
	totalWeight := 0.0
	for _, route := range vehicleRoutes {
		totalWeight += rushHourSelectionWeight(route.template.RushHourWeight)
	}
	selected := random.Float64() * totalWeight
	for _, route := range vehicleRoutes {
		selected -= rushHourSelectionWeight(route.template.RushHourWeight)
		if selected <= 0 {
			return route
		}
	}
	return vehicleRoutes[len(vehicleRoutes)-1]
}

func rushHourSelectionWeight(weight float64) float64 {
	return 1 + 0.6*clamp(weight-1, 0, 5)
}

func initialScenarioFactor(scenario string, phase, rushHourWeight float64) float64 {
	factor := scenarioFactor(scenario, phase, rushHourWeight)
	return math.Max(factor, 0.15)
}

func scenarioFactor(scenario string, elapsedSeconds, rushHourWeight float64) float64 {
	switch scenario {
	case ScenarioRushHour:
		intensity := clamp((math.Max(1, rushHourWeight)-1)/5, 0, 1)
		cycle := math.Mod(elapsedSeconds, 75)
		if intensity >= 0.8 && cycle < 5+7*intensity {
			return 0.03
		}
		return clamp(0.84-0.68*intensity+0.07*math.Sin(elapsedSeconds/9), 0.06, 0.92)
	case ScenarioStopGo:
		cycle := math.Mod(elapsedSeconds, 90)
		switch {
		case cycle < 25:
			return 0
		case cycle < 40:
			return (cycle - 25) / 15 * 0.85
		default:
			return 0.78 + 0.12*math.Sin(elapsedSeconds/12)
		}
	case ScenarioRealistic:
		return 0.78 + 0.12*math.Sin(elapsedSeconds/45) + 0.06*math.Sin(elapsedSeconds/11)
	default:
		return 0.88 + 0.1*math.Sin(elapsedSeconds/35)
	}
}

func approach(current, target, deltaSeconds float64) float64 {
	maximumChange := 0.8 * deltaSeconds
	if target < current {
		maximumChange = 1.5 * deltaSeconds
	}
	if math.Abs(target-current) <= maximumChange {
		return target
	}
	if target > current {
		return current + maximumChange
	}
	return math.Max(0, current-maximumChange)
}

func addMeterOffset(coordinate routes.Coordinate, eastM, northM float64) routes.Coordinate {
	latitudeRadians := coordinate[1] * math.Pi / 180
	return routes.Coordinate{
		coordinate[0] + eastM/(111_320*math.Cos(latitudeRadians)),
		coordinate[1] + northM/110_540,
	}
}

func bearingDegrees(start, end routes.Coordinate) float64 {
	startLatitude := start[1] * math.Pi / 180
	endLatitude := end[1] * math.Pi / 180
	deltaLongitude := (end[0] - start[0]) * math.Pi / 180
	y := math.Sin(deltaLongitude) * math.Cos(endLatitude)
	x := math.Cos(startLatitude)*math.Sin(endLatitude) -
		math.Sin(startLatitude)*math.Cos(endLatitude)*math.Cos(deltaLongitude)
	return math.Mod(math.Atan2(y, x)*180/math.Pi+360, 360)
}

func distanceMeters(left, right routes.Coordinate) float64 {
	const earthRadiusM = 6_371_000.0
	leftLatitude := left[1] * math.Pi / 180
	rightLatitude := right[1] * math.Pi / 180
	deltaLatitude := (right[1] - left[1]) * math.Pi / 180
	deltaLongitude := (right[0] - left[0]) * math.Pi / 180
	a := math.Sin(deltaLatitude/2)*math.Sin(deltaLatitude/2) +
		math.Cos(leftLatitude)*math.Cos(rightLatitude)*math.Sin(deltaLongitude/2)*math.Sin(deltaLongitude/2)
	return earthRadiusM * 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
}

func clamp(value, minimum, maximum float64) float64 {
	return math.Min(maximum, math.Max(minimum, value))
}

func finite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}
