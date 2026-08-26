package graphhopper

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/location"
)

type Config struct {
	BaseURLs          []string
	Profile           string
	CarProfile        string
	MotorcycleProfile string
	GraphVersion      string
	GPSAccuracy       float64
	Timeout           time.Duration
}

type Client struct {
	endpoints    []*url.URL
	nextEndpoint atomic.Uint64
	profiles     map[string]string
	graphVersion string
	gpsAccuracy  float64
	httpClient   *http.Client
}

type retryableError struct {
	err error
}

func (err *retryableError) Error() string {
	return err.err.Error()
}

func (err *retryableError) Unwrap() error {
	return err.err
}

func (err *retryableError) Retryable() bool {
	return true
}

type gpxDocument struct {
	XMLName xml.Name   `xml:"gpx"`
	XMLNS   string     `xml:"xmlns,attr"`
	Version string     `xml:"version,attr"`
	Creator string     `xml:"creator,attr"`
	Points  []gpxPoint `xml:"trk>trkseg>trkpt"`
}

type gpxPoint struct {
	Lat  float64 `xml:"lat,attr"`
	Lon  float64 `xml:"lon,attr"`
	Time string  `xml:"time"`
}

type matchResponse struct {
	MatchedPoints []matchedPointResponse  `json:"matched_points"`
	Paths         []matchPathResponse     `json:"paths"`
	MapMatching   matchStatisticsResponse `json:"map_matching"`
}

type matchedPointResponse struct {
	PointIndex         int                  `json:"point_index"`
	MatchStatus        location.MatchStatus `json:"match_status"`
	Matched            bool                 `json:"matched"`
	EligibleForTraffic *bool                `json:"eligible_for_traffic"`
	TraversalKey       *int64               `json:"traversal_key"`
	RoadClass          string               `json:"road_class"`
	RoadClassLink      bool                 `json:"road_class_link"`
	MaxSpeedKMH        *float64             `json:"max_speed_kmh"`
	SnappedLat         *float64             `json:"snapped_lat"`
	SnappedLon         *float64             `json:"snapped_lon"`
	SnapDistanceM      *float64             `json:"snap_distance_m"`
}

type matchPathResponse struct {
	Points   json.RawMessage `json:"points"`
	Distance float64         `json:"distance"`
	Time     int64           `json:"time"`
}

type matchStatisticsResponse struct {
	Distance         float64 `json:"distance"`
	Time             int64   `json:"time"`
	OriginalDistance float64 `json:"original_distance"`
}

type PreviewResult struct {
	Geometry          json.RawMessage
	Points            []PreviewPoint
	DistanceM         float64
	DurationMS        int64
	OriginalDistanceM float64
}

type PreviewPoint struct {
	PointIndex      int
	Matched         bool
	TrafficEligible bool
	TraversalKey    *int64
	RoadClass       string
	RoadClassLink   bool
	MaxSpeedKMH     *float64
	SnappedLat      *float64
	SnappedLon      *float64
	SnapDistanceM   *float64
}

// Tạo client gọi endpoint
func NewClient(config Config) (*Client, error) {
	endpoints := make([]*url.URL, 0, len(config.BaseURLs))
	for _, baseURL := range config.BaseURLs {
		endpoint, err := url.Parse(strings.TrimRight(strings.TrimSpace(baseURL), "/") + "/match")
		if err != nil {
			return nil, err
		}
		endpoints = append(endpoints, endpoint)
	}
	fallbackProfile := strings.TrimSpace(config.Profile)
	carProfile := strings.TrimSpace(config.CarProfile)
	if carProfile == "" {
		carProfile = fallbackProfile
	}
	motorcycleProfile := strings.TrimSpace(config.MotorcycleProfile)
	if motorcycleProfile == "" {
		motorcycleProfile = fallbackProfile
	}
	if carProfile == "" || motorcycleProfile == "" {
		return nil, fmt.Errorf("car and motorcycle GraphHopper profiles are required")
	}
	// Trả về client, có http time out
	return &Client{
		endpoints:    endpoints,
		profiles:     map[string]string{"car": carProfile, "bike": motorcycleProfile},
		graphVersion: strings.TrimSpace(config.GraphVersion),
		gpsAccuracy:  config.GPSAccuracy,
		httpClient:   &http.Client{Timeout: config.Timeout},
	}, nil
}

