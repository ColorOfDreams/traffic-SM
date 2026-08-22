package location

import (
	"time"
)

type CanonicalEvent struct {
	DriverID                  string    `json:"driver_id"`
	TTimestamp                string    `json:"t_timestamp"`
	Latitude                  float64   `json:"lat"`
	Longitude                 float64   `json:"lng"`
	Bearing                   *float64  `json:"bearing"`
	BearingAcc                *float64  `json:"bearing_acc"`
	HorizontalAcc             float64   `json:"horizontal_acc"`
	Speed                     *float64  `json:"speed"`
	SpeedAcc                  *float64  `json:"speed_acc"`
	TimeDelta                 *float64  `json:"time_delta"`
	VerticalAcc               *float64  `json:"vertical_acc"`
	Status                    string    `json:"status"`
	VehicleType               *string   `json:"vehicle_type"`
	Time                      string    `json:"time"`
	Timestamp                 string    `json:"timestamp"`
	Altitude                  *float64  `json:"altitude"`
	Side                      *string   `json:"side"`
	DeltaTime                 *float64  `json:"delta_time"`
	Distance                  *float64  `json:"distance"`
	RecordedAt                time.Time `json:"recorded_at"`
	MatchingCandidate         bool      `json:"matching_candidate"`
	LifecycleControl          bool      `json:"lifecycle_control"`
	SpeedObservationCandidate bool      `json:"speed_observation_candidate"`
	QualityFlags              []string  `json:"quality_flags"`
	source                    rawSource
}

type Trace struct {
	DriverID      string           `json:"driver_id"`
	Points        []CanonicalEvent `json:"points"`
	OverlapPoints int              `json:"overlap_points"`
}

type MatchStatus string

const (
	MatchStatusMatched   MatchStatus = "MATCHED"
	MatchStatusFiltered  MatchStatus = "FILTERED"
	MatchStatusUnmatched MatchStatus = "UNMATCHED"
)

func (status MatchStatus) Valid() bool {
	return status == MatchStatusMatched || status == MatchStatusFiltered || status == MatchStatusUnmatched
}

func MatchStatusFromMatched(matched bool) MatchStatus {
	if matched {
		return MatchStatusMatched
	}
	return MatchStatusUnmatched
}

type MatchedObservation struct {
	GraphVersion              string      `json:"graph_version"`
	DriverID                  string      `json:"driver_id"`
	PointIndex                int         `json:"point_index"`
	RecordedAt                time.Time   `json:"recorded_at"`
	Speed                     *float64    `json:"speed_mps"`
	Status                    string      `json:"status"`
	VehicleType               string      `json:"vehicle_type"`
	MatchStatus               MatchStatus `json:"match_status"`
	Matched                   bool        `json:"matched"`
	TrafficEligible           bool        `json:"traffic_eligible"`
	SpeedObservationCandidate bool        `json:"speed_observation_candidate"`
	TraversalKey              *int64      `json:"traversal_key"`
	RoadClass                 string      `json:"road_class"`
	RoadClassLink             bool        `json:"road_class_link"`
	MaxSpeedMPS               *float64    `json:"max_speed_mps"`
}
