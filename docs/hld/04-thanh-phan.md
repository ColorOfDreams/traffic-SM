# 4. Các thành phần

Mỗi mục gồm: vai trò, đầu vào/ra, cổng, cấu hình chính, và điều gì xảy ra khi thành phần đó hỏng.

## 4.1 gps-simulator (profile `sim`)

- **Vai trò:** thay thế file CSV bằng một "đội xe giả" chạy liên tục.
- **Mã nguồn:** `services/location-service/cmd/gps-simulator`, `internal/sim`.
- **Cách hoạt động:** mỗi tài xế là một *agent* có loại xe, tốc độ mong muốn, gia tốc. Agent xin tuyến từ GraphHopper (`router.go`), đi dọc tuyến, hết tuyến thì xin tuyến mới từ điểm vừa tới. Mỗi tick (mặc định 1 giây) `World.Tick` tạo một bản ghi GPS cho mỗi agent, thêm nhiễu, rồi `Sender` gom lô và gửi tới `INGEST_URL`.
- **Cổng điều khiển `:8090`:**

| Phương thức | Đường dẫn | Tác dụng |
|---|---|---|
| GET | `/health`, `/status` | Tình trạng và bộ đếm (`generated`, `sent`, `send_failures`, `backpressure`, `routes_ok`, `routes_failed`...). |
| POST | `/drivers` `{"count": N}` | Đổi số tài xế khi đang chạy. |
| GET/POST | `/scenario` | Xem hoặc đặt: `rush_hour`, `bike_ratio`, `drop_rate`, `duplicate_rate`, `late_rate`, `late_max_secs`. |
| GET/POST | `/incidents` | Xem hoặc tạo sự cố (`lat`, `lng`, `radius_m`, `duration_s`, `speed_factor`). |
| DELETE | `/incidents/{id}` | Gỡ sự cố. |

- **Cấu hình:** `SIM_DRIVERS` (50), `SIM_BBOX`, `SIM_TICK` (1s), `SIM_BIKE_RATIO`, `SIM_SEED`, `SIM_ROUTE_WORKERS` (8), `SIM_SENDER_WORKERS` (4), `SIM_BATCH_SIZE` (500).
- **Khi hỏng:** dừng sinh dữ liệu; phần còn lại vẫn chạy và tự xử lý nốt dữ liệu đã có trong Kafka. Nếu ingest chậm, bộ đếm `backpressure` và `send_failures` tăng.

## 4.2 Location Service (Go, `:8080`)

Một tiến trình chứa nhiều vai trò. Mã nguồn `services/location-service`.

| Vai trò | Mô tả |
|---|---|
| **Ingest API** `POST /v1/ingest` | Nhận một bản ghi hoặc mảng (tối đa 5.000 bản ghi, 8 MB). Trả `202 {accepted, rejected:[{index, error}]}`; `503` nếu ghi Kafka thất bại. |
| **Trace builder** | Consumer `gps.raw` → `gps.traces`. |
| **Map matcher** | Consumer `gps.traces` → `gps.matched`; gọi GraphHopper, thử lại tối đa `MATCH_MAX_ATTEMPTS` (3), chạy `GRAPHHOPPER_WORKERS` (4) worker. |
| **Traffic stage** | Consumer `gps.matched`, tính tắc nghẽn ngay trong RAM (cửa sổ 10 giây), phục vụ `GET /v1/traffic/states`. Đây là *đường nhanh nội bộ*, độc lập với Spark. |
| **Endpoint cũ** | `POST /locations` (alias `/v1/gps-events`) xử lý đồng bộ, không qua Kafka. `GET /v1/graph-edges`, `POST /v1/demo/congestion`, `GET /map` cho bản đồ demo. |
| **Dead-letter** | Gom mọi lỗi sang `gps.dead-letter`. |

- **Đảm bảo giao nhận:** at-least-once. Consumer chỉ đánh dấu offset sau khi cả lô được xử lý xong (`AutoCommitMarks`, `BlockRebalanceOnPoll`); commit định kỳ mỗi `KAFKA_COMMIT_INTERVAL` (1s).
- **Cấu hình chính:** `KAFKA_BROKERS`, tên topic và group, `TRACE_POINTS` (5), `TRACE_OVERLAP_POINTS` (2), `TRACE_MAX_DURATION` (30s), `TRAFFIC_WINDOW` (10s), `TRAFFIC_MIN_SAMPLES`, `TRAFFIC_MIN_DRIVERS` (đều 1), `TRAFFIC_FLUSH_INTERVAL` (1s), `GRAPH_VERSION`, `GRAPHHOPPER_URL`, `GRAPHHOPPER_GPS_ACCURACY` (10), `GRAPHHOPPER_TIMEOUT` (5s).
- **Khi hỏng:** dữ liệu chờ trong Kafka; khởi động lại thì đọc tiếp từ offset đã commit. Trạng thái trong RAM của traffic stage mất (nhưng lịch sử đã ở ClickHouse).
- **Điểm nghẽn:** map matching. Một bản sao xử lý được khoảng 3.000 sự kiện mỗi giây (xem file 06).

