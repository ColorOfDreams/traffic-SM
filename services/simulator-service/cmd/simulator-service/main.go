package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ColorOfDreams/traffic-system/services/simulator-service/internal/replay"
	"github.com/ColorOfDreams/traffic-system/services/simulator-service/internal/routes"
	"github.com/ColorOfDreams/traffic-system/services/simulator-service/internal/simulation"
)

const (
	maxErrorBytes         = 16 * 1024
	minRunDurationSeconds = 15
	maxRunDurationSeconds = 300
)

type runInput struct {
	City              string `json:"city"`
	DriverCount       int    `json:"driver_count"`
	DurationSeconds   int    `json:"duration_seconds"`
	RequestsPerMinute int    `json:"requests_per_minute"`
	BikePercent       int    `json:"bike_percent"`
	Scenario          string `json:"scenario"`
	Seed              int64  `json:"seed"`
}

type runRequest struct {
	City              string `json:"city"`
	DriverCount       int    `json:"driver_count"`
	DurationSeconds   int    `json:"duration_seconds"`
	RequestsPerMinute int    `json:"requests_per_minute"`
	BikePercent       *int   `json:"bike_percent"`
	Scenario          string `json:"scenario"`
	Seed              *int64 `json:"seed"`
}

type runSnapshot struct {
	ID             string          `json:"id"`
	Status         string          `json:"status"`
	Phase          string          `json:"phase"`
	Input          runInput        `json:"input"`
	ExpectedPoints int64           `json:"expected_points"`
	StartedAt      time.Time       `json:"started_at"`
	FinishedAt     *time.Time      `json:"finished_at,omitempty"`
	Error          string          `json:"error,omitempty"`
	VegetaReport   json.RawMessage `json:"vegeta_report,omitempty"`
}

type loadRunner interface {
	Run(context.Context, string, runInput, func(string)) (json.RawMessage, error)
}

type controller struct {
	mu            sync.RWMutex
	runner        loadRunner
	now           func() time.Time
	current       runSnapshot
	cancel        context.CancelFunc
	replayConfig  replay.Config
	replayCurrent replaySnapshot
	replayCancel  context.CancelFunc
}

func newController(runner loadRunner) *controller {
	return &controller{runner: runner, now: time.Now}
}

func (c *controller) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", c.health)
	mux.HandleFunc("POST /runs", c.startRun)
	mux.HandleFunc("GET /runs/current", c.getCurrentRun)
	mux.HandleFunc("POST /runs/current/stop", c.stopCurrentRun)
	mux.HandleFunc("POST /replays", c.startReplay)
	mux.HandleFunc("GET /replays/current", c.getCurrentReplay)
	mux.HandleFunc("POST /replays/current/stop", c.stopCurrentReplay)
	return mux
}

func (c *controller) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (c *controller) startRun(w http.ResponseWriter, request *http.Request) {
	var requestInput runRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, request.Body, 16*1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&requestInput); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "request body must contain exactly one JSON object")
		return
	}
	input := normalizeInput(requestInput)
	if err := validateInput(input); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	c.mu.Lock()
	if c.current.Status == "running" || c.replayCurrent.Status == "running" {
		c.mu.Unlock()
		writeError(w, http.StatusConflict, "a performance run is already active")
		return
	}
	startedAt := c.now().UTC()
	runID := fmt.Sprintf("gps-%d-%s", input.DriverCount, startedAt.Format("20060102-150405.000000000"))
	runContext, cancel := context.WithCancel(context.Background())
	c.current = runSnapshot{
		ID:             runID,
		Status:         "running",
		Phase:          "preparing_routes",
		Input:          input,
		ExpectedPoints: expectedPoints(input),
		StartedAt:      startedAt,
	}
	c.cancel = cancel
	snapshot := c.current
	c.mu.Unlock()

	go c.execute(runContext, runID, input)
	writeJSON(w, http.StatusAccepted, snapshot)
}

func expectedPoints(input runInput) int64 {
	requests := int64(input.RequestsPerMinute) * int64(input.DurationSeconds) / 60
	return int64(actualDriverCount(input)) * requests
}

func actualDriverCount(input runInput) int {
	if input.City == "all" {
		return input.DriverCount * 2
	}
	return input.DriverCount
}

func normalizeInput(input runRequest) runInput {
	bikePercent := 70
	if input.BikePercent != nil {
		bikePercent = *input.BikePercent
	}
	seed := int64(42)
	if input.Seed != nil {
		seed = *input.Seed
	}
	city := strings.ToLower(strings.TrimSpace(input.City))
	if city == "" {
		city = "hanoi"
	}
	scenario := strings.ToLower(strings.TrimSpace(input.Scenario))
	if scenario == "" {
		scenario = simulation.ScenarioNormal
	}
	return runInput{
		City: city, DriverCount: input.DriverCount, DurationSeconds: input.DurationSeconds,
		RequestsPerMinute: input.RequestsPerMinute, BikePercent: bikePercent,
		Scenario: scenario, Seed: seed,
	}
}

