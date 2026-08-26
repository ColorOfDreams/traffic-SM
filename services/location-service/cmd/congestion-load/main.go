package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/location"
	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/tile38"
	"github.com/twmb/franz-go/pkg/kgo"
)

const (
	segmentCount       = 5000
	driversPerType     = 25000
	recordsPerSecond   = 10000
	congestionWorkers  = 4
	congestionPollSize = 10000
)

type config struct {
	brokers       []string
	topic         string
	consumerGroup string
	tile38Address string
	collection    string
	duration      time.Duration
	postWait      time.Duration
	ratio         float64
}

type segment struct {
	graphVersion string
	traversalKey int64
	roadClass    string
}

type scanResponse struct {
	OK      bool     `json:"ok"`
	Fields  []string `json:"fields"`
	Objects []struct {
		Fields []any `json:"fields"`
	} `json:"objects"`
	Cursor int `json:"cursor"`
}

type report struct {
	StartedAt            time.Time                    `json:"started_at"`
	FinishedAt           time.Time                    `json:"finished_at"`
	DurationSeconds      int64                        `json:"duration_seconds"`
	PostWaitSeconds      int64                        `json:"post_wait_seconds"`
	TargetRecordsPerSec  int                          `json:"target_records_per_second"`
	DriverCount          int                          `json:"driver_count"`
	SegmentCount         int                          `json:"segment_count"`
	Produced             uint64                       `json:"produced"`
	ProduceFailed        uint64                       `json:"produce_failed"`
	SlowTicks            uint64                       `json:"slow_ticks"`
	MaximumTickLatencyMS float64                      `json:"maximum_tick_latency_ms"`
	Metrics              location.PerformanceSnapshot `json:"metrics"`
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	cfg, err := parseConfig()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	scanStore, err := tile38.Dial(cfg.tile38Address)
	if err != nil {
		return err
	}
	defer scanStore.Close()
	if _, err := scanStore.Do("OUTPUT", "json"); err != nil {
		return err
	}
	segments, err := loadSegments(scanStore, cfg.collection, segmentCount)
	if err != nil {
		return err
	}

	metrics := location.NewPerformanceMetrics()
	workerErrors := make(chan error, congestionWorkers)
	workers := make([]*location.Congestion, 0, congestionWorkers)
	for workerIndex := range congestionWorkers {
		store, dialErr := tile38.Dial(cfg.tile38Address)
		if dialErr != nil {
			return dialErr
		}
		if _, outputErr := store.Do("OUTPUT", "json"); outputErr != nil {
			store.Close()
			return outputErr
		}
		worker, workerErr := location.NewCongestion(location.CongestionConfig{
			Brokers: cfg.brokers, MatchedTopic: cfg.topic, ConsumerGroup: cfg.consumerGroup,
			Collections: []string{cfg.collection}, Window: 5 * time.Minute,
			UpdateInterval: 5 * time.Minute, PollSize: congestionPollSize,
		}, store, metrics)
		if workerErr != nil {
			store.Close()
			return workerErr
		}
		workers = append(workers, worker)
		go func(index int) {
			if runErr := worker.Run(ctx); runErr != nil && ctx.Err() == nil {
				workerErrors <- fmt.Errorf("congestion worker %d: %w", index, runErr)
			}
		}(workerIndex)
	}
	defer func() {
		stop()
		for _, worker := range workers {
			worker.Close()
		}
	}()

	producer, err := kgo.NewClient(
		kgo.SeedBrokers(cfg.brokers...),
		kgo.DefaultProduceTopic(cfg.topic),
		kgo.RequiredAcks(kgo.AllISRAcks()),
		kgo.ProducerBatchCompression(kgo.Lz4Compression()),
		kgo.ProducerLinger(5*time.Millisecond),
		kgo.MaxBufferedRecords(500000),
	)
	if err != nil {
		return err
	}
	defer producer.Close()
	if err := producer.Ping(ctx); err != nil {
		return fmt.Errorf("connect to Kafka: %w", err)
	}

	log.Printf("loaded %d real segments; waiting for consumer group assignment", len(segments))
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(3 * time.Second):
	}

	startedAt := time.Now().UTC()
	var produced atomic.Uint64
	var produceFailed atomic.Uint64
	var slowTicks uint64
	var maximumTickLatency time.Duration
	tickCount := int(cfg.duration / time.Second)
	for second := range tickCount {
		tickStarted := time.Now()
		if err := produceSecond(ctx, producer, cfg.topic, segments, second, startedAt.Add(time.Duration(second)*time.Second), cfg.ratio, &produced, &produceFailed); err != nil {
			return err
		}
		latency := time.Since(tickStarted)
		if latency > maximumTickLatency {
			maximumTickLatency = latency
		}
		if latency > time.Second {
			slowTicks++
		} else {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case workerErr := <-workerErrors:
				return workerErr
			case <-time.After(time.Second - latency):
			}
		}
	}
	if err := producer.Flush(ctx); err != nil {
		return fmt.Errorf("flush producer: %w", err)
	}
	log.Printf("produced %d records; waiting %s for final congestion flush", produced.Load(), cfg.postWait)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case workerErr := <-workerErrors:
		return workerErr
	case <-time.After(cfg.postWait):
	}

	result := report{
		StartedAt: startedAt, FinishedAt: time.Now().UTC(),
		DurationSeconds: int64(cfg.duration / time.Second), PostWaitSeconds: int64(cfg.postWait / time.Second),
		TargetRecordsPerSec: recordsPerSecond, DriverCount: driversPerType * 2, SegmentCount: len(segments),
		Produced: produced.Load(), ProduceFailed: produceFailed.Load(), SlowTicks: slowTicks,
		MaximumTickLatencyMS: float64(maximumTickLatency) / float64(time.Millisecond), Metrics: metrics.Snapshot(),
	}
	encoded, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(encoded))
	return nil
}

