package sim

import (
	"fmt"
	"math"
	"math/rand/v2"
	"time"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/gps"
)

// Agent là một tài xế: chạy hết tuyến này thì xin tuyến mới từ điểm vừa tới.
type Agent struct {
	ID          string
	VehicleType string // "bike" hoặc "car"
	Profile     string // profile GraphHopper

	cruise   float64 // tốc độ mong muốn, m/s
	maxAccel float64
	maxBrake float64

	speed   float64
	pos     LatLng
	route   *Polyline
	routing bool
	dist    float64
	elapsed float64
	phase   float64 // pha dừng-đi trong vùng tắc
}

func newAgent(id string, rng *rand.Rand, bikeRatio float64, start LatLng) *Agent {
	agent := &Agent{ID: id, pos: start, phase: rng.Float64() * 2 * math.Pi}
	if rng.Float64() < bikeRatio {
		agent.VehicleType, agent.Profile = "bike", "motorcycle"
		agent.cruise = 9 + rng.Float64()*4
		agent.maxAccel = 2.2
	} else {
		agent.VehicleType, agent.Profile = "car", "car"
		agent.cruise = 8.5 + rng.Float64()*5.5
		agent.maxAccel = 1.8
	}
	agent.maxBrake = 3.5
	return agent
}

func (agent *Agent) assign(route *Polyline) {
	agent.route = route
	agent.dist = 0
	agent.routing = false
}

// slowdown trả về hệ số tốc độ (0..1] tại điểm p do các vùng chậm gây ra.
func slowdown(p LatLng, zones []Zone) float64 {
	factor := 1.0
	for _, zone := range zones {
		distance := haversine(p, LatLng{Lat: zone.Lat, Lng: zone.Lng})
		if distance >= zone.RadiusM {
			continue
		}
		blend := distance / zone.RadiusM
		factor = math.Min(factor, zone.SpeedFactor+(1-zone.SpeedFactor)*blend*blend)
	}
	return factor
}

// step tiến agent dt giây và trả về vị trí thật cùng hướng đi.
func (agent *Agent) step(dt float64, zones []Zone, rng *rand.Rand) (LatLng, float64) {
	position, heading := agent.route.At(agent.dist)
	factor := slowdown(position, zones)
	target := agent.cruise * factor
	if factor < 0.6 {
		// Dừng-đi trong vùng tắc.
		target *= 0.5 + 0.5*math.Max(0, math.Sin(agent.elapsed/6+agent.phase))
	}
	if agent.route.TurnAhead(agent.dist, 25) > 40 {
		target = math.Min(target, 3.5)
	}
	target *= 0.92 + rng.Float64()*0.13

	delta := math.Min(target-agent.speed, agent.maxAccel*dt)
	delta = math.Max(delta, -agent.maxBrake*dt)
	agent.speed = math.Max(0, agent.speed+delta)
	agent.dist += agent.speed * dt
	agent.elapsed += dt

	if agent.dist >= agent.route.Length() {
		agent.pos = agent.route.End()
		agent.route = nil
		agent.speed = 0
	}
	return position, heading
}

// event tạo bản ghi GPS (có nhiễu) cho vị trí hiện tại.
func (agent *Agent) event(
	position LatLng,
	heading float64,
	now time.Time,
	dt float64,
	rng *rand.Rand,
) gps.RequestPayload {
	horizontalAcc := 3 + rng.Float64()*6
	sigmaDeg := horizontalAcc / 3 / 111000
	lat := position.Lat + rng.NormFloat64()*sigmaDeg
	lng := position.Lng + rng.NormFloat64()*sigmaDeg/math.Cos(position.Lat*math.Pi/180)
	speed := math.Max(0, agent.speed+rng.NormFloat64()*0.2)
	reportedHeading := -1.0
	if speed >= 0.5 {
		reportedHeading = math.Mod(heading+rng.NormFloat64()*3+360, 360)
	}

	local := now.In(vietnamZone)
	unix := float64(now.UnixMilli()) / 1000
	return gps.RequestPayload{
		DriverID: agent.ID,
		// Cắt (không làm tròn) về phần mười giây để 59.96 không thành "60.0".
		TTimestamp:    fmt.Sprintf("%02d:%02d.%d", local.Minute(), local.Second(), local.Nanosecond()/100_000_000),
		Lat:           ptr(round(lat, 6)),
		Lng:           ptr(round(lng, 6)),
		Bearing:       ptr(round(reportedHeading, 2)),
		BearingAcc:    ptr(round(5+rng.Float64()*15, 1)),
		HorizontalAcc: ptr(round(horizontalAcc, 1)),
		Speed:         ptr(round(speed, 3)),
		SpeedAcc:      ptr(round(0.2+rng.Float64()*0.8, 2)),
		TimeDelta:     ptr(dt),
		VerticalAcc:   ptr(round(3+rng.Float64()*5, 1)),
		Status:        "IN TRIP",
		VehicleType:   agent.VehicleType,
		Time: fmt.Sprintf(
			"%d/%d/%d %d:%02d", local.Month(), local.Day(), local.Year(), local.Hour(), local.Minute(),
		),
		Timestamp: ptr(unix),
		Altitude:  ptr(round(5+rng.NormFloat64()*1.5, 1)),
	}
}

func ptr(value float64) *float64 { return &value }

func round(value float64, places int) float64 {
	scale := math.Pow(10, float64(places))
	return math.Round(value*scale) / scale
}
