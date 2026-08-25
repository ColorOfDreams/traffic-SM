package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/graphhopper"
	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/location"
)

const (
	defaultEdgeLimit = 1000
	maxEdgeLimit     = 5000
)

type TileStore interface {
	Do(arguments ...string) (string, error)
}

type TileBatchStore interface {
	DoBatch(commands [][]string) ([]string, error)
}

type PreviewMatcher interface {
	Preview(context.Context, location.Trace) (graphhopper.PreviewResult, error)
}

type Config struct {
	Store        TileStore
	Matcher      PreviewMatcher
	E2ETest      *E2ETestHandler
	Collections  map[string]string
	DefaultCity  string
	GraphVersion string
}

type bounds struct {
	west  float64
	south float64
	east  float64
	north float64
}

type tile38Response struct {
	OK      bool           `json:"ok"`
	Err     string         `json:"err"`
	Fields  []string       `json:"fields"`
	Objects []tile38Object `json:"objects"`
}

type tile38Object struct {
	ID     string          `json:"id"`
	Object json.RawMessage `json:"object"`
	Fields []any           `json:"fields"`
}

func NewHandler(config Config) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ui/graph-edges", graphEdges(config))
	mux.HandleFunc("POST /ui/traffic/query", trafficQuery(config, false))
	mux.HandleFunc("POST /ui/manager/traffic/query", trafficQuery(config, true))
	mux.HandleFunc("GET /ui/manager/traffic/snapshot", managerTrafficSnapshot(config))
	mux.HandleFunc("POST /ui/input-filter/preview", inputFilterPreview())
	mux.HandleFunc("POST /ui/map-match/graphhopper", graphHopperMapMatch(config.Matcher))
	if config.E2ETest != nil {
		mux.HandleFunc("POST /ui/e2e-test/runs", config.E2ETest.CreateRun)
		mux.HandleFunc("GET /ui/e2e-test/runs/{runID}", config.E2ETest.GetRun)
	}
	return mux
}

func inputFilterPreview() http.HandlerFunc {
	return func(responseWriter http.ResponseWriter, request *http.Request) {
		request.Body = http.MaxBytesReader(responseWriter, request.Body, 1<<20)
		decisions := make([]location.CSVDecision, 0)
		stats, inputError := location.ProcessCSVWithDecisions(
			request.Body,
			func(location.CanonicalEvent) {},
			func(decision location.CSVDecision) {
				decisions = append(decisions, decision)
			},
		)
		if inputError != nil {
			writeJSON(responseWriter, http.StatusBadRequest, map[string]any{
				"code": inputError.Code, "message": inputError.Message, "row": inputError.Row,
			})
			return
		}
		tripGateFiltered := applyPreviewTripGate(decisions)
		matchingCandidates := 0
		lifecycleControls := 0
		for _, decision := range decisions {
			if decision.Event != nil && decision.Event.MatchingCandidate {
				matchingCandidates++
			}
			if decision.Event != nil && decision.Event.LifecycleControl {
				lifecycleControls++
			}
		}
		writeJSON(responseWriter, http.StatusOK, InputFilterPreviewResponse{
			Stats: InputFilterPreviewStats{
				Received:                   stats.Received,
				Accepted:                   stats.Received - stats.Filtered - stats.Rejected - tripGateFiltered,
				MatchingCandidates:         matchingCandidates,
				LifecycleControls:          lifecycleControls,
				Filtered:                   stats.Filtered + tripGateFiltered,
				Rejected:                   stats.Rejected,
				FilteredHorizontalAccuracy: stats.FilteredHorizontalAccuracy,
			},
			Decisions: decisions,
		})
	}
}

type previewEventKey struct {
	driverID   string
	recordedAt int64
}

func applyPreviewTripGate(decisions []location.CSVDecision) int {
	gate := location.NewTripGateStore()
	decisionByEvent := make(map[previewEventKey]int)
	filtered := 0
	for index := range decisions {
		decision := &decisions[index]
		if decision.Event == nil || decision.Decision != "accepted" {
			continue
		}
		event := *decision.Event
		key := previewEventKey{driverID: event.DriverID, recordedAt: event.RecordedAt.UnixNano()}
		if event.MatchingCandidate {
			decisionByEvent[key] = index
		}
		action := gate.Handle(event, nil)
		if !event.LifecycleControl {
			continue
		}
		for _, resolved := range action.Resolved {
			if !resolved.MatchingCandidate {
				continue
			}
			resolvedKey := previewEventKey{driverID: resolved.DriverID, recordedAt: resolved.RecordedAt.UnixNano()}
			resolvedIndex, ok := decisionByEvent[resolvedKey]
			if !ok || decisions[resolvedIndex].Decision != "accepted" {
				continue
			}
			decisions[resolvedIndex].Decision = "filtered"
			decisions[resolvedIndex].Reason = "trip_gate_cancelled_before_start"
			decisions[resolvedIndex].Event.MatchingCandidate = false
			filtered++
		}
	}
	return filtered
}

