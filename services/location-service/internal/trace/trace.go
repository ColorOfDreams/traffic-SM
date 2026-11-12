package trace

import (
	"time"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/gps"
)

type Trace struct {
	DriverID  string               `json:"driver_id"`
	Points    []gps.CanonicalEvent `json:"points"`
	StartedAt time.Time            `json:"started_at"`
	EndedAt   time.Time            `json:"ended_at"`
	// CarriedPoints là số điểm đầu của Points đã nằm trong trace trước đó
	// (phần overlap). Chúng chỉ phục vụ map matching, không được tính lại.
	CarriedPoints int `json:"carried_points"`
}
