// Package tile38match cung cấp một Matcher thay thế GraphHopper để so sánh
// performance/matched rate: map matching bằng cách tìm edge Tile38 gần nhất
// cho từng điểm GPS, dùng bearing để phá vỡ trường hợp cân bằng giữa hai
// chiều của cùng một con đường.
//
// Khác biệt cố hữu so với GraphHopper: mỗi điểm được match độc lập, không có
// transition probability giữa các điểm liên tiếp trong trace. Chưa xử lý
// trường hợp hai đoạn đường song song khác cao độ (đường trên cao) và chưa
// trả max_speed vì object Tile38 hiện không lưu speed limit.
package tile38match

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/location"
)

// TileStore là tập lệnh Tile38 tối thiểu matcher cần dùng.
//
// Kết nối truyền vào PHẢI là kết nối riêng, không dùng chung với nơi khác
// (ví dụ Congestion.store). NewClient bật "OUTPUT json" một lần trên kết nối
// này để NEARBY trả JSON thay vì RESP array lồng nhau (client TCP hiện tại
// trong internal/tile38 chỉ đọc được simple string/integer/error/bulk string,
// không đọc được kiểu array). Chế độ output là trạng thái toàn cục theo kết
// nối: nếu dùng chung với Congestion, các lệnh FSET sẽ trả lỗi dạng JSON thay
// vì "-ERR ...", làm isTile38IDNotFound không còn nhận diện được lỗi.
type TileStore interface {
	Do(...string) (string, error)
}

type Config struct {
	Collections      []string
	GraphVersion     string
	SearchLimit      int
	MinRadiusM       float64
	MaxRadiusM       float64
	RadiusMultiplier float64
}

type Client struct {
	store            TileStore
	collections      []string
	graphVersion     string
	searchLimit      int
	minRadiusM       float64
	maxRadiusM       float64
	radiusMultiplier float64
}

type retryableError struct {
	err error
}

func (err *retryableError) Error() string   { return err.err.Error() }
func (err *retryableError) Unwrap() error   { return err.err }
func (err *retryableError) Retryable() bool { return true }

func NewClient(config Config, store TileStore) (*Client, error) {
	if len(config.Collections) == 0 {
		return nil, fmt.Errorf("tile38match: at least one collection is required")
	}
	if config.SearchLimit <= 0 {
		return nil, fmt.Errorf("tile38match: search limit must be positive")
	}
	if config.MinRadiusM <= 0 || config.MaxRadiusM < config.MinRadiusM {
		return nil, fmt.Errorf("tile38match: invalid radius configuration")
	}
	if config.RadiusMultiplier <= 0 {
		return nil, fmt.Errorf("tile38match: radius multiplier must be positive")
	}
	if _, err := store.Do("OUTPUT", "json"); err != nil {
		return nil, fmt.Errorf("tile38match: switch connection to JSON output: %w", err)
	}
	return &Client{
		store: store, collections: config.Collections, graphVersion: config.GraphVersion,
		searchLimit: config.SearchLimit, minRadiusM: config.MinRadiusM, maxRadiusM: config.MaxRadiusM,
		radiusMultiplier: config.RadiusMultiplier,
	}, nil
}

// Match match từng điểm trong trace độc lập, bỏ qua các điểm overlap đã được
// xử lý ở trace trước (giống quy ước của graphhopper.Client.Match).
func (client *Client) Match(ctx context.Context, input location.Trace) ([]location.MatchedObservation, error) {
	startIndex := min(input.OverlapPoints, len(input.Points))
	observations := make([]location.MatchedObservation, 0, len(input.Points)-startIndex)
	for index := startIndex; index < len(input.Points); index++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		observation, err := client.matchPoint(input.Points[index], index, input.DriverID)
		if err != nil {
			return nil, err
		}
		observations = append(observations, observation)
	}
	return observations, nil
}