## 4.3 Apache Kafka (`:19092` từ máy chủ, `kafka:29092` trong mạng)

- Chế độ KRaft (không ZooKeeper), 1 node vừa là broker vừa là controller.
- `KAFKA_AUTO_CREATE_TOPICS_ENABLE=false`: topic chỉ tạo bởi `kafka-init`, tránh topic sinh ra do gõ nhầm tên.
- **Khi hỏng:** toàn bộ pipeline dừng nhận và xử lý; dữ liệu đã ghi vẫn còn trong volume `kafka-data`. Đây là điểm đơn lẻ (single point of failure) của bản chạy một máy; production cần ít nhất 3 broker và replication factor 3.

## 4.4 GraphHopper (`:8989`)

- Submodule `services/graphhopper` (bản fork), đọc `data/osm/source/vietnam-latest.osm.pbf`, cache đồ thị trong volume.
- Hai profile `car` và `motorcycle` với mô hình tốc độ riêng (`custom_model_files`).
- Bản fork thêm vào kết quả `/match`: `matched_points[]` gồm `traversal_key`, `max_speed_kmh`, `eligible_for_traffic`, `snapped_lat`, `snapped_lon`, `snap_distance_m`.
- Heap Java `-Xms1g -Xmx5g`. Lần đầu import mất nhiều thời gian và RAM; các lần sau đọc cache.
- **Khi hỏng:** map matcher thử lại 3 lần rồi đẩy trace sang dead-letter.

## 4.5 Tile38 (`:9851`)

Cơ sở dữ liệu không gian. Chứa cạnh đường để vẽ bản đồ và tra cứu; luồng chính không phụ thuộc vào nó.

## 4.6 Spark (profile `analytics` và `batch`)

| Dịch vụ | Vai trò | Ghi chú |
|---|---|---|
| `spark-master` (UI `:8082`) | Điều phối cụm standalone | Một instance. |
| `spark-worker` ×2 | Chạy executor | Mỗi worker 2 core, 2 GB. |
| `spark-stream` (UI `:4040`) | Chạy `congestion_stream.py` | Driver 768 MB, executor 1 GB, 2 core tổng. |
| `spark-baseline` | Chạy `baseline_batch.py` theo yêu cầu | Driver 768 MB, executor 768 MB. |

Chi tiết job: xem file 05 (mục 5.4 và 5.5). Khi một worker chết, job streaming vẫn chạy (đã thử: dừng một `spark-worker`, ClickHouse vẫn nhận dữ liệu, độ trễ khoảng 9 giây).

## 4.7 ClickHouse (`:8123`, tài khoản `traffic`/`traffic`)

Lưu `congestion_states` và `baseline_speed`; script tạo bảng ở `clickhouse/init.sql`. Spark ghi bằng HTTP `INSERT ... FORMAT JSONEachRow` theo lô 5.000 dòng.

## 4.8 Grafana (`:3000`, `admin`/`admin`, xem ẩn danh được)

Datasource ClickHouse và dashboard "Traffic - tổng quan tắc nghẽn" được provisioning từ thư mục `grafana/`. Dashboard có 7 panel: số đoạn đang `CONGESTED`, độ trễ pipeline, số mẫu GPS đã xử lý, tỉ lệ dùng baseline, số đoạn theo mức theo thời gian, top 15 đoạn tắc nhất, thông lượng.

## 4.9 Công cụ phụ

| Công cụ | Mục đích |
|---|---|
| `gps-replayer` (profile `replay`) | Đọc CSV, dời mốc thời gian về hiện tại, phát vào `gps.raw` (cờ `-speed`, `-loop`, `-rebase`, `-max-drivers`, `-max-rows`). |
| `tools/gps-fake-generator/generate.py` | Sinh CSV giả từ tuyến GraphHopper. |
| `graph-edge-importer` | Nạp cạnh đường GeoJSONSeq vào Tile38. |
| `gps-vegeta-targets` | Biến CSV thành request HTTP để đo tải bằng Vegeta. |
| Kafka UI (`:8081`) | Xem topic, message, consumer group. |
