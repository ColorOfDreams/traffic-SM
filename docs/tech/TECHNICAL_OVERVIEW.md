# Traffic System — technical overview

Cập nhật: **15/08/2026**. Đây là bản đọc nhanh, cô đọng từ bộ `docs/tech`. Các file đánh số vẫn là nguồn chi tiết; code và cấu hình runtime là nguồn sự thật cuối cùng.

## 1. Mục tiêu và ranh giới

Hệ thống nhận GPS tài xế, map match lên directed road segment, suy ra congestion độc lập cho `car` và `bike`, lưu snapshot vào Tile38 và phục vụ UI/routing.

| Thành phần | Trách nhiệm |
|---|---|
| `location-service` | HTTP ingestion, chuẩn hóa GPS, Kafka producer/consumer, trace buffer, gọi matcher, congestion, Tile38 client, Traffic API và metrics |
| GraphHopper ×2 | HMM map matching theo profile `car`/`motorcycle` |
| Kafka | Tách ingestion, map matching và congestion; giữ event/consumer offset |
| Tile38 | Directed-edge geometry và traffic snapshot mới nhất |
| `simulator-service` | Sinh/replay GPS qua HTTP, không ghi Kafka trực tiếp |
| Vite/React UI | Query traffic theo viewport và loại xe, không tự tính congestion/fallback |
| Routing/ETA | Consumer bên ngoài repository |

Match worker, congestion worker, trace buffer và fallback scheduler là goroutine/package bên trong `location-service`, không phải service riêng.

## 2. Luồng end-to-end hiện tại

```text
GPS devices / simulator
→ POST /locations (CSV 19 cột, tối đa 10 MiB)
→ CanonicalEvent
→ Kafka gps.raw.v2, key=driver_id
→ TripGate ONLINE/PENDING_START/ACTIVE
→ compacted state driver.trip-gate.v1
→ trace RAM theo driver
→ GraphHopper map matching
→ MatchedObservation
→ Kafka gps.matched.v2, key=graph_version:traversal_key
→ validate và aggregate vào tumbling event-time window 5 phút
→ một accumulator theo segment + vehicle + window
→ time-weighted average ratio theo từng recorded_at, grace 90 giây
→ distinct driver kiểm tra sufficiency
→ FREE / MODERATE / SLOW / CONGESTED
→ Tile38 snapshot
→ POST /ui/traffic/query
→ MapLibre UI / routing
```

Kafka key raw giữ thứ tự từng tài xế; key matched đưa toàn bộ observation của một directed segment về cùng partition owner. `graph_version` luôn đi cùng `traversal_key`, không trộn edge giữa hai graph.

## 3. GPS ingestion và chất lượng dữ liệu

Input header:

```text
driver_id,t_timestamp,lat,lng,bearing,bearing_acc,horizontal_acc,speed,
speed_acc,time_delta,vertical_acc,status,vehicle_type,time,timestamp,
altitude,side,delta_time,distance
```

Quy tắc chính:

- `recorded_at` được dựng từ thời gian nguồn Việt Nam rồi chuẩn hóa UTC.
- Speed dùng `m/s`; `<0` hoặc `>33,33 m/s` (`120 km/h`) thành `null`; `0` hợp lệ.
- `IN TRIP` có `horizontal_acc >20m`, `vertical_acc >30m` hoặc `speed_acc >5m/s` bị lọc khỏi luồng location; `status=OFFLINE` bị lọc hoàn toàn.
- `ONLINE` được giữ làm lifecycle control kể cả khi accuracy thấp nhưng không vào GraphHopper. Congestion chỉ nhận speed `IN TRIP` khi `horizontal_acc <20m`, có `speed_acc` và speed hợp lệ.
- Sentinel như `-1` ở field tùy chọn thành `null`/`quality_flags`, không làm hỏng toàn record.
- Vehicle được chuẩn hóa thành `car` hoặc `bike`; hai nhánh không trộn dữ liệu.
- HTTP `202` chỉ xác nhận event hợp lệ đã publish Kafka, không xác nhận matching/congestion hoàn tất.

Schema runtime quan trọng:

- `CanonicalEvent`: GPS đã chuẩn hóa cùng cờ `matching_candidate`, `lifecycle_control`, `speed_observation_candidate`, `quality_flags`.
- `MatchedObservation`: `graph_version`, driver/time/speed/status/vehicle, match flags, `traversal_key`, road class và reference metadata.
- `point_index` chỉ có ý nghĩa trong một trace, không phải định danh toàn cục.

