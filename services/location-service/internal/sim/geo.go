// Package sim mô phỏng tài xế di chuyển trên đường thật và phát sự kiện GPS.
package sim

import (
	"math"
	"sort"
)

const earthRadiusMeters = 6371000.0

type LatLng struct {
	Lat float64
	Lng float64
}

func haversine(a, b LatLng) float64 {
	phi1, phi2 := a.Lat*math.Pi/180, b.Lat*math.Pi/180
	dPhi := phi2 - phi1
	dLambda := (b.Lng - a.Lng) * math.Pi / 180
	h := math.Sin(dPhi/2)*math.Sin(dPhi/2) +
		math.Cos(phi1)*math.Cos(phi2)*math.Sin(dLambda/2)*math.Sin(dLambda/2)
	return 2 * earthRadiusMeters * math.Asin(math.Sqrt(h))
}

func bearing(a, b LatLng) float64 {
	phi1, phi2 := a.Lat*math.Pi/180, b.Lat*math.Pi/180
	dLambda := (b.Lng - a.Lng) * math.Pi / 180
	y := math.Sin(dLambda) * math.Cos(phi2)
	x := math.Cos(phi1)*math.Sin(phi2) - math.Sin(phi1)*math.Cos(phi2)*math.Cos(dLambda)
	return math.Mod(math.Atan2(y, x)*180/math.Pi+360, 360)
}

func angleDiff(a, b float64) float64 {
	return math.Abs(math.Mod(a-b+540, 360) - 180)
}

// Polyline là đường gấp khúc có tra cứu vị trí theo quãng đường đã đi.
type Polyline struct {
	points     []LatLng
	cumulative []float64
}

func NewPolyline(points []LatLng) *Polyline {
	cumulative := make([]float64, len(points))
	for index := 1; index < len(points); index++ {
		cumulative[index] = cumulative[index-1] + haversine(points[index-1], points[index])
	}
	return &Polyline{points: points, cumulative: cumulative}
}

func (line *Polyline) Length() float64 {
	if len(line.cumulative) == 0 {
		return 0
	}
	return line.cumulative[len(line.cumulative)-1]
}

func (line *Polyline) Start() LatLng { return line.points[0] }
func (line *Polyline) End() LatLng   { return line.points[len(line.points)-1] }

// At trả về vị trí và hướng (độ) sau khi đi được distance mét.
func (line *Polyline) At(distance float64) (LatLng, float64) {
	if len(line.points) < 2 {
		return line.points[0], 0
	}
	distance = math.Min(math.Max(distance, 0), line.Length())
	// segment i chứa distance: cumulative[i] <= distance <= cumulative[i+1]
	segment := sort.SearchFloat64s(line.cumulative, distance) - 1
	segment = min(max(segment, 0), len(line.points)-2)

	length := line.cumulative[segment+1] - line.cumulative[segment]
	ratio := 0.0
	if length > 0 {
		ratio = (distance - line.cumulative[segment]) / length
	}
	from, to := line.points[segment], line.points[segment+1]
	return LatLng{
		Lat: from.Lat + ratio*(to.Lat-from.Lat),
		Lng: from.Lng + ratio*(to.Lng-from.Lng),
	}, bearing(from, to)
}

// TurnAhead là góc rẽ (độ) giữa hướng hiện tại và hướng sau lookahead mét.
func (line *Polyline) TurnAhead(distance, lookahead float64) float64 {
	_, here := line.At(distance)
	_, there := line.At(distance + lookahead)
	return angleDiff(here, there)
}
