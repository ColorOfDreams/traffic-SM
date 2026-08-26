package main

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ColorOfDreams/traffic-system/services/simulator-service/internal/routes"
	"github.com/ColorOfDreams/traffic-system/services/simulator-service/internal/simulation"
)

const csvTimeLayout = "1/2/2006 15:04"

var csvHeader = []string{
	"driver_id", "t_timestamp", "lat", "lng", "bearing", "bearing_acc",
	"horizontal_acc", "speed", "speed_acc", "time_delta", "vertical_acc",
	"status", "vehicle_type", "time", "timestamp", "altitude", "side",
	"delta_time", "distance",
}

type config struct {
	routesPath   string
	targetURL    string
	runID        string
	driverCount  int
	bikePercent  int
	tickInterval time.Duration
	scenario     string
	seed         int64
	ticks        int
}

type vegetaTarget struct {
	Method string              `json:"method"`
	URL    string              `json:"url"`
	Header map[string][]string `json:"header"`
	Body   []byte              `json:"body"`
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := parseFlags()
	if err != nil {
		return err
	}
	pool, err := readRoutePool(cfg.routesPath)
	if err != nil {
		return err
	}
	engine, err := simulation.NewEngine(simulation.Config{
		RunID: cfg.runID, DriverCount: cfg.driverCount, BikePercent: cfg.bikePercent,
		TickInterval: cfg.tickInterval, Seed: cfg.seed, Scenario: cfg.scenario,
	}, pool)
	if err != nil {
		return err
	}
	output := bufio.NewWriterSize(os.Stdout, 1024*1024)
	defer output.Flush()
	if err := writeTargets(output, engine, cfg, time.Now()); err != nil {
		if errors.Is(err, syscall.EPIPE) {
			return nil
		}
		return err
	}
	return nil
}

func parseFlags() (config, error) {
	var cfg config
	flag.StringVar(&cfg.routesPath, "routes", "", "path to a prepared route-pool JSON file")
	flag.StringVar(&cfg.targetURL, "url", "http://location-service:8080/locations", "location-service GPS endpoint")
	flag.StringVar(&cfg.runID, "run-id", "", "unique simulator run identifier")
	flag.IntVar(&cfg.driverCount, "drivers", 0, "number of stateful drivers")
	flag.IntVar(&cfg.bikePercent, "bike-percent", 70, "percentage of motorcycle drivers")
	flag.DurationVar(&cfg.tickInterval, "interval", 5*time.Second, "simulated time between GPS batches")
	flag.StringVar(&cfg.scenario, "scenario", simulation.ScenarioNormal, "normal, rush_hour, stop_go, or realistic")
	flag.Int64Var(&cfg.seed, "seed", 42, "deterministic random seed")
	flag.IntVar(&cfg.ticks, "ticks", 0, "number of targets; zero streams until the consumer closes")
	flag.Parse()

	cfg.routesPath = strings.TrimSpace(cfg.routesPath)
	cfg.targetURL = strings.TrimSpace(cfg.targetURL)
	cfg.runID = strings.TrimSpace(cfg.runID)
	if cfg.routesPath == "" {
		return config{}, errors.New("--routes is required")
	}
	if cfg.targetURL == "" {
		return config{}, errors.New("--url is required")
	}
	if cfg.runID == "" {
		return config{}, errors.New("--run-id is required")
	}
	if cfg.driverCount < 1 || cfg.driverCount > 100_000 {
		return config{}, errors.New("--drivers must be from 1 to 100000")
	}
	if cfg.bikePercent < 0 || cfg.bikePercent > 100 {
		return config{}, errors.New("--bike-percent must be from 0 to 100")
	}
	if cfg.tickInterval <= 0 || cfg.tickInterval > time.Minute {
		return config{}, errors.New("--interval must be positive and at most one minute")
	}
	if cfg.ticks < 0 {
		return config{}, errors.New("--ticks must not be negative")
	}
	return cfg, nil
}