func (c *controller) execute(runContext context.Context, runID string, input runInput) {
	report, err := c.runner.Run(runContext, runID, input, func(phase string) {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.current.ID == runID && c.current.Status == "running" {
			c.current.Phase = phase
		}
	})
	finishedAt := c.now().UTC()

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.current.ID != runID {
		return
	}
	c.current.FinishedAt = &finishedAt
	c.cancel = nil
	switch {
	case errors.Is(runContext.Err(), context.Canceled):
		c.current.Status = "stopped"
		c.current.Phase = "stopped"
	case err != nil:
		c.current.Status = "failed"
		c.current.Phase = "failed"
		c.current.Error = err.Error()
	default:
		c.current.Status = "completed"
		c.current.Phase = "completed"
		c.current.VegetaReport = report
	}
}

func (c *controller) getCurrentRun(w http.ResponseWriter, _ *http.Request) {
	c.mu.RLock()
	snapshot := c.current
	c.mu.RUnlock()
	if snapshot.ID == "" {
		writeError(w, http.StatusNotFound, "no performance run has been started")
		return
	}
	writeJSON(w, http.StatusOK, snapshot)
}

func (c *controller) stopCurrentRun(w http.ResponseWriter, _ *http.Request) {
	c.mu.Lock()
	if c.current.Status != "running" || c.cancel == nil {
		c.mu.Unlock()
		writeError(w, http.StatusConflict, "there is no active performance run")
		return
	}
	cancel := c.cancel
	snapshot := c.current
	c.mu.Unlock()

	cancel()
	writeJSON(w, http.StatusAccepted, snapshot)
}

func validateInput(input runInput) error {
	if input.City != "hanoi" && input.City != "hochiminh" && input.City != "all" {
		return errors.New("city must be hanoi, hochiminh, or all")
	}
	if !oneOf(input.DriverCount, 1000, 5000, 10000, 20000, 40000) {
		return errors.New("driver_count must be one of 1000, 5000, 10000, 20000, 40000")
	}
	if input.DurationSeconds < minRunDurationSeconds || input.DurationSeconds > maxRunDurationSeconds {
		return errors.New("duration_seconds must be from 15 to 300")
	}
	if !oneOf(input.RequestsPerMinute, 12, 30, 60) {
		return errors.New("requests_per_minute must be one of 12, 30, 60")
	}
	if input.BikePercent < 0 || input.BikePercent > 100 {
		return errors.New("bike_percent must be from 0 to 100")
	}
	if input.Scenario != simulation.ScenarioNormal && input.Scenario != simulation.ScenarioRushHour &&
		input.Scenario != simulation.ScenarioStopGo && input.Scenario != simulation.ScenarioRealistic {
		return errors.New("scenario must be normal, rush_hour, stop_go, or realistic")
	}
	return nil
}

func oneOf(value int, allowed ...int) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}

type commandRunner struct {
	routeProvider    routeProvider
	routesPerVehicle int
	targetURL        string
	resultDir        string
}

type routeProvider interface {
	City(context.Context, string, int) (routes.Pool, error)
}

