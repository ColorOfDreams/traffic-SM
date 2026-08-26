# Map matching — input/output

Chi tiết đầy đủ (thiết kế trace/overlap, road class, case đã test, số liệu kiểm chứng): `docs/map-matching.md`. File này chỉ tóm input/output.

## Input

Kafka `gps.raw.v2`, consumer group `location-map-matching-raw-v2`, keyed theo `driver_id`. TripGate dùng `ONLINE` làm control event; chỉ point `IN TRIP` sau khi gate thành `ACTIVE` mới được gom thành `Trace`.

## Xử lý — tham số hiện tại (`docker-compose.yml`, service `location-service`)

```text
TRACE_FLUSH_INTERVAL     = 30s   # mốc đóng trace theo recorded_at của từng driver
TRACE_LOOKAHEAD_COUNT    = 2     # giữ lại 2 điểm cuối làm ngữ cảnh tương lai
TRACE_MAX_POINT_GAP      = 20s   # gap giữa 2 điểm liên tiếp vượt mốc này → đóng sớm trace
DRIVER_INACTIVITY_TIMEOUT = 2m   # driver im lặng quá mốc này → coi như kết thúc trace
MATCH_COUNT               = 8    # số worker match song song
MATCH_POLL_SIZE           = 100
GRAPHHOPPER_GPS_ACCURACY  = 10   # mét, truyền cho GraphHopper
GRAPHHOPPER_TIMEOUT        = 5s
```

Điểm tối thiểu để một trace được match tại mốc flush: 5 điểm mới (nếu chưa đủ, giữ nguyên buffer, đợi mốc 30s kế tiếp — hiệu lực window driver đó giãn ra 60s, không ảnh hưởng driver khác).

TripGate chạy trước trace:

```text
ONLINE --(nhận IN TRIP)--> PENDING_START
PENDING_START → ACTIVE khi 2 tick >=2m/s, displacement >=10m hoặc đã chờ 30s
ACTIVE + stop → giữ tối đa 60s
stop + IN TRIP chạy tiếp → trả stop points vào trace
stop + ONLINE → bỏ stop points, terminal flush và xóa overlap/anchor
```

Transition được ghi đồng bộ vào `driver.trip-gate.v1`. Raw offset dùng safe commit frontier theo partition: mọi GPS còn trong TripGate, trace hoặc lookahead chặn commit cho tới khi đã publish hoặc bị loại có chủ đích. Nếu restart làm raw replay chồng lên checkpoint TripGate, state được dựng lại từ raw thay vì skip record. Runtime là at-least-once, chưa phải Kafka transaction exactly-once.

Gọi GraphHopper qua `internal/graphhopper/client.go`, endpoint `GRAPHHOPPER_URLS` (2 replica: `graphhopper-1:8989`, `graphhopper-2:8989`), profile theo vehicle type: `car` → `GRAPHHOPPER_CAR_PROFILE=car`, `bike` → `GRAPHHOPPER_MOTORCYCLE_PROFILE=motorcycle`.

## Output

`MatchedObservation` (schema đầy đủ ở [02-schema.md](02-schema.md)) → publish Kafka `gps.matched.v2`, key = `graph_version:traversal_key`.

Ba trạng thái match (`match_status`) và cách phục hồi điểm `FILTERED`: xem `docs/map-matching.md` mục "Ba trạng thái" và "Khôi phục điểm FILTERED" — không lặp lại ở đây.

Road class có `traffic_eligible=true`: `motorway`, `trunk`, `primary`, `secondary`, `tertiary` và các biến thể `_link`. Residential/service vẫn match được nhưng không tham gia congestion.

## Đã kiểm chứng bằng dữ liệu thật

Bảng kết quả case khó (song song, cầu vượt, dưới cầu, điểm cắt nhạy cảm) theo số điểm lookahead — xem `docs/map-matching.md` phần "Bộ case `data/map-matching-cases/`". Kết luận: overlap/lookahead = 2 là điểm đủ tối thiểu; điểm mục tiêu cố định 8 (thiết kế cũ) đã bị loại bỏ vì không cho kết quả chính xác hơn 5 điểm trên case thật.
