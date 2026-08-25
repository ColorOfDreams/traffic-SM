package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/graphhopper"
	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/location"
)

type appConfig struct {
	Port               string
	Brokers            []string
	RawTopic           string
	Tile38Address      string
	TrafficCollections map[string]string
	TrafficDefaultCity string
	GraphHopper        graphhopper.Config
	MatcherKind        string // "graphhopper" (mặc định) hoặc "tile38", xem MATCHER_KIND
	MatchCount         int
	Match              location.MatchConfig
	CongestionCount    int
	Congestion         location.CongestionConfig
	EnableDemoControls bool
}

func loadConfig() (appConfig, error) {
	brokers := strings.Split(environmentValue("KAFKA_BROKERS", "kafka:29092"), ",")
	rawTopic := environmentValue("KAFKA_RAW_TOPIC", "gps.raw")

	gpsAccuracy, err := strconv.ParseFloat(environmentValue("GRAPHHOPPER_GPS_ACCURACY", "6"), 64)
	if err != nil {
		return appConfig{}, fmt.Errorf("GRAPHHOPPER_GPS_ACCURACY must be a number")
	}
	graphHopperTimeout, err := time.ParseDuration(environmentValue("GRAPHHOPPER_TIMEOUT", "5s"))
	if err != nil {
		return appConfig{}, fmt.Errorf("GRAPHHOPPER_TIMEOUT must be a duration")
	}
	matchRetryInitialBackoff, err := time.ParseDuration(environmentValue("MATCH_RETRY_INITIAL_BACKOFF", "100ms"))
	if err != nil || matchRetryInitialBackoff <= 0 {
		return appConfig{}, fmt.Errorf("MATCH_RETRY_INITIAL_BACKOFF must be a positive duration")
	}
	matchRetryMaxBackoff, err := time.ParseDuration(environmentValue("MATCH_RETRY_MAX_BACKOFF", "2s"))
	if err != nil || matchRetryMaxBackoff < matchRetryInitialBackoff {
		return appConfig{}, fmt.Errorf("MATCH_RETRY_MAX_BACKOFF must be at least MATCH_RETRY_INITIAL_BACKOFF")
	}
	inactivityTimeout, err := time.ParseDuration(environmentValue("DRIVER_INACTIVITY_TIMEOUT", "2m"))
	if err != nil {
		return appConfig{}, fmt.Errorf("DRIVER_INACTIVITY_TIMEOUT must be a duration")
	}
	traceMaxPointGap, err := time.ParseDuration(environmentValue("TRACE_MAX_POINT_GAP", "20s"))
	if err != nil || traceMaxPointGap <= 0 {
		return appConfig{}, fmt.Errorf("TRACE_MAX_POINT_GAP must be a positive duration")
	}
	traceFlushInterval, err := time.ParseDuration(environmentValue("TRACE_FLUSH_INTERVAL", "30s"))
	if err != nil || traceFlushInterval <= 0 {
		return appConfig{}, fmt.Errorf("TRACE_FLUSH_INTERVAL must be a positive duration")
	}
	congestionWindow, err := time.ParseDuration(environmentValue("CONGESTION_WINDOW", "5m"))
	if err != nil || congestionWindow != 5*time.Minute {
		return appConfig{}, fmt.Errorf("CONGESTION_WINDOW must be exactly 5m")
	}
	congestionUpdateInterval, err := time.ParseDuration(environmentValue("CONGESTION_UPDATE_INTERVAL", "5m"))
	if err != nil || congestionUpdateInterval != congestionWindow {
		return appConfig{}, fmt.Errorf("CONGESTION_UPDATE_INTERVAL must equal CONGESTION_WINDOW")
	}
	matchCount, err := integerEnvironment("MATCH_COUNT", "8")
	if err != nil {
		return appConfig{}, err
	}
	congestionCount, err := integerEnvironment("CONGESTION_COUNT", "4")
	if err != nil {
		return appConfig{}, err
	}
	enableDemoControls, err := strconv.ParseBool(environmentValue("ENABLE_DEMO_CONTROLS", "false"))
	if err != nil {
		return appConfig{}, fmt.Errorf("ENABLE_DEMO_CONTROLS must be true or false")
	}
	kafkaStartAtLatest, err := strconv.ParseBool(environmentValue("KAFKA_START_AT_LATEST", "false"))
	if err != nil {
		return appConfig{}, fmt.Errorf("KAFKA_START_AT_LATEST must be true or false")
	}
	traceLookaheadCount, err := nonNegativeIntegerEnvironment("TRACE_LOOKAHEAD_COUNT", "2")
	if err != nil {
		return appConfig{}, err
	}
	if traceLookaheadCount >= 5 {
		return appConfig{}, fmt.Errorf("TRACE_LOOKAHEAD_COUNT must be smaller than 5")
	}
	matchPollSize, err := integerEnvironment("MATCH_POLL_SIZE", "100")
	if err != nil {
		return appConfig{}, err
	}
	carryForwardRadiusM, err := strconv.ParseFloat(environmentValue("MATCH_CARRY_FORWARD_RADIUS_M", "12"), 64)
	if err != nil || carryForwardRadiusM <= 0 {
		return appConfig{}, fmt.Errorf("MATCH_CARRY_FORWARD_RADIUS_M must be a positive number")
	}
	congestionPollSize, err := integerEnvironment("CONGESTION_POLL_SIZE", "1000")
	if err != nil {
		return appConfig{}, err
	}
	matcherKind := environmentValue("MATCHER_KIND", "graphhopper")
	if matcherKind != "graphhopper" && matcherKind != "tile38" {
		return appConfig{}, fmt.Errorf("MATCHER_KIND must be graphhopper or tile38")
	}

	return appConfig{
		Port:          environmentValue("PORT", "8080"),
		Brokers:       brokers,
		RawTopic:      rawTopic,
		Tile38Address: environmentValue("TILE38_ADDRESS", "tile38:9851"),
		TrafficCollections: map[string]string{
			"hanoi": environmentValue(
				"TRAFFIC_API_HANOI_COLLECTION",
				environmentValue("TRAFFIC_API_COLLECTION", ""),
			),
			"hochiminh": environmentValue("TRAFFIC_API_HOCHIMINH_COLLECTION", ""),
		},
		TrafficDefaultCity: environmentValue("TRAFFIC_API_DEFAULT_CITY", "hanoi"),
		MatcherKind:        matcherKind,
		GraphHopper: graphhopper.Config{
			BaseURLs:          strings.Split(environmentValue("GRAPHHOPPER_URLS", "http://graphhopper-1:8989,http://graphhopper-2:8989"), ","),
			CarProfile:        environmentValue("GRAPHHOPPER_CAR_PROFILE", "car"),
			MotorcycleProfile: environmentValue("GRAPHHOPPER_MOTORCYCLE_PROFILE", "motorcycle"),
			GraphVersion:      environmentValue("GRAPH_VERSION", "vietnam-20260730-motorcycle-v1"),
			GPSAccuracy:       gpsAccuracy,
			Timeout:           graphHopperTimeout,
		},
		MatchCount: matchCount,
		Match: location.MatchConfig{
			Brokers:             brokers,
			RawTopic:            rawTopic,
			MatchedTopic:        environmentValue("KAFKA_MATCHED_TOPIC", "gps.matched"),
			GateStateTopic:      environmentValue("KAFKA_TRIP_GATE_TOPIC", "driver.trip-gate.v1"),
			ConsumerGroup:       environmentValue("KAFKA_MATCHER_GROUP", "location-map-matching-v2"),
			StartAtLatest:       kafkaStartAtLatest,
			InactivityTimeout:   inactivityTimeout,
			TraceFlushInterval:  traceFlushInterval,
			TraceLookaheadCount: traceLookaheadCount,
			TraceMaxPointGap:    traceMaxPointGap,
			PollSize:            matchPollSize,
			RetryInitialBackoff: matchRetryInitialBackoff,
			RetryMaxBackoff:     matchRetryMaxBackoff,
			CarryForwardRadiusM: carryForwardRadiusM,
		},
		CongestionCount:    congestionCount,
		EnableDemoControls: enableDemoControls,
		Congestion: location.CongestionConfig{
			Brokers:        brokers,
			MatchedTopic:   environmentValue("KAFKA_MATCHED_TOPIC", "gps.matched"),
			ConsumerGroup:  environmentValue("KAFKA_CONGESTION_GROUP", "location-congestion-v1"),
			StartAtLatest:  kafkaStartAtLatest,
			Collections:    strings.Split(environmentValue("GPS_EDGE_COLLECTIONS", ""), ","),
			Window:         congestionWindow,
			UpdateInterval: congestionUpdateInterval,
			PollSize:       congestionPollSize,
		},
	}, nil
}

func integerEnvironment(name string, fallback string) (int, error) {
	value, err := strconv.Atoi(environmentValue(name, fallback))
	if err != nil || value < 1 {
		return 0, fmt.Errorf("%s must be a positive integer", name)
	}
	return value, nil
}

func nonNegativeIntegerEnvironment(name string, fallback string) (int, error) {
	value, err := strconv.Atoi(environmentValue(name, fallback))
	if err != nil || value < 0 {
		return 0, fmt.Errorf("%s must be a non-negative integer", name)
	}
	return value, nil
}

func environmentValue(name string, fallback string) string {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback
	}
	return value
}