## 4. Map matching

```text
gps.raw.v2
→ 8 match workers
→ TripGate theo driver
→ buffer theo driver_id
→ flush theo recorded_at mỗi 30s
→ giữ 2 point lookahead
→ gap >20s đóng trace sớm; inactive 2m đóng trace
→ GraphHopper car/motorcycle
→ gps.matched.v2
```

Tham số chính: `MATCH_COUNT=8`, `MATCH_POLL_SIZE=100`, `TRACE_FLUSH_INTERVAL=30s`, `TRACE_LOOKAHEAD_COUNT=2`, `TRACE_MAX_POINT_GAP=20s`, `GRAPHHOPPER_TIMEOUT=5s`.

Trace cần ít nhất 5 point mới tại mốc flush; nếu chưa đủ thì chờ mốc tiếp theo. Road class tham gia traffic: `motorway`, `trunk`, `primary`, `secondary`, `tertiary` và biến thể `_link`. Residential/service vẫn có thể match nhưng không dùng cho congestion.

TripGate xác nhận ACTIVE bằng hai tick từ `2m/s`, displacement `10m` hoặc timeout `30s`. Stop đang ACTIVE được giữ tối đa `60s`: chạy lại thì trả vào trace; chuyển ONLINE thì bỏ stop, terminal flush và xóa overlap/anchor. Transition được changelog vào compacted topic `driver.trip-gate.v1`; processing guarantee là at-least-once/idempotent theo raw source offset.

GraphHopper hiện trả cả:

- `matched_points`: point index, traversal, eligibility, road class, snapped coordinate;
- `matched_transitions`: các segment nằm giữa hai GPS point, gồm `traversal_key`, `matched_distance_m`, `baseline_duration_ms`.

Go runtime hiện chỉ publish dữ liệu dựa trên `matched_points`; `matched_transitions` chưa đi vào Kafka contract.

## 5. Kafka và failure semantics

| Topic | Key | Value | Consumer group |
|---|---|---|---|
| `gps.raw.v2` | `driver_id` | `CanonicalEvent` | `location-map-matching-raw-v2` |
| `driver.trip-gate.v1` | `driver_id` | `DriverTripGateState` | restore trực tiếp khi location-service khởi động |
| `gps.matched.v2` | `graph_version:traversal_key` | `MatchedObservation` | `location-congestion-matched-v2` |

Cả ba topic runtime có 8 partition, replication factor 1; auto-create bị tắt. `driver.trip-gate.v1` dùng `cleanup.policy=compact`. `location-service` dùng `franz-go`; simulator và UI chỉ giao tiếp HTTP.

- Raw được commit sau khi xử lý/publish matched thành công.
- Congestion giữ offset mới nhất theo topic-partition và chỉ commit sau flush Tile38 thành công.
- Crash trước boundary có thể replay gần một cửa sổ; dedupe `(segment, vehicle_type, driver_id, recorded_at)` giữ kết quả idempotent trong bucket hiện tại.
- Consume counter có thể tăng trước committed offset; Kafka group lag giữa hai boundary không đồng nghĩa processing backlog.

## 6. Congestion runtime hiện tại

### Input hợp lệ

Observation cần đồng thời: `matched=true`, `traffic_eligible=true`, `speed_observation_candidate=true`, `status=IN TRIP`, `vehicle_type=car|bike`, có traversal key, speed `0..33,33 m/s` và road class có reference speed.

### State trong RAM

```text
graph_version + traversal_key
→ vehicle_type
  → event-time window 5 phút
    → weighted_ratio_sum + total_weight + sample_count + exact-driver[20]/HLL[256] + Bloom[8192 bit]
```

Mỗi observation cập nhật aggregate O(1). Bucket kết thúc trước rolling cutoff bị xóa; không còn speed slice hoặc median theo driver.

### Window và công thức

Mặc định mỗi 5 phút (có thể override `CONGESTION_WINDOW`/`CONGESTION_UPDATE_INTERVAL` khi demo):

