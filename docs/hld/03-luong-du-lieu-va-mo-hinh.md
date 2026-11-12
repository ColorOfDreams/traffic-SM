# 3. Luồng dữ liệu và mô hình dữ liệu

## 3.1 Một điểm GPS đi từ đầu đến cuối

```mermaid
sequenceDiagram
    autonumber
    participant S as gps-simulator
    participant I as Ingest API
    participant K as Kafka
    participant T as Trace builder
    participant M as Map matcher
    participant G as GraphHopper
    participant P as Spark Streaming
    participant C as ClickHouse

    S->>I: POST /v1/ingest (mảng ≤ 5000 điểm)
    I->>I: Canonicalize từng điểm
    I->>K: gps.raw (key = driver_id)
    I-->>S: 202 {accepted, rejected[]}
    K->>T: đọc gps.raw
    T->>T: gom 5 điểm, giữ gối 2 điểm
    T->>K: gps.traces
    K->>M: đọc gps.traces
    M->>G: POST /match (GPX)
    G-->>M: matched_points (traversal_key, max_speed_kmh, eligible)
    M->>M: bỏ điểm gối (FreshObservations)
    M->>K: gps.matched
    K->>P: đọc gps.matched
    P->>P: window 10 s, watermark 30 s, trung vị tốc độ
    P->>C: INSERT congestion_states
    P->>K: traffic.congestion
```

Ý nghĩa từng bước:

1. **Kiểm tra** (`gps.Canonicalize`): bắt buộc có `driver_id`, `t_timestamp`, `time`; `status` thuộc `IN TRIP`, `ONLINE`, `OFFLINE`; `vehicle_type` thuộc `car`, `bike`; mọi số phải hữu hạn, tọa độ trong khoảng, `bearing` là -1 hoặc thuộc [0, 360), các sai số không âm. Bản ghi sai bị từ chối ngay ở cổng và nằm trong mảng `rejected` của phản hồi, không đi vào Kafka.
2. **Ghi `gps.raw`:** bản ghi đã chuẩn hóa (thêm `recorded_at`, UTC). Key là `driver_id`.
3. **Gom trace:** mỗi tài xế có một buffer. Đủ `TRACE_POINTS` (5) điểm, hoặc khoảng thời gian trong buffer đạt `TRACE_MAX_DURATION` (30 giây) thì đóng trace và giữ lại `TRACE_OVERLAP_POINTS` (2) điểm cuối làm điểm gối cho trace sau. Điểm có `recorded_at` không lớn hơn điểm trước bị từ chối.
4. **Map matching:** gửi cả trace cho GraphHopper. Mỗi điểm nhận về: đã khớp chưa, đoạn đường (`traversal_key`), tốc độ tối đa của đoạn, có đủ điều kiện tính giao thông không, tọa độ đã snap và khoảng cách snap.
5. **Loại điểm gối:** điểm gối đã được tính ở trace trước, nên bỏ đi để cùng một điểm không vào tính tốc độ hai lần (xem 5.1).
6. **Tổng hợp:** Spark gom theo `(graph_version, traversal_key, vehicle_type)` trong cửa sổ 10 giây.

## 3.2 Các topic Kafka

| Topic | Ai ghi | Ai đọc | Key | Nội dung |
|---|---|---|---|---|
| `gps.raw` | Ingest API, gps-replayer | Trace builder | `driver_id` | `CanonicalEvent`: một điểm GPS đã chuẩn hóa. |
| `gps.traces` | Trace builder | Map matcher | `driver_id` | `Trace`: `driver_id`, `points[]`, `started_at`, `ended_at`, `carried_points`. |
| `gps.matched` | Map matcher | Traffic stage (Go), Spark Streaming | `driver_id` | `MatchedObservation`: một điểm đã khớp vào đoạn đường. |
| `gps.dead-letter` | Mọi stage Go | Con người, công cụ phát lại | `driver_id` | Phong bì lỗi: `stage`, `error`, vị trí gốc (`topic`, `partition`, `offset`), nội dung gốc, `failed_at`. |
| `traffic.congestion` | Spark Streaming | Hệ thống bên ngoài (tùy chọn) | `traversal_key` | Một trạng thái tắc nghẽn của một cửa sổ. |

Cả 5 topic: 8 partition, replication factor 1, tạo bởi service `kafka-init`.

### Consumer group của các stage Go

| Stage | Group | Đọc | Ghi |
|---|---|---|---|
| Trace builder | `location-trace-builder-v1` | `gps.raw` | `gps.traces` |
| Map matcher | `location-map-matching-v2` | `gps.traces` | `gps.matched` |
| Traffic stage | `location-traffic-v1` | `gps.matched` | RAM (`StateStore`) |

## 3.3 Mô hình dữ liệu

### Điểm GPS (`gps.raw`)