func parseConfig() (config, error) {
	var brokers string
	var cfg config
	flag.StringVar(&brokers, "brokers", "localhost:19092", "comma-separated Kafka brokers")
	flag.StringVar(&cfg.topic, "topic", "", "fresh Kafka topic with 8 partitions")
	flag.StringVar(&cfg.consumerGroup, "consumer-group", "", "fresh Kafka consumer group")
	flag.StringVar(&cfg.tile38Address, "tile38", "localhost:9851", "Tile38 address")
	flag.StringVar(&cfg.collection, "collection", "hanoi_graph_edges_vietnam_20260730_motorcycle_v1", "performance Tile38 collection")
	flag.DurationVar(&cfg.duration, "duration", 10*time.Minute, "production duration")
	flag.DurationVar(&cfg.postWait, "post-wait", 30*time.Second, "wait for the final congestion flush")
	flag.Float64Var(&cfg.ratio, "ratio", 0.6, "speed/reference-speed ratio")
	flag.Parse()
	cfg.brokers = strings.Split(brokers, ",")
	if cfg.topic == "" || cfg.consumerGroup == "" {
		return config{}, errors.New("--topic and --consumer-group are required and must be unique per run")
	}
	if cfg.duration <= 0 || cfg.duration%time.Second != 0 || cfg.postWait < 0 {
		return config{}, errors.New("--duration must be positive whole seconds and --post-wait must not be negative")
	}
	if cfg.ratio <= 0 || cfg.ratio > 1 {
		return config{}, errors.New("--ratio must be in (0,1]")
	}
	return cfg, nil
}