func readRoutePool(path string) (routes.Pool, error) {
	file, err := os.Open(path)
	if err != nil {
		return routes.Pool{}, fmt.Errorf("open route pool: %w", err)
	}
	defer file.Close()
	decoder := json.NewDecoder(io.LimitReader(file, 64<<20))
	decoder.DisallowUnknownFields()
	var pool routes.Pool
	if err := decoder.Decode(&pool); err != nil {
		return routes.Pool{}, fmt.Errorf("decode route pool: %w", err)
	}
	if pool.City != "hanoi" && pool.City != "hochiminh" && pool.City != "all" {
		return routes.Pool{}, errors.New("route pool city must be hanoi, hochiminh, or all")
	}
	return pool, nil
}

func writeTargets(output io.Writer, engine *simulation.Engine, cfg config, startedAt time.Time) error {
	encoder := json.NewEncoder(output)
	headers := map[string][]string{"Content-Type": {"text/csv; charset=utf-8"}}
	for tick := 0; cfg.ticks == 0 || tick < cfg.ticks; tick++ {
		recordedAt := startedAt.Add(time.Duration(tick) * cfg.tickInterval)
		observations := engine.Advance(recordedAt)
		body, err := encodeCSV(observations, cfg.tickInterval, cfg.ticks > 0 && tick == cfg.ticks-1)
		if err != nil {
			return err
		}
		if err := encoder.Encode(vegetaTarget{
			Method: httpMethodPost, URL: cfg.targetURL, Header: headers, Body: body,
		}); err != nil {
			return fmt.Errorf("write Vegeta target: %w", err)
		}
	}
	return nil
}

const httpMethodPost = "POST"

func encodeCSV(observations []simulation.Observation, interval time.Duration, closeTrips bool) ([]byte, error) {
	var body bytes.Buffer
	writer := csv.NewWriter(&body)
	if err := writer.Write(csvHeader); err != nil {
		return nil, err
	}
	for _, observation := range observations {
		if err := writeCSVObservation(writer, observation, observation.RecordedAt, "IN TRIP", observation.SpeedMPS, interval.Seconds(), observation.DistanceM); err != nil {
			return nil, err
		}
	}
	if closeTrips {
		for _, observation := range observations {
			if err := writeCSVObservation(writer, observation, observation.RecordedAt.Add(time.Millisecond), "ONLINE", 0, 0.001, 0); err != nil {
				return nil, err
			}
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, err
	}
	return body.Bytes(), nil
}

func writeCSVObservation(
	writer *csv.Writer,
	observation simulation.Observation,
	recordedAt time.Time,
	status string,
	speedMPS float64,
	deltaSeconds float64,
	distanceM float64,
) error {
	local := recordedAt.In(time.FixedZone("Asia/Ho_Chi_Minh", 7*60*60))
	seconds := float64(local.Second()) + float64(local.Nanosecond())/float64(time.Second)
	return writer.Write([]string{
		observation.DriverID,
		fmt.Sprintf("%02d:%06.3f", local.Minute(), seconds),
		strconv.FormatFloat(observation.Latitude, 'f', 7, 64),
		strconv.FormatFloat(observation.Longitude, 'f', 7, 64),
		strconv.FormatFloat(observation.BearingDegrees, 'f', 3, 64),
		strconv.FormatFloat(observation.BearingAccuracy, 'f', 3, 64),
		strconv.FormatFloat(observation.HorizontalAccuracy, 'f', 3, 64),
		strconv.FormatFloat(speedMPS, 'f', 4, 64),
		strconv.FormatFloat(observation.SpeedAccuracyMPS, 'f', 3, 64),
		strconv.FormatFloat(deltaSeconds, 'f', 3, 64),
		"3",
		status,
		observation.VehicleType,
		local.Format(csvTimeLayout),
		strconv.FormatInt(recordedAt.UnixMilli(), 10),
		"10", "",
		strconv.FormatFloat(deltaSeconds, 'f', 3, 64),
		strconv.FormatFloat(distanceM, 'f', 3, 64),
	})
}