| Nhóm | Trường | Ý nghĩa |
|---|---|---|
| Định danh | `driver_id`, `vehicle_type` (`car` hoặc `bike`), `status` | Tài xế, loại xe, trạng thái. Chỉ điểm `IN TRIP` mới được tính tắc nghẽn. |
| Vị trí | `lat`, `lng`, `altitude`, `bearing` | Tọa độ, độ cao, hướng (-1 nếu không biết). |
| Vận tốc | `speed` (m/s), `speed_acc` | Tốc độ và sai số. |
| Chất lượng | `horizontal_acc`, `vertical_acc`, `bearing_acc` | Sai số của cảm biến. |
| Thời gian | `time`, `t_timestamp`, `timestamp`, `time_delta`, `recorded_at` | Thời điểm báo, khoảng cách giữa hai lần báo, thời điểm chuẩn hóa. |

### Quan sát đã khớp (`gps.matched`)

| Trường | Ý nghĩa |
|---|---|
| `graph_version` | Phiên bản đồ thị đường (ví dụ `vietnam-20260730-motorcycle-v1`). Đổi đồ thị thì khóa đoạn đường đổi theo nên không được trộn. |
| `traversal_key` | Mã đoạn đường có hướng, chính là `edge key` của GraphHopper (hai chiều của cùng một cạnh có khóa khác nhau). |
| `matched`, `traffic_eligible` | Điểm đã khớp được không; có đủ điều kiện đưa vào tính giao thông không. |
| `max_speed_mps` | Tốc độ tối đa của đoạn (đổi từ km/h). |
| `snapped_lat`, `snapped_lng`, `snap_distance_m` | Vị trí sau khi khớp và khoảng lệch. |
| `speed`, `status`, `vehicle_type`, `recorded_at`, `point_index` | Lấy lại từ điểm gốc. |

### ClickHouse

`traffic.congestion_states` (một dòng cho mỗi đoạn × loại xe × cửa sổ 10 giây):

| Cột | Kiểu | Ghi chú |
|---|---|---|
| `graph_version`, `traversal_key`, `vehicle_type`, `window_start` | khóa | Cùng khóa thì giữ bản `updated_at` mới nhất. |
| `median_speed_mps` | Float64 | Trung vị tốc độ trong cửa sổ. |
| `reference_speed_mps`, `reference_source` | Nullable(Float64), String | Tốc độ chuẩn và nguồn (`batch_baseline`, `graphhopper_max_speed`, `none`). |
| `speed_ratio`, `congestion_score` | Nullable(Float64) | Tỉ lệ (tối đa 1) và `1 - ratio`. |
| `sample_count`, `driver_count`, `confidence` | số | Độ tin cậy của kết quả. |
| `level` | String | `FREE`, `SLOW`, `CONGESTED`, `UNKNOWN`. |

Engine `ReplacingMergeTree(updated_at)`, phân vùng theo ngày. Vì Spark ở chế độ *update* có thể ghi lại cùng một cửa sổ nhiều lần khi có dữ liệu đến muộn, nên khi đọc phải dùng `FINAL` (hoặc `argMax`) để lấy bản mới nhất.

`traffic.baseline_speed` (kết quả job batch): `graph_version`, `traversal_key`, `vehicle_type`, `hour_of_week` (0 là thứ Hai 00:00 giờ địa phương), `free_flow_speed_mps`, `sample_count`, `driver_count`, `computed_at`.

`traffic.latest_congestion` là view cho trạng thái mới nhất của mỗi đoạn trong 2 phút gần đây.

### Data lake (volume `lake`)

| Đường dẫn | Nội dung |
|---|---|
| `/lake/matched/date=YYYY-MM-DD/hour=H/` | Mọi quan sát từ `gps.matched`, định dạng Parquet, chia theo ngày và giờ (UTC). |
| `/lake/baseline/run=<epoch>/` | Kết quả mỗi lần chạy batch; giữ 3 bản gần nhất. |
| `/lake/_checkpoints/` | Checkpoint của Spark (vị trí đã đọc trong Kafka, trạng thái cửa sổ). |

### Tile38

Collection `<khu vực>_graph_edges_<graph_version>`: hình học và thuộc tính từng cạnh đường, nạp bằng `graph-edge-importer` từ file GeoJSONSeq do GraphHopper export. Dùng cho bản đồ `/map` và demo, không nằm trên đường xử lý chính.

## 3.4 Thứ tự và trùng lặp

- **Thứ tự theo tài xế được giữ**: cùng key vào cùng partition, và trong một consumer các bản ghi chia cho worker theo `hash(key)` nên cùng tài xế luôn do cùng một worker xử lý.
- **Thứ tự giữa các tài xế không được đảm bảo** và cũng không cần.
- **Trùng và muộn:** ở trace builder, điểm có `recorded_at` không lớn hơn điểm trước của cùng tài xế bị từ chối và đi vào `gps.dead-letter`. Ở traffic stage (Go), điểm trùng thời gian được bỏ qua lặng lẽ, điểm cũ hơn báo lỗi. Với Spark, watermark 30 giây cho phép các quan sát đến trễ giữa các tài xế và giữa các worker vẫn vào đúng cửa sổ event-time; muộn hơn 30 giây thì bị bỏ khỏi cửa sổ đó.
- **Xử lý lại sau sự cố (at-least-once):** có thể một số bản ghi được xử lý hai lần; Spark và ClickHouse chịu được vì kết quả được ghi đè theo khóa cửa sổ.