```text
window_start = floor(recorded_at / 5 phút)
ratio = clamp(speed / vehicle_reference_speed, 0, 1)
time_weight = 1 + (recorded_at-window_start)/300s
vehicle_ratio = Σ(ratio × time_weight) / Σ(time_weight)
vehicle_score = 1 - vehicle_ratio
```

`car` và `bike` đủ dữ liệu độc lập khi HLL ước lượng ít nhất 5 driver phân biệt. Driver count không tham gia severity.

| Score | Status |
|---:|---|
| `<=0,3` | `FREE` |
| `>0,3` và `<=0,5` | `MODERATE` |
| `>0,5` và `<=0,8` | `SLOW` |
| `>0,8` | `CONGESTED` |

Kết quả đủ dữ liệu được publish trực tiếp; không còn state machine xác nhận hai tick.

### Fallback

Fallback chạy mỗi phút, riêng từng loại xe:

```text
0:00–5:59  giữ state gần nhất
6:00       hạ một bậc
9:00       hạ thêm một bậc
12:00+     tiếp tục mỗi 3 phút tới FREE
```

`FREE` cùng `data_sufficient=0` là fallback, không phải bằng chứng vừa đo được đường thông thoáng.

## 7. Tile38 và Traffic API

Object ID gồm `graph_version + traversal_key`. Snapshot có metadata chung về window/fallback và field authoritative tách prefix `car_`/`bike_`: status, raw status, current/reference speed, ratio, score, sample/driver count, sufficiency, timestamps và fallback step.

Request UI:

```json
{"city":"hanoi","vehicle_type":"bike","traversal_keys":[42,43]}
```

API bắt buộc `vehicle_type=car|bike`, chọn đúng prefix và trả state phẳng của loại được yêu cầu. UI gom traversal key trong viewport, query theo chunk và cập nhật feature color.

## 8. Capacity đã kiểm chứng

Hai bài đo phải tách biệt:

- Full pipeline `HTTP → raw → GraphHopper → matched → congestion`: chưa giữ được `10.000 GPS point/s`; backlog quan sát được nằm trước `gps.matched`, bottleneck chính là map matching/GraphHopper.
- Direct congestion: `50.000 driver`, `10.000 matched observation/s`, `6 triệu message/10 phút`, `5.000 segment`, `4 worker`; consume/use đủ, 0 lỗi flush/Tile38.

Sau tối ưu representation RAM:

| Chỉ số | Trước | Sau |
|---|---:|---:|
| Peak working set | 3.783 MiB | 1.411 MiB |
| CPU trung bình | 34,86% | 26,80% |
| Flush trung bình | 2.290 ms | 1.763 ms |
| Tile38 update lỗi | 0 | 0 |

Peak RAM giảm `62,69%` mà output deterministic không đổi. Chưa được suy ra capacity `35.000 matched/s`; chưa có soak 30–60 phút, long-tail 222k segment hoặc replay production để đo accuracy/coverage.

## 9. Quyết định hiện tại và việc còn mở

Congestion worker không triển khai SegmentVisit, median từng driver, personal-stop hay peer-consensus. Pickup/dropoff có bằng chứng `ONLINE` được TripGate xử lý trước map matching. Worker cũng không loại nhóm xe đứng chỉ vì vẫn có xe khác di chuyển, vì đèn đỏ cho phép rẽ có thể tạo cùng mẫu.

Việc còn mở là replay ground truth để đo sai số HLL/Bloom, ảnh hưởng tần suất GPS, message trùng, coverage, detection delay và flicker. Chỉ bổ sung POI/pickup-zone hoặc traversal theo hướng rẽ khi dữ liệu thật chứng minh cần thiết.

## 10. Kiểm chứng và tài liệu chi tiết

Các quyết định vận hành còn mở: commit cadence/checkpoint, soak heap/GC, tải `35k matched/s`, phân bố long-tail, scale partition, legacy Tile38 cleanup và hysteresis quanh ngưỡng.

- Unit/integration Go: `go test ./...`.
- Map matching: fixture `data/map-matching-cases/` và matcher comparison.
- Direct load: `services/location-service/cmd/congestion-load`.
- Artifact benchmark: `data/benchmark-results/`.
- Sơ đồ editable: `D:/vinsmartfuture/docs/HLD.drawio` và `D:/vinsmartfuture/docs/congestion_full.drawio`.

Chi tiết theo chủ đề nằm tại các file `00-*.md` đến `10-*.md` trong thư mục này.
