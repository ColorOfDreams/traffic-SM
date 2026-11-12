package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/httpapi"
	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/matching"
	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/stream"
	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/trace"
	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/traffic"
)

// kafkaConfig rỗng brokers nghĩa là không chạy pipeline Kafka (chỉ có HTTP).
type kafkaConfig struct {
	brokers          []string
	topics           stream.Topics
	traceBuilderGrp  string
	matcherGroup     string
	trafficGroup     string
	commitInterval   time.Duration
	matchMaxAttempts int
	workers          int
	matchQueueSize   int
	flushInterval    time.Duration
}

func (config kafkaConfig) enabled() bool {
	return len(config.brokers) > 0
}

func (config kafkaConfig) validate() error {
	if !config.enabled() {
		return nil
	}
	topics := map[string]string{
		"KAFKA_RAW_TOPIC":         config.topics.Raw,
		"KAFKA_TRACE_TOPIC":       config.topics.Traces,
		"KAFKA_MATCHED_TOPIC":     config.topics.Matched,
		"KAFKA_DEAD_LETTER_TOPIC": config.topics.DeadLetter,
	}
	for name, value := range topics {
		if value == "" {
			return fmt.Errorf("%s must not be empty", name)
		}
	}
	if config.workers < 1 || config.matchQueueSize < 1 || config.matchMaxAttempts < 1 {
		return fmt.Errorf(
			"GRAPHHOPPER_WORKERS, MATCH_QUEUE_SIZE and MATCH_MAX_ATTEMPTS must be positive",
		)
	}
	return nil
}

func loadKafkaConfig() (kafkaConfig, error) {
	config := kafkaConfig{
		brokers: splitNonEmpty(envOrDefault("KAFKA_BROKERS", "")),
		topics: stream.Topics{
			Raw:        envOrDefault("KAFKA_RAW_TOPIC", "gps.raw"),
			Traces:     envOrDefault("KAFKA_TRACE_TOPIC", "gps.traces"),
			Matched:    envOrDefault("KAFKA_MATCHED_TOPIC", "gps.matched"),
			DeadLetter: envOrDefault("KAFKA_DEAD_LETTER_TOPIC", "gps.dead-letter"),
		},
		traceBuilderGrp: envOrDefault("KAFKA_TRACE_BUILDER_GROUP", "location-trace-builder-v1"),
		matcherGroup:    envOrDefault("KAFKA_MATCHER_GROUP", "location-map-matching-v2"),
		trafficGroup:    envOrDefault("KAFKA_TRAFFIC_GROUP", "location-traffic-v1"),
	}

	var err error
	if config.commitInterval, err = durationFromEnv("KAFKA_COMMIT_INTERVAL", time.Second); err != nil {
		return kafkaConfig{}, err
	}
	if config.flushInterval, err = durationFromEnv("TRAFFIC_FLUSH_INTERVAL", time.Second); err != nil {
		return kafkaConfig{}, err
	}
	if config.matchMaxAttempts, err = intFromEnv("MATCH_MAX_ATTEMPTS", 3); err != nil {
		return kafkaConfig{}, err
	}
	if config.matchQueueSize, err = intFromEnv("MATCH_QUEUE_SIZE", 64); err != nil {
		return kafkaConfig{}, err
	}
	if config.workers, err = intFromEnv("GRAPHHOPPER_WORKERS", 4); err != nil {
		return kafkaConfig{}, err
	}
	return config, config.validate()
}

// streamingRuntime giữ các goroutine của pipeline Kafka.
type streamingRuntime struct {
	states http.Handler
	ingest http.Handler
	wait   func()
}