func (r commandRunner) Run(ctx context.Context, runID string, input runInput, phase func(string)) (json.RawMessage, error) {
	if err := os.MkdirAll(r.resultDir, 0o750); err != nil {
		return nil, fmt.Errorf("create result directory: %w", err)
	}
	pool := routes.Pool{City: input.City, Generated: time.Now().UTC()}
	cities := []string{input.City}
	if input.City == "all" {
		cities = []string{"hanoi", "hochiminh"}
	}
	for _, city := range cities {
		cityPool, err := r.routeProvider.City(ctx, city, r.routesPerVehicle)
		if err != nil {
			return nil, fmt.Errorf("prepare %s routes: %w", city, err)
		}
		pool.Routes = append(pool.Routes, cityPool.Routes...)
	}
	routePath := filepath.Join(r.resultDir, runID+"-routes.json")
	if err := writeRoutePool(routePath, pool); err != nil {
		return nil, err
	}
	defer os.Remove(routePath)
	phase("running_load")

	resultPath := filepath.Join(r.resultDir, runID+".bin")
	interval := time.Minute / time.Duration(input.RequestsPerMinute)
	generator := exec.CommandContext(ctx, "gps-simulator-targets",
		"--routes", routePath,
		"--url", r.targetURL,
		"--run-id", runID,
		"--drivers", strconv.Itoa(actualDriverCount(input)),
		"--bike-percent", strconv.Itoa(input.BikePercent),
		"--interval", interval.String(),
		"--scenario", input.Scenario,
		"--seed", strconv.FormatInt(input.Seed, 10),
		"--ticks", strconv.FormatInt(int64(input.RequestsPerMinute)*int64(input.DurationSeconds)/60, 10),
	)
	attack := exec.CommandContext(ctx, "vegeta", "attack",
		"-format=json",
		"-lazy",
		"-rate="+strconv.Itoa(input.RequestsPerMinute)+"/m",
		"-duration="+strconv.Itoa(input.DurationSeconds)+"s",
		"-workers=100",
		"-max-workers=2000",
		"-max-body=256",
		"-name="+runID,
		"-output="+resultPath,
	)

	pipeReader, pipeWriter := io.Pipe()
	generator.Stdout = pipeWriter
	attack.Stdin = pipeReader
	var generatorError limitedBuffer
	var attackError limitedBuffer
	generator.Stderr = &generatorError
	attack.Stderr = &attackError

	if err := attack.Start(); err != nil {
		return nil, fmt.Errorf("start vegeta: %w", err)
	}
	if err := generator.Start(); err != nil {
		pipeReader.Close()
		pipeWriter.Close()
		_ = attack.Process.Kill()
		_ = attack.Wait()
		return nil, fmt.Errorf("start GPS generator: %w", err)
	}

	generatorDone := make(chan error, 1)
	go func() {
		err := generator.Wait()
		_ = pipeWriter.CloseWithError(err)
		generatorDone <- err
	}()

	attackWaitErr := attack.Wait()
	_ = pipeReader.Close()
	generatorWaitErr := <-generatorDone
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if attackWaitErr != nil {
		return nil, fmt.Errorf("vegeta attack: %w: %s", attackWaitErr, attackError.String())
	}
	if generatorWaitErr != nil && !expectedGeneratorClose(generatorWaitErr, generatorError.String()) {
		return nil, fmt.Errorf("GPS generator: %w: %s", generatorWaitErr, generatorError.String())
	}

	reportCommand := exec.CommandContext(ctx, "vegeta", "report", "-type=json", resultPath)
	report, err := reportCommand.Output()
	if err != nil {
		return nil, fmt.Errorf("generate vegeta report: %w", err)
	}
	if !json.Valid(report) {
		return nil, errors.New("vegeta returned an invalid JSON report")
	}
	return json.RawMessage(bytes.TrimSpace(report)), nil
}

func expectedGeneratorClose(waitErr error, standardError string) bool {
	if waitErr == nil {
		return true
	}
	message := strings.ToLower(waitErr.Error() + " " + standardError)
	return strings.Contains(message, "broken pipe")
}

func writeRoutePool(path string, pool routes.Pool) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("create route pool file: %w", err)
	}
	encodeErr := json.NewEncoder(file).Encode(pool)
	closeErr := file.Close()
	if encodeErr != nil {
		return fmt.Errorf("encode route pool file: %w", encodeErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close route pool file: %w", closeErr)
	}
	return nil
}

type limitedBuffer struct {
	buffer bytes.Buffer
}

func (b *limitedBuffer) Write(value []byte) (int, error) {
	originalLength := len(value)
	remaining := maxErrorBytes - b.buffer.Len()
	if remaining > 0 {
		if len(value) > remaining {
			value = value[:remaining]
		}
		_, _ = b.buffer.Write(value)
	}
	return originalLength, nil
}

func (b *limitedBuffer) String() string {
	return strings.TrimSpace(b.buffer.String())
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func envOrDefault(name string, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func main() {
	graphHopperTimeout, err := time.ParseDuration(envOrDefault("GRAPHHOPPER_TIMEOUT", "15s"))
	if err != nil {
		log.Fatal("invalid GRAPHHOPPER_TIMEOUT: ", err)
	}
	provider, err := routes.NewProvider(
		strings.Split(envOrDefault("GRAPHHOPPER_URLS", "http://graphhopper-1:8989,http://graphhopper-2:8989"), ","),
		graphHopperTimeout,
	)
	if err != nil {
		log.Fatal(err)
	}
	routesPerVehicle, err := strconv.Atoi(envOrDefault("ROUTES_PER_VEHICLE", "12"))
	if err != nil || routesPerVehicle < 1 || routesPerVehicle > 100 {
		log.Fatal("ROUTES_PER_VEHICLE must be from 1 to 100")
	}
	runner := commandRunner{
		routeProvider: provider, routesPerVehicle: routesPerVehicle,
		targetURL: envOrDefault("TARGET_URL", "http://location-service:8080/locations"),
		resultDir: envOrDefault("RESULT_DIR", "/tmp"),
	}
	controller := newController(runner)
	controller.replayConfig = replay.Config{
		Paths:     strings.Split(envOrDefault("REPLAY_GPS_PATHS", "/data/gps-fake/fake_gps.csv,/data/gps-fake/fake_gps_part_2.csv"), ","),
		TargetURL: envOrDefault("TARGET_URL", "http://location-service:8080/locations"),
	}
	server := &http.Server{
		Addr:              ":" + envOrDefault("PORT", "8090"),
		Handler:           controller.routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Printf("performance controller listening on %s", server.Addr)
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