// Match
func (client *Client) Match(ctx context.Context, input location.Trace) ([]location.MatchedObservation, error) {
	profile, err := client.profileForTrace(input)
	if err != nil {
		return nil, err
	}
	// Enconde gpx
	body, err := encodeGPX(input)
	if err != nil {
		return nil, err
	}
	// query parameter cho GraphHopper
	//round robin atomic xử lí an toàn
	endpointIndex := (client.nextEndpoint.Add(1) - 1) % uint64(len(client.endpoints))
	endpoint := *client.endpoints[endpointIndex]
	query := endpoint.Query()
	query.Set("type", "json")
	query.Set("profile", profile)
	query.Set("traversal_keys", "true")
	query.Set("gps_accuracy", strconv.FormatFloat(client.gpsAccuracy, 'f', -1, 64))
	query.Set("instructions", "false")
	query.Set("calc_points", "false")
	endpoint.RawQuery = query.Encode()

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create GraphHopper request: %w", err)
	}
	request.Header.Set("Content-Type", "application/gpx+xml")
	request.Header.Set("Accept", "application/json")
	// Lỗi mạng
	response, err := client.httpClient.Do(request)
	if err != nil {
		callErr := fmt.Errorf("call GraphHopper: %w", err)
		if ctx.Err() == nil {
			return nil, &retryableError{err: callErr}
		}
		return nil, callErr
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		responseBody, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		if response.StatusCode == http.StatusBadRequest &&
			bytes.Contains(responseBody, []byte("Sequence is broken for submitted track")) {
			return unmatchedObservations(input), nil
		}
		statusErr := fmt.Errorf("GraphHopper returned status %d: %s", response.StatusCode, strings.TrimSpace(string(responseBody)))
		if response.StatusCode == http.StatusRequestTimeout || response.StatusCode == http.StatusTooEarly ||
			response.StatusCode == http.StatusTooManyRequests || response.StatusCode >= http.StatusInternalServerError {
			return nil, &retryableError{err: statusErr}
		}
		return nil, statusErr
	}
	// Decode giá trị nhận về và chuyển thành matchedobservation với hàm to obervation
	var decoded matchResponse
	if err := json.NewDecoder(response.Body).Decode(&decoded); err != nil {
		return nil, fmt.Errorf("decode GraphHopper response: %w", err)
	}
	return client.toObservations(input, decoded)
}

func (client *Client) Preview(ctx context.Context, input location.Trace) (PreviewResult, error) {
	profile, err := client.profileForTrace(input)
	if err != nil {
		return PreviewResult{}, err
	}
	body, err := encodeGPX(input)
	if err != nil {
		return PreviewResult{}, err
	}
	endpointIndex := (client.nextEndpoint.Add(1) - 1) % uint64(len(client.endpoints))
	endpoint := *client.endpoints[endpointIndex]
	query := endpoint.Query()
	query.Set("type", "json")
	query.Set("profile", profile)
	query.Set("traversal_keys", "true")
	query.Set("gps_accuracy", strconv.FormatFloat(client.gpsAccuracy, 'f', -1, 64))
	query.Set("instructions", "false")
	query.Set("calc_points", "true")
	query.Set("points_encoded", "false")
	endpoint.RawQuery = query.Encode()

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(body))
	if err != nil {
		return PreviewResult{}, fmt.Errorf("create GraphHopper preview request: %w", err)
	}
	request.Header.Set("Content-Type", "application/gpx+xml")
	request.Header.Set("Accept", "application/json")
	response, err := client.httpClient.Do(request)
	if err != nil {
		return PreviewResult{}, fmt.Errorf("call GraphHopper preview: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		responseBody, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		if response.StatusCode == http.StatusBadRequest &&
			bytes.Contains(responseBody, []byte("Sequence is broken for submitted track")) {
			return unmatchedPreview(input), nil
		}
		return PreviewResult{}, fmt.Errorf(
			"GraphHopper preview returned status %d: %s",
			response.StatusCode,
			strings.TrimSpace(string(responseBody)),
		)
	}

	var decoded matchResponse
	if err := json.NewDecoder(response.Body).Decode(&decoded); err != nil {
		return PreviewResult{}, fmt.Errorf("decode GraphHopper preview response: %w", err)
	}
	if len(decoded.Paths) == 0 || len(decoded.Paths[0].Points) == 0 {
		return PreviewResult{}, fmt.Errorf("GraphHopper preview response has no matched path")
	}
	points := make([]PreviewPoint, 0, len(decoded.MatchedPoints))
	for _, point := range decoded.MatchedPoints {
		points = append(points, PreviewPoint{
			PointIndex:      point.PointIndex,
			Matched:         point.Matched,
			TrafficEligible: point.EligibleForTraffic != nil && *point.EligibleForTraffic,
			TraversalKey:    point.TraversalKey,
			RoadClass:       point.RoadClass,
			RoadClassLink:   point.RoadClassLink,
			MaxSpeedKMH:     point.MaxSpeedKMH,
			SnappedLat:      point.SnappedLat,
			SnappedLon:      point.SnappedLon,
			SnapDistanceM:   point.SnapDistanceM,
		})
	}
	return PreviewResult{
		Geometry:          decoded.Paths[0].Points,
		Points:            points,
		DistanceM:         decoded.MapMatching.Distance,
		DurationMS:        decoded.MapMatching.Time,
		OriginalDistanceM: decoded.MapMatching.OriginalDistance,
	}, nil
}

