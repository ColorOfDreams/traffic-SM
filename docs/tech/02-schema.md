# Schema runtime

Nguồn: `services/location-service/internal/location/model.go`.

`CanonicalEvent`, `MatchedObservation` và Tile38 dưới đây là schema runtime hiện tại của congestion 5 phút.

## CanonicalEvent

Kết quả chuẩn hóa từ GPS thô, được publish vào Kafka `gps.raw.v2` (JSON, key = `driver_id`).

```go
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
}
```

Quy tắc chất lượng: `IN TRIP` có `horizontal_acc >20m`, `vertical_acc >30m` hoặc `speed_acc >5m/s` bị lọc khỏi luồng location; `status=OFFLINE` bị lọc hoàn toàn. `horizontal_acc=20m` vẫn đi map matching nhưng có `speed_observation_candidate=false`. Speed ngoài `0–120 km/h` thành `null`; `speed=0` được giữ. Giá trị âm ở field accuracy tùy chọn thành `null`; `horizontal_acc` âm không thể map matching. `ONLINE` được publish với `lifecycle_control=true`, `matching_candidate=false` kể cả khi accuracy thấp; chỉ `IN TRIP` được dùng cho GraphHopper/congestion. `vehicle_type` được quy về `car`/`bike`.

`DriverTripGateState` được ghi vào compacted topic `driver.trip-gate.v1`, key `driver_id`. State gồm phase `ONLINE|PENDING_START|ACTIVE`, trip/timestamp và source topic-partition-offset để event replay không áp dụng state cũ.

`Trace` — đơn vị buffer theo driver trước khi gửi GraphHopper:

```go
type Trace struct {
	DriverID      string           `json:"driver_id"`
	Points        []CanonicalEvent `json:"points"`
	OverlapPoints int              `json:"overlap_points"`
}
```

## MatchedObservation

Kết quả map matching, publish vào Kafka `gps.matched.v2` (JSON, key = `graph_version:traversal_key`).

```go
type MatchStatus string
const (
	MatchStatusMatched   MatchStatus = "MATCHED"
	MatchStatusFiltered  MatchStatus = "FILTERED"
	MatchStatusUnmatched MatchStatus = "UNMATCHED"
)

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
```

Chi tiết ý nghĩa `match_status` vs `matched`, road class nào có `traffic_eligible=true`: xem `docs/map-matching.md`.

## Logical schema của congestion window

Schema logic nội bộ, không phải Kafka message mới:

```text
CongestionWindowKey {
  graph_version: string
  traversal_key: int64
  vehicle_type: "car" | "bike"
  window_start: update_time - 5 minutes
  window_end: update_time
}

WindowAccumulator {
  started_at: event-time aligned to 5 minutes
  weighted_ratio_sum: float64
  total_weight: float64
  exact_driver_hashes: uint64[20]
  distinct_driver_hll: uint8[256]
  observation_bloom: uint64[128]
  sample_count: int >= 1
  first_source_offset: int64
}

CongestionMeasurement {
  key: CongestionWindowKey
  status: FREE | MODERATE | SLOW | CONGESTED
  ratio: time-weighted average in [0,1]
  score: 1-ratio
  driver_count: int >= 5
  data_sufficient: true
}
```

Snapshot Tile38 được định danh bởi `graph_version + traversal_key`; `window_ended_at` cho biết lần tính gần nhất.

## Tile38 object — runtime hiện tại

Nguồn: `services/location-service/internal/location/congestion.go`. Object ID: `EdgeObjectID(graph_version, traversal_key)`.

### Field chung

Field chung cho toàn edge:

```text
fallback_initial_delay_seconds, fallback_step_interval_seconds,
minimum_driver_count, window_seconds, update_interval_seconds,
window_started_at, window_ended_at, aggregation_method, updated_at
```

Với mỗi loại xe trong `["car", "bike"]`, state authoritative luôn có prefix `car_`/`bike_`:

- Đủ ít nhất 5 driver: `{type}_traffic_status`, `{type}_raw_traffic_status`, `{type}_current_speed`, `{type}_reference_speed`, `{type}_ratio`, `{type}_score`, `{type}_sample_count`, `{type}_driver_count`, `{type}_updated_at`, `{type}_status_updated_at`, `{type}_data_sufficient="1"`, `{type}_fallback_step="0"`, `{type}_last_sufficient_at`.
- Thiếu dữ liệu sau khi từng có state: `{type}_traffic_status`, `{type}_driver_count`, `{type}_data_sufficient="0"`, `{type}_fallback_step`, `{type}_last_sufficient_at`, `{type}_status_updated_at`.
- Chưa từng đủ dữ liệu: các field của loại đó được ghi `"0"` để dọn state cũ.

### Khi edge không có sample mới trong window — fallback

```text
{type}_traffic_status, {type}_data_sufficient="0",
{type}_last_sufficient_at, {type}_fallback_step, {type}_status_updated_at
```

Fallback chỉ ghi loại xe đang thiếu; tuyệt đối không ghi đè loại còn lại đang đủ dữ liệu.

### Field UI đọc lại

Request bắt buộc:

```json
{"city":"hanoi","vehicle_type":"bike","traversal_keys":[42,43]}
```

API chọn prefix theo `vehicle_type`, rồi trả response phẳng chỉ chứa đúng state đó: `vehicle_type`, `traffic_status`, `raw_traffic_status`, speed, ratio, score, sample/driver count, sufficiency và fallback metadata.

## Output logic congestion 5 phút

Khi một vehicle type đủ 5 driver, measurement của riêng loại đó cung cấp:

```text
{type}_traffic_status, {type}_raw_traffic_status,
{type}_data_sufficient=1,
{type}_ratio, {type}_score, {type}_driver_count,
window_started_at, window_ended_at,
window_seconds=300, update_interval_seconds=300,
{type}_last_sufficient_at, {type}_fallback_step=0, {type}_updated_at
```

Khi không đủ:

```text
{type}_traffic_status, {type}_data_sufficient=0,
{type}_last_sufficient_at, {type}_fallback_step,
fallback_initial_delay_seconds=360,
fallback_step_interval_seconds=180,
{type}_status_updated_at
```

Các field overall và candidate cũ được ghi `0` khi worker cập nhật edge để dọn dữ liệu legacy; Traffic API không đọc chúng.