func (client *Client) matchPoint(point location.CanonicalEvent, index int, driverID string) (location.MatchedObservation, error) {
	radius := clampRadius(point.HorizontalAcc*client.radiusMultiplier, client.minRadiusM, client.maxRadiusM)

	var candidates []candidate
	for _, collection := range client.collections {
		found, err := client.searchNearby(collection, point.Latitude, point.Longitude, radius)
		if err != nil {
			return location.MatchedObservation{}, err
		}
		candidates = append(candidates, found...)
	}

	observation := location.MatchedObservation{
		GraphVersion: client.graphVersion, DriverID: driverID, PointIndex: index,
		RecordedAt: point.RecordedAt, Speed: point.Speed, Status: point.Status,
		VehicleType: canonicalVehicleType(point), MatchStatus: location.MatchStatusUnmatched,
		SpeedObservationCandidate: point.SpeedObservationCandidate,
	}

	bearing := -1.0
	if point.Bearing != nil {
		bearing = *point.Bearing
	}
	best := selectCandidate(candidates, canonicalVehicleType(point), bearing)
	if best == nil {
		return observation, nil
	}
	observation.Matched = true
	observation.MatchStatus = location.MatchStatusMatched
	observation.TrafficEligible = true
	observation.TraversalKey = &best.TraversalKey
	if best.GraphVersion != "" {
		observation.GraphVersion = best.GraphVersion
	}
	return observation, nil
}

func canonicalVehicleType(point location.CanonicalEvent) string {
	if point.VehicleType == nil {
		return ""
	}
	return *point.VehicleType
}

func clampRadius(value, minValue, maxValue float64) float64 {
	if value < minValue {
		return minValue
	}
	if value > maxValue {
		return maxValue
	}
	return value
}

type candidate struct {
	TraversalKey     int64
	GraphVersion     string
	CarAccess        bool
	MotorcycleAccess bool
	Distance         float64
	Bearing          float64
	HasBearing       bool
}

// nearbyResponse phản ánh đúng format thực tế của Tile38 NEARBY: "fields" ở
// cấp response là tên field, còn "fields" trong từng object là mảng giá trị
// song song theo cùng thứ tự (đã kiểm chứng trực tiếp trên Tile38 đang chạy).
type nearbyResponse struct {
	OK      bool              `json:"ok"`
	Err     string            `json:"err"`
	Fields  []string          `json:"fields"`
	Objects []nearbyObjectRaw `json:"objects"`
}

type nearbyObjectRaw struct {
	ID       string          `json:"id"`
	Object   geometryPayload `json:"object"`
	Fields   []any           `json:"fields"`
	Distance float64         `json:"distance"`
}

type geometryPayload struct {
	Type        string      `json:"type"`
	Coordinates [][]float64 `json:"coordinates"`
}

func (client *Client) searchNearby(collection string, lat, lng, radius float64) ([]candidate, error) {
	response, err := client.store.Do(
		"NEARBY", collection,
		"LIMIT", strconv.Itoa(client.searchLimit),
		"DISTANCE",
		"POINT",
		strconv.FormatFloat(lat, 'f', -1, 64),
		strconv.FormatFloat(lng, 'f', -1, 64),
		strconv.FormatFloat(radius, 'f', -1, 64),
	)
	if err != nil {
		return nil, &retryableError{err: fmt.Errorf("Tile38 NEARBY %s: %w", collection, err)}
	}

	var decoded nearbyResponse
	if err := json.Unmarshal([]byte(response), &decoded); err != nil {
		return nil, fmt.Errorf("decode Tile38 NEARBY response: %w", err)
	}
	if !decoded.OK {
		return nil, fmt.Errorf("Tile38 NEARBY %s failed: %s", collection, decoded.Err)
	}

	candidates := make([]candidate, 0, len(decoded.Objects))
	for _, object := range decoded.Objects {
		item, ok := toCandidate(decoded.Fields, object)
		if !ok {
			continue
		}
		candidates = append(candidates, item)
	}
	return candidates, nil
}