func loadSegments(store *tile38.Client, collection string, wanted int) ([]segment, error) {
	segments := make([]segment, 0, wanted)
	cursor := 0
	for len(segments) < wanted {
		response, err := store.Do("SCAN", collection, "CURSOR", strconv.Itoa(cursor), "LIMIT", "1000")
		if err != nil {
			return nil, err
		}
		var decoded scanResponse
		if err := json.Unmarshal([]byte(response), &decoded); err != nil {
			return nil, fmt.Errorf("decode Tile38 scan: %w", err)
		}
		if !decoded.OK {
			return nil, errors.New("Tile38 scan was not ok")
		}
		fieldIndexes := make(map[string]int, len(decoded.Fields))
		for index, name := range decoded.Fields {
			fieldIndexes[name] = index
		}
		for _, object := range decoded.Objects {
			carAccess, carOK := boolField(object.Fields, fieldIndexes["car_access"])
			bikeAccess, bikeOK := boolField(object.Fields, fieldIndexes["motorcycle_access"])
			traversalKey, keyOK := int64Field(object.Fields, fieldIndexes["traversal_key"])
			graphVersion, graphOK := stringField(object.Fields, fieldIndexes["graph_version"])
			roadClass, roadOK := stringField(object.Fields, fieldIndexes["road_class"])
			if !carOK || !bikeOK || !keyOK || !graphOK || !roadOK || !carAccess || !bikeAccess || !supportedForBoth(roadClass) {
				continue
			}
			segments = append(segments, segment{graphVersion: graphVersion, traversalKey: traversalKey, roadClass: roadClass})
			if len(segments) == wanted {
				break
			}
		}
		if decoded.Cursor == 0 {
			break
		}
		cursor = decoded.Cursor
	}
	if len(segments) < wanted {
		return nil, fmt.Errorf("found %d eligible segments, want %d", len(segments), wanted)
	}
	return segments, nil
}

func produceSecond(ctx context.Context, producer *kgo.Client, topic string, segments []segment, second int, recordedAt time.Time, ratio float64, produced, failed *atomic.Uint64) error {
	cycle := second / 5
	var deliveries sync.WaitGroup
	deliveries.Add(recordsPerSecond)
	for segmentIndex, edge := range segments {
		localDriver := localDriverFor(segmentIndex, second)
		for _, vehicleType := range []string{"car", "bike"} {
			driverID := vehicleType + "-" + strconv.Itoa(localDriver)
			speed := referenceSpeed(vehicleType, edge.roadClass) * ratio
			traversalKey := edge.traversalKey
			observation := location.MatchedObservation{
				GraphVersion: edge.graphVersion, DriverID: driverID, PointIndex: cycle,
				RecordedAt: recordedAt, Speed: &speed, Status: "IN TRIP", VehicleType: vehicleType,
				MatchStatus: location.MatchStatusMatched, Matched: true, TrafficEligible: true,
				SpeedObservationCandidate: true, TraversalKey: &traversalKey, RoadClass: edge.roadClass,
			}
			value, err := json.Marshal(observation)
			if err != nil {
				return err
			}
			key := []byte(edge.graphVersion + ":" + strconv.FormatInt(edge.traversalKey, 10))
			producer.Produce(ctx, &kgo.Record{Topic: topic, Key: key, Value: value}, func(_ *kgo.Record, err error) {
				defer deliveries.Done()
				if err != nil {
					failed.Add(1)
					return
				}
				produced.Add(1)
			})
		}
	}
	deliveries.Wait()
	if count := failed.Load(); count > 0 {
		return fmt.Errorf("Kafka produce failures: %d", count)
	}
	return nil
}

func localDriverFor(segmentIndex, second int) int {
	cohort := second % 5
	cycle := second / 5
	return cohort*segmentCount + modulo(segmentIndex-cycle, segmentCount)
}

func referenceSpeed(vehicleType, roadClass string) float64 {
	speeds := map[string][2]float64{
		"trunk": {65, 50}, "primary": {50, 40}, "secondary": {40, 35}, "tertiary": {35, 30},
	}
	value := speeds[strings.ToLower(roadClass)]
	if vehicleType == "bike" {
		return value[1] / 3.6
	}
	return value[0] / 3.6
}

func supportedForBoth(roadClass string) bool {
	switch strings.ToLower(roadClass) {
	case "trunk", "primary", "secondary", "tertiary":
		return true
	default:
		return false
	}
}

func modulo(value, divisor int) int {
	result := value % divisor
	if result < 0 {
		result += divisor
	}
	return result
}

func boolField(fields []any, index int) (bool, bool) {
	if index < 0 || index >= len(fields) {
		return false, false
	}
	value, ok := fields[index].(bool)
	return value, ok
}

func int64Field(fields []any, index int) (int64, bool) {
	if index < 0 || index >= len(fields) {
		return 0, false
	}
	value, ok := fields[index].(float64)
	return int64(value), ok && value == float64(int64(value))
}

func stringField(fields []any, index int) (string, bool) {
	if index < 0 || index >= len(fields) {
		return "", false
	}
	value, ok := fields[index].(string)
	return value, ok && value != ""
}