func graphHopperMapMatch(matcher PreviewMatcher) http.HandlerFunc {
	return func(responseWriter http.ResponseWriter, request *http.Request) {
		request.Body = http.MaxBytesReader(responseWriter, request.Body, 1<<20)
		decoder := json.NewDecoder(request.Body)
		decoder.DisallowUnknownFields()
		var input MapMatchRequest
		if err := decoder.Decode(&input); err != nil {
			writeJSON(responseWriter, http.StatusBadRequest, ErrorResponse{
				Code: "invalid_request", Message: "request body must be valid map-match JSON: " + err.Error(),
			})
			return
		}
		trace, err := mapMatchTrace(input)
		if err != nil {
			writeJSON(responseWriter, http.StatusBadRequest, ErrorResponse{
				Code: "invalid_trace", Message: err.Error(),
			})
			return
		}
		if matcher == nil {
			writeJSON(responseWriter, http.StatusServiceUnavailable, ErrorResponse{
				Code: "graphhopper_unavailable", Message: "GraphHopper preview matcher is not configured",
			})
			return
		}

		preview, err := matcher.Preview(request.Context(), trace)
		if err != nil {
			writeJSON(responseWriter, http.StatusBadGateway, ErrorResponse{
				Code: "graphhopper_match_failed", Message: err.Error(),
			})
			return
		}
		result, err := mapMatchResult(trace, preview)
		if err != nil {
			writeJSON(responseWriter, http.StatusBadGateway, ErrorResponse{
				Code: "graphhopper_response_invalid", Message: err.Error(),
			})
			return
		}
		writeJSON(responseWriter, http.StatusOK, result)
	}
}

func mapMatchTrace(input MapMatchRequest) (location.Trace, error) {
	driverID := strings.TrimSpace(input.DriverID)
	if driverID == "" {
		return location.Trace{}, fmt.Errorf("driver_id is required")
	}
	vehicleType := strings.ToLower(strings.TrimSpace(input.VehicleType))
	if vehicleType != "car" && vehicleType != "bike" {
		return location.Trace{}, fmt.Errorf("vehicle_type must be car or bike")
	}
	if len(input.Points) < 2 {
		return location.Trace{}, fmt.Errorf("at least two GPS points are required")
	}
	points := make([]location.CanonicalEvent, len(input.Points))
	for index, point := range input.Points {
		if !validNumber(point.Latitude) || !validNumber(point.Longitude) ||
			point.Latitude < -90 || point.Latitude > 90 || point.Longitude < -180 || point.Longitude > 180 {
			return location.Trace{}, fmt.Errorf("point %d has invalid lat/lng", index)
		}
		if point.RecordedAt.IsZero() {
			return location.Trace{}, fmt.Errorf("point %d recorded_at is required", index)
		}
		if index > 0 && !point.RecordedAt.After(input.Points[index-1].RecordedAt) {
			return location.Trace{}, fmt.Errorf("recorded_at must increase strictly at point %d", index)
		}
		if !validNumber(point.SpeedMPS) || point.SpeedMPS < 0 {
			return location.Trace{}, fmt.Errorf("point %d speed_mps must be non-negative", index)
		}
		speed := point.SpeedMPS
		points[index] = location.CanonicalEvent{
			DriverID: driverID, Latitude: point.Latitude, Longitude: point.Longitude,
			RecordedAt: point.RecordedAt, Speed: &speed, VehicleType: &vehicleType,
			MatchingCandidate: true, SpeedObservationCandidate: true,
		}
	}
	return location.Trace{DriverID: driverID, Points: points}, nil
}

func mapMatchResult(trace location.Trace, preview graphhopper.PreviewResult) (MapMatchResponse, error) {
	rawCoordinates := make([]Coordinate, len(trace.Points))
	points := make([]MapMatchPointResponse, len(trace.Points))
	for index, point := range trace.Points {
		raw := Coordinate{point.Longitude, point.Latitude}
		rawCoordinates[index] = raw
		points[index] = MapMatchPointResponse{
			PointIndex: index, RecordedAt: point.RecordedAt, Raw: raw,
		}
	}
	matchedPointCount := 0
	for _, point := range preview.Points {
		if point.PointIndex < 0 || point.PointIndex >= len(points) {
			return MapMatchResponse{}, fmt.Errorf("point_index %d is outside trace", point.PointIndex)
		}
		output := &points[point.PointIndex]
		output.Matched = point.Matched
		output.SnapDistanceM = point.SnapDistanceM
		output.TraversalKey = point.TraversalKey
		output.TrafficEligible = point.TrafficEligible
		if point.Matched {
			matchedPointCount++
		}
		if point.SnappedLon != nil && point.SnappedLat != nil {
			snapped := Coordinate{*point.SnappedLon, *point.SnappedLat}
			output.Snapped = &snapped
		}
	}

	var matched *LineStringGeometry
	if len(preview.Geometry) > 0 {
		var geometry LineStringGeometry
		if err := json.Unmarshal(preview.Geometry, &geometry); err != nil {
			return MapMatchResponse{}, fmt.Errorf("decode matched geometry: %w", err)
		}
		if geometry.Type != "LineString" || len(geometry.Coordinates) < 2 {
			return MapMatchResponse{}, fmt.Errorf("matched geometry must be a LineString with at least two coordinates")
		}
		matched = &geometry
	}
	return MapMatchResponse{
		DriverID: trace.DriverID,
		Raw:      LineStringGeometry{Type: "LineString", Coordinates: rawCoordinates},
		Matched:  matched,
		Points:   points,
		Stats: MapMatchStats{
			PointCount: len(points), MatchedPointCount: matchedPointCount,
			DistanceM: preview.DistanceM, DurationMS: preview.DurationMS,
			OriginalDistanceM: preview.OriginalDistanceM,
		},
	}, nil
}