func toCandidate(fieldNames []string, object nearbyObjectRaw) (candidate, bool) {
	if len(fieldNames) != len(object.Fields) {
		return candidate{}, false
	}
	values := make(map[string]any, len(fieldNames))
	for index, name := range fieldNames {
		values[name] = object.Fields[index]
	}

	traversalKey, ok := floatField(values, "traversal_key")
	if !ok {
		return candidate{}, false
	}
	carAccess, _ := boolField(values, "car_access")
	motorcycleAccess, _ := boolField(values, "motorcycle_access")
	graphVersion, _ := stringField(values, "graph_version")

	item := candidate{
		TraversalKey:     int64(traversalKey),
		GraphVersion:     graphVersion,
		CarAccess:        carAccess,
		MotorcycleAccess: motorcycleAccess,
		Distance:         object.Distance,
	}
	if bearing, ok := edgeBearing(object.Object.Coordinates); ok {
		item.Bearing = bearing
		item.HasBearing = true
	}
	return item, true
}

func floatField(values map[string]any, name string) (float64, bool) {
	value, ok := values[name].(float64)
	return value, ok
}

func boolField(values map[string]any, name string) (bool, bool) {
	value, ok := values[name].(bool)
	return value, ok
}

func stringField(values map[string]any, name string) (string, bool) {
	value, ok := values[name].(string)
	return value, ok
}

// edgeBearing tính hướng của edge từ điểm đầu tới điểm cuối geometry.
// GeoJSON coordinates là [lng, lat], không phải [lat, lng].
func edgeBearing(coordinates [][]float64) (float64, bool) {
	if len(coordinates) < 2 {
		return 0, false
	}
	start := coordinates[0]
	end := coordinates[len(coordinates)-1]
	if len(start) < 2 || len(end) < 2 {
		return 0, false
	}
	return bearingBetween(start[1], start[0], end[1], end[0]), true
}

func bearingBetween(lat1, lng1, lat2, lng2 float64) float64 {
	phi1 := lat1 * math.Pi / 180
	phi2 := lat2 * math.Pi / 180
	deltaLambda := (lng2 - lng1) * math.Pi / 180

	y := math.Sin(deltaLambda) * math.Cos(phi2)
	x := math.Cos(phi1)*math.Sin(phi2) - math.Sin(phi1)*math.Cos(phi2)*math.Cos(deltaLambda)
	theta := math.Atan2(y, x) * 180 / math.Pi
	return math.Mod(theta+360, 360)
}

func bearingDelta(a, b float64) float64 {
	diff := math.Abs(a - b)
	if diff > 180 {
		diff = 360 - diff
	}
	return diff
}

// distanceTieToleranceM: candidate trong khoảng này so với candidate gần
// nhất được coi là "cân bằng" và dùng bearing để chọn, ví dụ hai chiều ngược
// nhau của cùng một con đường thường có khoảng cách gần như bằng nhau.
const distanceTieToleranceM = 5.0

// selectCandidate chọn candidate gần nhất trong số candidate đủ điều kiện
// truy cập theo loại xe; nếu có nhiều candidate cách gần bằng nhau và điểm
// GPS có bearing hợp lệ, ưu tiên candidate có hướng edge khớp bearing nhất.
func selectCandidate(candidates []candidate, vehicleType string, pointBearing float64) *candidate {
	var eligible []candidate
	for _, item := range candidates {
		if hasAccess(item, vehicleType) {
			eligible = append(eligible, item)
		}
	}
	if len(eligible) == 0 {
		return nil
	}

	nearest := eligible[0]
	for _, item := range eligible[1:] {
		if item.Distance < nearest.Distance {
			nearest = item
		}
	}

	hasPointBearing := pointBearing >= 0 && pointBearing < 360
	if !hasPointBearing {
		return &nearest
	}

	best := nearest
	bestDelta := math.MaxFloat64
	for _, item := range eligible {
		if item.Distance > nearest.Distance+distanceTieToleranceM || !item.HasBearing {
			continue
		}
		delta := bearingDelta(item.Bearing, pointBearing)
		if delta < bestDelta {
			best = item
			bestDelta = delta
		}
	}
	return &best
}

func hasAccess(item candidate, vehicleType string) bool {
	switch vehicleType {
	case "car":
		return item.CarAccess
	case "bike":
		return item.MotorcycleAccess
	default:
		return item.CarAccess || item.MotorcycleAccess
	}
}