func (client *Client) profileForTrace(input location.Trace) (string, error) {
	if len(input.Points) == 0 {
		return "", fmt.Errorf("trace points are required")
	}
	vehicleType := canonicalVehicleType(input.Points[0])
	profile, ok := client.profiles[vehicleType]
	if !ok {
		return "", fmt.Errorf("unsupported vehicle_type %q", vehicleType)
	}
	for index, point := range input.Points[1:] {
		pointVehicleType := canonicalVehicleType(point)
		if pointVehicleType != vehicleType {
			return "", fmt.Errorf(
				"trace point %d changes vehicle_type from %q to %q",
				index+1,
				vehicleType,
				pointVehicleType,
			)
		}
	}
	return profile, nil
}

func unmatchedPreview(input location.Trace) PreviewResult {
	points := make([]PreviewPoint, len(input.Points))
	for index := range input.Points {
		points[index] = PreviewPoint{PointIndex: index}
	}
	return PreviewResult{Points: points}
}

func unmatchedObservations(input location.Trace) []location.MatchedObservation {
	startIndex := min(input.OverlapPoints, len(input.Points))
	observations := make([]location.MatchedObservation, 0, len(input.Points)-startIndex)
	for index := startIndex; index < len(input.Points); index++ {
		original := input.Points[index]
		observations = append(observations, location.MatchedObservation{
			DriverID: input.DriverID, PointIndex: index,
			RecordedAt: original.RecordedAt, Speed: original.Speed,
			Status: original.Status, VehicleType: canonicalVehicleType(original),
			SpeedObservationCandidate: original.SpeedObservationCandidate,
			MatchStatus:               location.MatchStatusUnmatched, Matched: false, TrafficEligible: false,
		})
	}
	return observations
}

// Hàm encode
func encodeGPX(input location.Trace) ([]byte, error) {
	points := make([]gpxPoint, len(input.Points))
	for index, point := range input.Points {
		points[index] = gpxPoint{
			Lat:  point.Latitude,
			Lon:  point.Longitude,
			Time: point.RecordedAt.UTC().Format(time.RFC3339Nano),
		}
	}
	body, err := xml.Marshal(gpxDocument{
		XMLNS: "http://www.topografix.com/GPX/1/1", Version: "1.1",
		Creator: "traffic-system", Points: points,
	})
	if err != nil {
		return nil, fmt.Errorf("encode GPX: %w", err)
	}
	return append([]byte(xml.Header), body...), nil
}

// Hàm nhận về response từ graphhopper và chuyển thành matchovervation
func (client *Client) toObservations(input location.Trace, response matchResponse) ([]location.MatchedObservation, error) {
	// tạo slice có độ dài 0, sức chứa bằng số point GraphHopper trả về:
	observations := make([]location.MatchedObservation, 0, len(response.MatchedPoints))
	for _, matchedPoint := range response.MatchedPoints {
		index := matchedPoint.PointIndex
		if index < 0 || index >= len(input.Points) {
			return nil, fmt.Errorf("point_index %d is outside trace", index)
		}
		if index < input.OverlapPoints {
			continue
		}
		// original = Points index của Trace được lưu trữ Ram
		original := input.Points[index]
		eligible := matchedPoint.EligibleForTraffic != nil && *matchedPoint.EligibleForTraffic
		matchStatus := matchedPoint.MatchStatus
		if matchStatus == "" {
			matchStatus = location.MatchStatusFromMatched(matchedPoint.Matched)
		}
		if !matchStatus.Valid() {
			return nil, fmt.Errorf("point_index %d has invalid match_status %q", index, matchStatus)
		}
		observation := location.MatchedObservation{
			GraphVersion: client.graphVersion, DriverID: input.DriverID, PointIndex: index,
			RecordedAt: original.RecordedAt, Speed: original.Speed, Status: original.Status,
			VehicleType: canonicalVehicleType(original), MatchStatus: matchStatus,
			SpeedObservationCandidate: original.SpeedObservationCandidate,
			Matched:                   matchedPoint.Matched, TrafficEligible: eligible,
		}
		observation.TraversalKey = matchedPoint.TraversalKey
		observation.RoadClass = strings.TrimSpace(matchedPoint.RoadClass)
		observation.RoadClassLink = matchedPoint.RoadClassLink
		if strings.HasSuffix(observation.RoadClass, "_link") {
			observation.RoadClass = strings.TrimSuffix(observation.RoadClass, "_link")
			observation.RoadClassLink = true
		}
		// Đổi dơn vị max speed km/h thành m/s
		if matchedPoint.MaxSpeedKMH != nil {
			maxSpeedMPS := *matchedPoint.MaxSpeedKMH / 3.6
			observation.MaxSpeedMPS = &maxSpeedMPS
		}
		observations = append(observations, observation)
	}
	return observations, nil
}

func canonicalVehicleType(event location.CanonicalEvent) string {
	if event.VehicleType == nil {
		return ""
	}
	return *event.VehicleType
}