// startStreaming chạy ba consumer group (trace builder, matcher, traffic) và
// trả về handler xem trạng thái tắc nghẽn. Pipeline Kafka dùng buffer và
// processor riêng, không chia sẻ trạng thái với đường HTTP trực tiếp.
func startStreaming(
	ctx context.Context,
	config serviceConfig,
	matcher matching.Strategy,
) (*streamingRuntime, error) {
	kafka := config.kafka
	publisher, err := stream.NewKafkaPublisher(kafka.brokers)
	if err != nil {
		return nil, err
	}
	deadLetter := stream.NewDeadLetter(publisher, kafka.topics.DeadLetter)

	buffer, err := trace.NewBuffer(config.traceConfig)
	if err != nil {
		return nil, err
	}
	builder, err := stream.NewTraceBuilder(buffer, publisher, deadLetter, kafka.topics.Traces)
	if err != nil {
		return nil, err
	}
	matchStage, err := stream.NewMatcher(
		matcher, publisher, deadLetter, kafka.topics.Matched, kafka.matchMaxAttempts,
	)
	if err != nil {
		return nil, err
	}
	processor, err := traffic.NewProcessor(
		config.trafficWindow,
		traffic.NewMaxSpeedReferenceStore(),
		traffic.CalculatorConfig{
			MinSamples: config.minimumSamples,
			MinDrivers: config.minimumDrivers,
		},
	)
	if err != nil {
		return nil, err
	}
	store := stream.NewStateStore()
	trafficStage, err := stream.NewTraffic(processor, store, deadLetter)
	if err != nil {
		return nil, err
	}

	consumers := []struct {
		config  stream.ConsumerConfig
		handler stream.Handler
	}{
		{
			stream.ConsumerConfig{
				Group: kafka.traceBuilderGrp, Topic: kafka.topics.Raw,
				Workers: kafka.workers, MaxPollRecords: 500,
			},
			builder.Handle,
		},
		{
			stream.ConsumerConfig{
				Group: kafka.matcherGroup, Topic: kafka.topics.Traces,
				Workers: kafka.workers, MaxPollRecords: kafka.matchQueueSize,
			},
			matchStage.Handle,
		},
		{
			stream.ConsumerConfig{
				Group: kafka.trafficGroup, Topic: kafka.topics.Matched,
				Workers: kafka.workers, MaxPollRecords: 500,
			},
			trafficStage.Handle,
		},
	}

	var group sync.WaitGroup
	for _, consumer := range consumers {
		consumer.config.Brokers = kafka.brokers
		consumer.config.CommitInterval = kafka.commitInterval
		group.Add(1)
		go func() {
			defer group.Done()
			if err := stream.RunConsumer(ctx, consumer.config, consumer.handler); err != nil {
				slog.Error("consumer stopped", "group", consumer.config.Group, "error", err)
			}
		}()
	}
	group.Add(1)
	go func() {
		defer group.Done()
		trafficStage.RunFlusher(ctx, kafka.flushInterval)
	}()

	ingest, err := httpapi.NewIngestHandler(publisher, kafka.topics.Raw)
	if err != nil {
		return nil, err
	}

	return &streamingRuntime{
		states: trafficStatesHandler(store),
		ingest: ingest,
		wait: func() {
			group.Wait()
			publisher.Close()
		},
	}, nil
}

// trafficStatesHandler phục vụ GET /v1/traffic/states[?level=CONGESTED].
func trafficStatesHandler(store *stream.StateStore) http.Handler {
	return http.HandlerFunc(func(responseWriter http.ResponseWriter, request *http.Request) {
		level := traffic.CongestionLevel(strings.ToUpper(request.URL.Query().Get("level")))
		switch level {
		case "", traffic.LevelUnknown, traffic.LevelFree, traffic.LevelSlow, traffic.LevelCongested:
		default:
			writeAPIError(
				responseWriter,
				http.StatusBadRequest,
				"invalid_level",
				"level must be FREE, SLOW, CONGESTED or UNKNOWN",
			)
			return
		}
		states := store.Snapshot(level)
		writeJSON(responseWriter, http.StatusOK, map[string]any{
			"count":  len(states),
			"states": states,
		})
	})
}
