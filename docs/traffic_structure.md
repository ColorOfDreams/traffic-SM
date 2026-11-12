# Kiến trúc hệ thống

Hệ thống theo kiến trúc lambda: mọi sự kiện đi qua Kafka; đường nhanh (speed layer) tính tắc nghẽn bằng Spark Structured Streaming, đường chậm (batch layer) đọc data lake để tính tốc độ chuẩn rồi đưa ngược lại cho đường nhanh.

```
gps-simulator ──POST /v1/ingest──▶ Location Service ──▶ gps.raw ──▶ trace builder ──▶ gps.traces ──▶ map matcher (GraphHopper) ──▶ gps.matched
                                                                                                                                      │
              ┌───────────────────────────────────────────────────────────────────────────────────────────────────────────────────────┤
              ▼                                                                                                                       ▼
   Spark Structured Streaming (window 10s, watermark 30s)                                                                  Go traffic stage (đường nhanh, RAM)
     ├─▶ ClickHouse traffic.congestion_states ──▶ Grafana                                                                      └─▶ GET /v1/traffic/states
     ├─▶ Kafka traffic.congestion
     └─▶ Data lake /lake/matched (Parquet, theo ngày/giờ) ──▶ Spark batch (p85 theo đoạn × giờ trong tuần)
                                                                   ├─▶ /lake/baseline/run=<epoch> ──▶ (streaming đọc ở mỗi micro-batch)
                                                                   └─▶ ClickHouse traffic.baseline_speed
```

Phần dưới mô tả chi tiết Location Service (các bước từ ingest tới `gps.matched`).

# Cấu trúc Location Service

## Luồng dữ liệu

```
fake_gps.csv ──gps-replayer──▶ gps.raw ──▶ trace builder ──▶ gps.traces ──▶ map matcher ──▶ gps.matched ──▶ traffic ──▶ StateStore ──▶ GET /v1/traffic/states
                                  │              │                               │                              │
                                  └──────────────┴────── lỗi ────────────────────┴──────────────────────────────┘
                                                          ▼
                                                   gps.dead-letter
```

Ngoài Kafka, `POST /locations` (alias `POST /v1/gps-events`) chạy cùng các bước đó đồng bộ trong một request, dùng buffer và processor riêng.

| Bước | Consumer group | Đọc | Ghi | Ghi chú |
|---|---|---|---|---|
| Trace builder | `location-trace-builder-v1` | `gps.raw` | `gps.traces` | Chuẩn hóa và kiểm tra sự kiện, gom `TRACE_POINTS` điểm mỗi trace, giữ `TRACE_OVERLAP_POINTS` điểm chồng. |
| Map matcher | `location-map-matching-v2` | `gps.traces` | `gps.matched` | Gọi GraphHopper, thử lại tối đa `MATCH_MAX_ATTEMPTS`, bỏ các điểm overlap đã tính ở trace trước. |
| Traffic | `location-traffic-v1` | `gps.matched` | (RAM) | Cửa sổ `TRAFFIC_WINDOW`, so với tốc độ tham chiếu, đóng cửa sổ mỗi `TRAFFIC_FLUSH_INTERVAL`. |

Key của mọi message là `driver_id`, nên thứ tự theo tài xế được giữ trên từng partition. Trong một consumer, record được chia cho `GRAPHHOPPER_WORKERS` worker theo hash của key để chạy song song mà vẫn đúng thứ tự. Offset chỉ được đánh dấu commit sau khi cả batch xử lý xong (at-least-once).

## Package (`services/location-service/internal`)

| Package | Vai trò |
|---|---|
| `gps` | Kiểm tra và chuẩn hóa một bản ghi GPS (`CanonicalEvent`). |
| `trace` | Buffer gom điểm theo tài xế thành `Trace`; `CarriedPoints` là số điểm đầu đã thuộc trace trước. |
| `matching` | Giao diện `Strategy` (map matching) và `MatchedObservation`. `graphhopper/` là cài đặt hiện tại; Tile38 có thể thay thế sau này. |
| `traffic` | Trạng thái tài xế, cửa sổ tốc độ, tính điểm và mức tắc nghẽn. |
| `pipeline` | Điều phối đồng bộ cho đường HTTP. |
| `stream` | Kafka: consumer/producer, ba stage, dead-letter, kho trạng thái. |
| `httpapi`, `mapview`, `tile38` | HTTP ingest (`/locations` đồng bộ, `/v1/ingest` vào Kafka), bản đồ và demo, client Tile38. |
| `sim` | Simulator: agent, mô hình tốc độ, vùng chậm/sự cố, lỗi dữ liệu, API điều khiển. |

Lệnh trong `cmd/`: `gps-simulator` (server mô phỏng), `gps-replayer` (CSV → Kafka), `graph-edge-importer` (GeoJSONSeq → Tile38), `gps-vegeta-targets` (tải HTTP), `matching-demo`.

## Hạn chế hiện tại

- Trạng thái của stage Go chỉ nằm trong RAM; lịch sử nằm ở ClickHouse và data lake do Spark ghi.
- Map matching (Location Service gọi GraphHopper) là điểm nghẽn ở khoảng 3.000 sự kiện/giây trên một bản sao.
- Spark ghi file Parquet nhỏ mỗi 30 giây; chưa có bước gộp file (compaction).
- Mỗi stage chạy trong cùng một tiến trình; chưa tách thành các service riêng để scale độc lập.
- Replayer ở chế độ lặp (`--loop`) làm vị trí tài xế nhảy một lần mỗi vòng; trace chứa điểm nhảy sẽ không match và vào dead-letter.
