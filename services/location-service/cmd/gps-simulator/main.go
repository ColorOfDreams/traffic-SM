// gps-simulator là server mô phỏng tài xế: mỗi tài xế chạy trên đường thật
// (tuyến từ GraphHopper) và gửi vị trí GPS tới cổng ingest của Location Service.
// Số tài xế, kịch bản và sự cố giao thông được điều khiển qua API HTTP.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/gps"
	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/sim"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	port := env("SIM_PORT", "8090")
	graphHopperURL := env("GRAPHHOPPER_URL", "http://graphhopper:8989")
	ingestURL := env("INGEST_URL", "http://location-service:8080/v1/ingest")

	bounds, err := parseBounds(env("SIM_BBOX", "106.665,10.750,106.725,10.805"))
	if err != nil {
		return err
	}
	drivers, err := strconv.Atoi(env("SIM_DRIVERS", "50"))
	if err != nil || drivers < 0 {
		return errors.New("SIM_DRIVERS must be a non-negative integer")
	}
	routeWorkers, err := strconv.Atoi(env("SIM_ROUTE_WORKERS", "8"))
	if err != nil || routeWorkers < 1 {
		return errors.New("SIM_ROUTE_WORKERS must be a positive integer")
	}
	senderWorkers, err := strconv.Atoi(env("SIM_SENDER_WORKERS", "4"))
	if err != nil || senderWorkers < 1 {
		return errors.New("SIM_SENDER_WORKERS must be a positive integer")
	}
	batchSize, err := strconv.Atoi(env("SIM_BATCH_SIZE", "500"))
	if err != nil || batchSize < 1 || batchSize > 5000 {
		return errors.New("SIM_BATCH_SIZE must be from 1 to 5000")
	}
	tick, err := time.ParseDuration(env("SIM_TICK", "1s"))
	if err != nil || tick <= 0 {
		return errors.New("SIM_TICK must be a positive duration such as 1s")
	}
	seed := uint64(time.Now().UnixNano())
	if value := env("SIM_SEED", ""); value != "" {
		parsed, err := strconv.ParseUint(value, 10, 64)
		if err != nil {
			return errors.New("SIM_SEED must be an unsigned integer")
		}
		seed = parsed
	}

	events := make(chan []gps.RequestPayload, 64)
	world, err := sim.NewWorld(sim.Config{
		Bounds:       bounds,
		Tick:         tick,
		RouteWorkers: routeWorkers,
		Seed:         seed,
		Hotspots: []sim.Zone{
			{ID: "hotspot-q1", Lat: 10.7769, Lng: 106.7009, RadiusM: 450, SpeedFactor: 0.18},
			{ID: "hotspot-q3", Lat: 10.7860, Lng: 106.6830, RadiusM: 350, SpeedFactor: 0.25},
			{ID: "hotspot-q4", Lat: 10.7650, Lng: 106.6920, RadiusM: 300, SpeedFactor: 0.30},
		},
	}, sim.NewGraphHopperRouter(graphHopperURL, 15*time.Second), events)
	if err != nil {
		return err
	}
	world.SetDrivers(drivers)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	sender := sim.NewSender(ingestURL, batchSize, senderWorkers, &world.Stats)
	go sender.Run(ctx, events)
	go world.Run(ctx)

	server := &http.Server{
		Addr:              ":" + port,
		Handler:           sim.NewServer(world, time.Now),
		ReadHeaderTimeout: 5 * time.Second,
	}
	errs := make(chan error, 1)
	go func() { errs <- server.ListenAndServe() }()
	slog.Info("simulator started", "port", port, "drivers", drivers, "ingest", ingestURL)

	select {
	case <-ctx.Done():
	case err := <-errs:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return server.Shutdown(shutdown)
}

func env(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func parseBounds(value string) (sim.Bounds, error) {
	parts := strings.Split(value, ",")
	if len(parts) != 4 {
		return sim.Bounds{}, errors.New("SIM_BBOX must be minLng,minLat,maxLng,maxLat")
	}
	numbers := make([]float64, 4)
	for index, part := range parts {
		number, err := strconv.ParseFloat(strings.TrimSpace(part), 64)
		if err != nil {
			return sim.Bounds{}, errors.New("SIM_BBOX contains an invalid number")
		}
		numbers[index] = number
	}
	return sim.Bounds{MinLng: numbers[0], MinLat: numbers[1], MaxLng: numbers[2], MaxLat: numbers[3]}, nil
}
