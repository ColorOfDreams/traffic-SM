# Location Service

Go service chịu trách nhiệm nhận GPS, publish Kafka, map matching, tính congestion và cung cấp API phục vụ UI.

## Luồng xử lý

```text
POST /locations
→ validate CSV → CanonicalEvent → gps.raw.v2
→ TripGate + driver.trip-gate.v1 (compacted)
→ 8 match workers → GraphHopper → MatchedObservation → gps.matched.v2
→ 4 congestion workers → event-time accumulator 5 phút, grace 90 giây → Tile38
```

## HTTP API

| Method | Path | Mục đích |
|---|---|---|
| `GET` | `/health` | Health check |
| `GET` | `/metrics/performance` | Counter và histogram pipeline |
| `POST` | `/demo/congestion/flush-now` | Demo-only: yêu cầu tất cả congestion worker tính ngay |
| `POST` | `/locations` | Nhận CSV GPS |
| `GET` | `/ui/graph-edges?city=&bbox=&limit=` | Geometry debug từ Tile38, limit 1–5,000 |
| `POST` | `/ui/traffic/query` | Lấy traffic cho một `vehicle_type=car|bike` theo danh sách traversal key |
| `POST` | `/ui/map-match/graphhopper` | Preview map matching |
| `POST` | `/ui/e2e-test/runs` | Tạo E2E fixture run |
| `GET` | `/ui/e2e-test/runs/{runID}` | Theo dõi E2E run |

`POST /locations` dùng `Content-Type: text/csv`. Schema và validation được mô tả tại [kiến trúc](../../docs/architecture.md).

Traffic query input:

```json
{
  "city": "hanoi",
  "traversal_keys": [5381398, 5381424]
}
```

Response trả trạng thái tổng và, nếu đã đo được, state con `car`/`bike`.

## Cấu hình chính

| Biến | Giá trị Compose hiện tại |
|---|---|
| `KAFKA_RAW_TOPIC` | `gps.raw.v2` |
| `KAFKA_MATCHED_TOPIC` | `gps.matched.v2` |
| `KAFKA_TRIP_GATE_TOPIC` | `driver.trip-gate.v1` |
| `MATCH_COUNT` | `8` |
| `CONGESTION_COUNT` | `4` |
| `TRACE_FLUSH_INTERVAL` | `30s` |
| `TRACE_LOOKAHEAD_COUNT` | `2` |
| `TRACE_MAX_POINT_GAP` | `20s` |
| `DRIVER_INACTIVITY_TIMEOUT` | `2m` |
| `GRAPHHOPPER_GPS_ACCURACY` | `10` |
| `CONGESTION_WINDOW` | `5m` |
| `CONGESTION_UPDATE_INTERVAL` | `5m` |
| `ENABLE_DEMO_CONTROLS` | `false`; `docker-compose.perf.yml` bật `true` cho demo |
| `MATCHER_KIND` | `graphhopper` |

Pipeline E2E hiện chỉ hỗ trợ `MATCHER_KIND=graphhopper`; Tile38 matcher tồn tại cho so sánh nhưng không được chấp nhận trong `main`.

## Collection

Base Compose dùng `_prod`; performance override dùng collection test. Congestion dùng cùng `graph_version + traversal_key` để tìm object ở mọi collection cấu hình, cập nhật collection chứa edge và bỏ qua lỗi `id not found` ở collection còn lại.

## Test

```powershell
go test ./internal/location ./internal/graphhopper ./internal/tile38 ./internal/ui
```

Các test cần chứng minh thêm ngoài exit code: event-time/time-weighted average, grace 90 giây, safe Kafka offset, severity không đổi theo driver count, boundary score `0.3/0.5/0.8`, minimum driver, car/bike critical state, access và Tile38 fields.