func validNumber(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func graphEdges(config Config) http.HandlerFunc {
	return func(responseWriter http.ResponseWriter, request *http.Request) {
		city := strings.ToLower(strings.TrimSpace(request.URL.Query().Get("city")))
		if city == "" {
			city = config.DefaultCity
		}
		collection, ok := config.Collections[city]
		if !ok || collection == "" {
			writeJSON(responseWriter, http.StatusBadRequest, ErrorResponse{
				Code: "invalid_city", Message: "city must be hanoi or hochiminh",
			})
			return
		}

		queryBounds, err := parseBounds(request.URL.Query().Get("bbox"))
		if err != nil {
			writeJSON(responseWriter, http.StatusBadRequest, ErrorResponse{
				Code: "invalid_bbox", Message: err.Error(),
			})
			return
		}
		limit, err := parseLimit(request.URL.Query().Get("limit"))
		if err != nil {
			writeJSON(responseWriter, http.StatusBadRequest, ErrorResponse{
				Code: "invalid_limit", Message: err.Error(),
			})
			return
		}

		response, err := config.Store.Do(
			"INTERSECTS", collection,
			"LIMIT", strconv.Itoa(limit),
			"BOUNDS",
			formatCoordinate(queryBounds.south), formatCoordinate(queryBounds.west),
			formatCoordinate(queryBounds.north), formatCoordinate(queryBounds.east),
		)
		if err != nil {
			writeJSON(responseWriter, http.StatusBadGateway, ErrorResponse{
				Code: "tile38_query_failed", Message: err.Error(),
			})
			return
		}

		result, err := decodeEdges(response)
		if err != nil {
			writeJSON(responseWriter, http.StatusBadGateway, ErrorResponse{
				Code: "tile38_response_invalid", Message: err.Error(),
			})
			return
		}
		writeJSON(responseWriter, http.StatusOK, result)
	}
}

func parseBounds(value string) (bounds, error) {
	parts := strings.Split(value, ",")
	if len(parts) != 4 {
		return bounds{}, fmt.Errorf("bbox must contain west,south,east,north")
	}
	values := make([]float64, 4)
	for index, part := range parts {
		parsed, err := strconv.ParseFloat(strings.TrimSpace(part), 64)
		if err != nil {
			return bounds{}, fmt.Errorf("bbox coordinate %d must be a number", index+1)
		}
		values[index] = parsed
	}
	result := bounds{west: values[0], south: values[1], east: values[2], north: values[3]}
	if result.west < -180 || result.east > 180 || result.south < -90 || result.north > 90 ||
		result.west >= result.east || result.south >= result.north {
		return bounds{}, fmt.Errorf("bbox is outside coordinate bounds or has invalid ordering")
	}
	return result, nil
}

func parseLimit(value string) (int, error) {
	if strings.TrimSpace(value) == "" {
		return defaultEdgeLimit, nil
	}
	limit, err := strconv.Atoi(value)
	if err != nil || limit < 1 || limit > maxEdgeLimit {
		return 0, fmt.Errorf("limit must be between 1 and %d", maxEdgeLimit)
	}
	return limit, nil
}

func formatCoordinate(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func decodeEdges(response string) (GraphEdgesResponse, error) {
	var decoded tile38Response
	if err := json.Unmarshal([]byte(response), &decoded); err != nil {
		return GraphEdgesResponse{}, fmt.Errorf("decode Tile38 JSON: %w", err)
	}
	if !decoded.OK {
		return GraphEdgesResponse{}, fmt.Errorf("Tile38 query failed: %s", decoded.Err)
	}

	features := make([]GraphEdgeFeature, 0, len(decoded.Objects))
	for _, object := range decoded.Objects {
		if len(object.Object) == 0 || len(object.Fields) != len(decoded.Fields) {
			continue
		}
		properties := make(map[string]any, len(decoded.Fields))
		for index, field := range decoded.Fields {
			properties[field] = object.Fields[index]
		}
		features = append(features, GraphEdgeFeature{
			Type: "Feature", ID: object.ID, Geometry: object.Object, Properties: properties,
		})
	}
	return GraphEdgesResponse{Type: "FeatureCollection", Features: features}, nil
}

func writeJSON(responseWriter http.ResponseWriter, status int, value any) {
	responseWriter.Header().Set("Content-Type", "application/json; charset=utf-8")
	responseWriter.WriteHeader(status)
	_ = json.NewEncoder(responseWriter).Encode(value)
}
