package ui

import (
	"encoding/json"
	"time"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/location"
)

type ErrorResponse struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type InputFilterPreviewResponse struct {
	Stats     InputFilterPreviewStats `json:"stats"`
	Decisions []location.CSVDecision  `json:"decisions"`
}

type InputFilterPreviewStats struct {
	Received                   int `json:"received"`
	Accepted                   int `json:"accepted"`
	MatchingCandidates         int `json:"matching_candidates"`
	LifecycleControls          int `json:"lifecycle_controls"`
	Filtered                   int `json:"filtered"`
	Rejected                   int `json:"rejected"`
	FilteredHorizontalAccuracy int `json:"filtered_horizontal_accuracy"`
}

type GraphEdgesResponse struct {
	Type     string             `json:"type"`
	Features []GraphEdgeFeature `json:"features"`
}

type GraphEdgeFeature struct {
	Type       string          `json:"type"`
	ID         string          `json:"id"`
	Geometry   json.RawMessage `json:"geometry"`
	Properties map[string]any  `json:"properties"`
}

type TrafficQueryRequest struct {
	City          string  `json:"city"`
	VehicleType   string  `json:"vehicle_type"`
	TraversalKeys []int64 `json:"traversal_keys"`
}

type TrafficQueryResponse struct {
	Items []TrafficItem `json:"items"`
}

type PublicTrafficQueryResponse struct {
	Items []PublicTrafficItem `json:"items"`
}

type PublicTrafficItem struct {
	TraversalKey  int64  `json:"traversal_key"`
	VehicleType   string `json:"vehicle_type"`
	TrafficStatus string `json:"traffic_status"`
	UpdatedAt     *int64 `json:"updated_at,omitempty"`
}

type ManagerTrafficSnapshotResponse struct {
	Items []TrafficItem `json:"items"`
	Focus *Coordinate   `json:"focus,omitempty"`
}

type TrafficItem struct {
	TraversalKey          int64    `json:"traversal_key"`
	VehicleType           string   `json:"vehicle_type"`
	TrafficStatus         string   `json:"traffic_status"`
	RawTrafficStatus      string   `json:"raw_traffic_status,omitempty"`
	CurrentSpeed          *float64 `json:"current_speed,omitempty"`
	ReferenceSpeed        *float64 `json:"reference_speed,omitempty"`
	Ratio                 *float64 `json:"ratio,omitempty"`
	Score                 *float64 `json:"score,omitempty"`
	SampleCount           *int64   `json:"sample_count,omitempty"`
	DriverCount           *int64   `json:"driver_count,omitempty"`
	UpdatedAt             *int64   `json:"updated_at,omitempty"`
	StatusUpdatedAt       *int64   `json:"status_updated_at,omitempty"`
	LastSufficientAt      *int64   `json:"last_sufficient_at,omitempty"`
	FallbackStep          *int64   `json:"fallback_step,omitempty"`
	DataSufficient        *bool    `json:"data_sufficient,omitempty"`
	MinimumDriverCount    *int64   `json:"minimum_driver_count,omitempty"`
	WindowSeconds         *int64   `json:"window_seconds,omitempty"`
	UpdateIntervalSeconds *int64   `json:"update_interval_seconds,omitempty"`
}

type MapMatchRequest struct {
	DriverID    string               `json:"driver_id"`
	VehicleType string               `json:"vehicle_type"`
	Points      []MapMatchPointInput `json:"points"`
}

type MapMatchPointInput struct {
	Latitude   float64   `json:"lat"`
	Longitude  float64   `json:"lng"`
	RecordedAt time.Time `json:"recorded_at"`
	SpeedMPS   float64   `json:"speed_mps"`
}

type Coordinate [2]float64

type LineStringGeometry struct {
	Type        string       `json:"type"`
	Coordinates []Coordinate `json:"coordinates"`
}

type MapMatchResponse struct {
	DriverID string                  `json:"driver_id"`
	Raw      LineStringGeometry      `json:"raw"`
	Matched  *LineStringGeometry     `json:"matched"`
	Points   []MapMatchPointResponse `json:"points"`
	Stats    MapMatchStats           `json:"stats"`
}

type MapMatchPointResponse struct {
	PointIndex      int         `json:"point_index"`
	RecordedAt      time.Time   `json:"recorded_at"`
	Raw             Coordinate  `json:"raw"`
	Matched         bool        `json:"matched"`
	Snapped         *Coordinate `json:"snapped"`
	SnapDistanceM   *float64    `json:"snap_distance_m"`
	TraversalKey    *int64      `json:"traversal_key"`
	TrafficEligible bool        `json:"traffic_eligible"`
}

type MapMatchStats struct {
	PointCount        int     `json:"point_count"`
	MatchedPointCount int     `json:"matched_point_count"`
	DistanceM         float64 `json:"distance_m"`
	DurationMS        int64   `json:"duration_ms"`
	OriginalDistanceM float64 `json:"original_distance_m"`
}
