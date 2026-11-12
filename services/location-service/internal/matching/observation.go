package matching

import (
	"time"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/trace"
)

type MatchedObservation struct {
	GraphVersion    string    `json:"graph_version"`
	DriverID        string    `json:"driver_id"`
	PointIndex      int       `json:"point_index"`
	RecordedAt      time.Time `json:"recorded_at"`
	Speed           float64   `json:"speed"`
	Status          string    `json:"status"`
	VehicleType     string    `json:"vehicle_type"`
	Matched         bool      `json:"matched"`
	TrafficEligible bool      `json:"traffic_eligible"`
	TraversalKey    *int64    `json:"traversal_key"`
	MaxSpeedMPS     *float64  `json:"max_speed_mps"`
	SnappedLat      *float64  `json:"snapped_lat"`
	SnappedLng      *float64  `json:"snapped_lng"`
	SnapDistanceM   *float64  `json:"snap_distance_m"`
}

// FreshObservations bỏ các observation của điểm overlap (đã được tính ở trace
// trước), tránh đưa cùng một điểm GPS vào aggregator hai lần.
func FreshObservations(
	input trace.Trace,
	observations []MatchedObservation,
) []MatchedObservation {
	if input.CarriedPoints <= 0 {
		return observations
	}
	fresh := make([]MatchedObservation, 0, len(observations))
	for _, observation := range observations {
		if observation.PointIndex >= input.CarriedPoints {
			fresh = append(fresh, observation)
		}
	}
	return fresh
}
