package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/graphhopper"
	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/kafka"
	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/location"
	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/tile38"
	uiapi "github.com/ColorOfDreams/traffic-system/services/location-service/internal/ui"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	config, err := loadConfig()
	if err != nil {
		return err
	}
	if config.MatcherKind != "graphhopper" {
		return fmt.Errorf(
			"MATCHER_KIND=%s is not supported by the end-to-end congestion pipeline; use graphhopper",
			config.MatcherKind,
		)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	producer, err := kafka.NewClient(config.Brokers, config.RawTopic)
	if err != nil {
		return err
	}
	defer producer.Close()

	graphHopperClient, err := graphhopper.NewClient(config.GraphHopper)
	if err != nil {
		return err
	}
	performanceMetrics := location.NewPerformanceMetrics()
	performanceMetrics.ConfigureRuntime(
		config.Congestion.Window, config.Congestion.UpdateInterval, config.EnableDemoControls,
	)
	tripGateStore, err := location.RestoreTripGateStore(ctx, config.Brokers, config.Match.GateStateTopic)
	if err != nil {
		return fmt.Errorf("restore trip gate state: %w", err)
	}
	config.Match.GateStore = tripGateStore
	workerErrors := make(chan error, 1)
	congestionWorkers := make([]*location.Congestion, 0, config.CongestionCount)

	uiStore, err := tile38.Dial(config.Tile38Address)
	if err != nil {
		return fmt.Errorf("connect UI API to Tile38: %w", err)
	}
	defer uiStore.Close()
	if _, err := uiStore.Do("OUTPUT", "json"); err != nil {
		return fmt.Errorf("configure UI API Tile38 output: %w", err)
	}
	e2eStore, err := tile38.Dial(config.Tile38Address)
	if err != nil {
		return fmt.Errorf("connect E2E test API to Tile38: %w", err)
	}
	defer e2eStore.Close()
	if _, err := e2eStore.Do("OUTPUT", "json"); err != nil {
		return fmt.Errorf("configure E2E test API Tile38 output: %w", err)
	}
	e2eTestHandler := uiapi.NewE2ETestHandler(
		producer, e2eStore, config.TrafficCollections, config.TrafficDefaultCity,
		config.GraphHopper.GraphVersion, config.Congestion.Window, config.Congestion.UpdateInterval,
	)

	for workerIndex := range config.MatchCount {
		matchWorker, err := location.NewMatch(config.Match, graphHopperClient, performanceMetrics, e2eTestHandler)
		if err != nil {
			return fmt.Errorf("create match worker %d: %w", workerIndex, err)
		}
		defer matchWorker.Close()
		go runWorker(ctx, workerErrors, fmt.Sprintf("match worker %d", workerIndex), matchWorker.Run)
	}

	for workerIndex := range config.CongestionCount {
		tileStore, err := tile38.Dial(config.Tile38Address)
		if err != nil {
			return fmt.Errorf("connect congestion worker %d to Tile38: %w", workerIndex, err)
		}
		defer tileStore.Close()

		congestionWorker, err := location.NewCongestion(config.Congestion, tileStore, performanceMetrics)
		if err != nil {
			return fmt.Errorf("create congestion worker %d: %w", workerIndex, err)
		}
		defer congestionWorker.Close()
		congestionWorkers = append(congestionWorkers, congestionWorker)
		go runWorker(ctx, workerErrors, fmt.Sprintf("congestion worker %d", workerIndex), congestionWorker.Run)
	}

	handler := http.NewServeMux()
	if config.EnableDemoControls {
		handler.HandleFunc("POST /demo/congestion/flush-now", func(responseWriter http.ResponseWriter, request *http.Request) {
			flushContext, cancel := context.WithTimeout(request.Context(), 10*time.Second)
			defer cancel()
			if err := flushAllCongestionWorkers(flushContext, congestionWorkers); err != nil {
				http.Error(responseWriter, err.Error(), http.StatusInternalServerError)
				return
			}
			responseWriter.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(responseWriter).Encode(map[string]any{
				"status": "flushed", "workers": len(congestionWorkers), "flushed_at": time.Now().UTC(),
			})
		})
	}
	handler.Handle("/ui/", uiapi.NewHandler(uiapi.Config{
		Store: uiStore, Matcher: graphHopperClient, E2ETest: e2eTestHandler,
		Collections: config.TrafficCollections, DefaultCity: config.TrafficDefaultCity,
		GraphVersion: config.GraphHopper.GraphVersion,
	}))
	handler.Handle("/", location.NewHandler(producer, performanceMetrics))

	server := &http.Server{
		Addr:              ":" + config.Port,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}
	serverErrors := make(chan error, 1)
	go func() {
		serverErrors <- server.ListenAndServe()
	}()

	log.Printf(
		"location-service listening on :%s with %d match workers and %d congestion workers",
		config.Port,
		config.MatchCount,
		config.CongestionCount,
	)

	var runError error
	select {
	case <-ctx.Done():
	case err := <-workerErrors:
		runError = err
		log.Printf("location-service stopping after worker failure: %v", err)
		stop()
	case err := <-serverErrors:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			runError = fmt.Errorf("HTTP server stopped: %w", err)
		}
		stop()
	}

	shutdownContext, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelShutdown()
	if err := server.Shutdown(shutdownContext); err != nil && runError == nil {
		runError = fmt.Errorf("shut down HTTP server: %w", err)
	}
	return runError
}

func flushAllCongestionWorkers(ctx context.Context, workers []*location.Congestion) error {
	errorsChannel := make(chan error, len(workers))
	for _, worker := range workers {
		go func(congestion *location.Congestion) {
			errorsChannel <- congestion.FlushNow(ctx)
		}(worker)
	}
	for range workers {
		if err := <-errorsChannel; err != nil {
			return err
		}
	}
	return nil
}

func runWorker(
	ctx context.Context,
	errorsChannel chan<- error,
	name string,
	run func(context.Context) error,
) {
	if err := run(ctx); err != nil {
		select {
		case errorsChannel <- fmt.Errorf("%s stopped: %w", name, err):
		case <-ctx.Done():
		}
	}
}
