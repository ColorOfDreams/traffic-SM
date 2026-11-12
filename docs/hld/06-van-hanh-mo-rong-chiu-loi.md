# 6. Vận hành, mở rộng và chịu lỗi

## 6.1 Chạy hệ thống

```bash
# Lần đầu: kéo mã GraphHopper, có dữ liệu OSM trong data/osm/source/
git submodule update --init
docker compose up -d --build                # kafka, tile38, graphhopper, location-service

# Nạp cạnh đường vào Tile38 (một lần cho mỗi phiên bản đồ thị): xem README mục "Graph edges"

docker compose --profile sim up -d gps-simulator
docker compose --profile analytics up -d    # clickhouse, spark-*, grafana (cần ~4 GB RAM thêm)

# Tính baseline sau khi đã có dữ liệu trong lake
docker compose --profile analytics --profile batch run --rm spark-baseline
```

| Giao diện | Địa chỉ |
|---|---|
| Grafana | http://localhost:3000 |
| Spark master / job streaming | http://localhost:8082 / http://localhost:4040 |
| Kafka UI | http://localhost:8081 |
| Simulator | http://localhost:8090/status |
| Location Service | http://localhost:8080 (`/health`, `/map`, `/v1/traffic/states`) |
| ClickHouse | http://localhost:8123 |

## 6.2 Kịch bản demo gợi ý

1. Chạy simulator với 50 đến 300 tài xế vài phút ở trạng thái bình thường.
2. Chạy `spark-baseline` để học tốc độ chuẩn (đặt `BASELINE_MIN_SAMPLES=5` nếu dữ liệu còn ít).
3. Bật giờ cao điểm: `curl -X POST localhost:8090/scenario -d '{"rush_hour": true}'`.
4. Hoặc tạo sự cố: `curl -X POST localhost:8090/incidents -d '{"lat":10.7769,"lng":106.7009,"radius_m":600,"duration_s":300,"speed_factor":0.08}'`.
5. Mở Grafana, quan sát số đoạn `CONGESTED` tăng và top 15 đoạn tắc nhất.
6. Thử chịu lỗi: `curl -X POST localhost:8090/scenario -d '{"drop_rate":0.05,"duplicate_rate":0.02,"late_rate":0.05}'`, hoặc `docker stop` một `spark-worker`.

## 6.3 Số đo thực nghiệm

Máy phát triển: 12 CPU, 16 GB RAM, 1 broker Kafka, 1 bản Location Service, 4 worker map matching.

| Tài xế | Sự kiện vào mỗi giây | Lag `gps.traces` | Độ trễ end-to-end tới ClickHouse |
|---|---|---|---|
| 300 | 299 | 0 | khoảng 10 giây |
| 1.000 | 999 | vài trăm | khoảng 11 giây |
| 3.000 | 3.097 | 56.881 và tăng | 57 giây |

![Kết quả đo tải](../images/load.png)

Kết luận: tới khoảng 1.000 tài xế hệ thống bám sát thời gian thực. Ở 3.000 tài xế, tốc độ vào vượt khả năng xử lý của bước map matching nên backlog tăng dần trong Kafka (không mất dữ liệu). Khi hạ về 300 tài xế, backlog được xả hết sau khoảng 110 giây.

## 6.4 Điểm nghẽn và cách mở rộng

| Tầng | Giới hạn hiện tại | Cách mở rộng |
|---|---|---|
| Ingest | Một tiến trình Go; rất nhẹ (chỉ kiểm tra và ghi Kafka). | Thêm bản sao sau bộ cân bằng tải; không có trạng thái nên dễ nhân bản. |
| Trace builder | Buffer theo tài xế nằm trong RAM của tiến trình. | Nhân bản qua consumer group: Kafka chia partition, cùng tài xế luôn về cùng một bản sao nên buffer vẫn đúng. |
| **Map matcher** | **Điểm nghẽn chính** (gọi GraphHopper, ~3.000 sự kiện/giây trên một bản sao). | (1) tăng `GRAPHHOPPER_WORKERS`; (2) nhiều bản Location Service chung một consumer group (tối đa 8 vì topic có 8 partition; muốn nhiều hơn phải tăng partition); (3) nhiều bản GraphHopper sau cân bằng tải; (4) tăng trace dài hơn để ít lời gọi hơn. |
| Kafka | 1 broker, replication 1. | 3 broker, replication 3, `min.insync.replicas=2`, tăng số partition. |
| Spark | 2 worker × 2 core. | Thêm worker, tăng `spark.sql.shuffle.partitions`; Spark đọc song song theo partition Kafka. |
| ClickHouse | 1 node. | Cụm có shard và replica; bảng `Distributed`. |
| Data lake | File Parquet nhỏ mỗi 30 giây. | Bước compaction định kỳ; lưu lên object storage (S3, MinIO). |

Quy tắc chung: stage nào có trạng thái theo tài xế thì phải giữ khóa phân vùng `driver_id`; stage nào có trạng thái theo đoạn đường (Spark) thì Spark tự `shuffle` theo khóa nhóm.

Đánh đổi khi chỉnh các tham số chính:

| Tham số | Tăng thì | Giảm thì |
|---|---|---|
| `TRACE_POINTS` | Ít lời gọi GraphHopper, khớp tốt hơn nhưng độ trễ cao hơn (phải chờ đủ điểm). | Độ trễ thấp nhưng nhiều lời gọi, khớp kém chắc chắn. |
| `TRACE_OVERLAP_POINTS` | Khớp liền mạch hơn, tốn thêm tính toán. | Có thể đứt ngữ cảnh giữa hai trace. |
| Cửa sổ (10 s) | Ổn định, ít nhiễu nhưng phản ứng chậm. | Nhạy hơn nhưng ít mẫu mỗi cửa sổ nên kết quả dao động. |
| Watermark (30 s) | Chịu được dữ liệu trễ hơn, tốn RAM, chốt chậm. | Chốt nhanh, bỏ nhiều dữ liệu trễ. |
| `BASELINE_MIN_SAMPLES` (20) | Baseline đáng tin hơn nhưng phủ ít đoạn hơn. | Phủ nhiều đoạn nhưng nhiễu hơn. |
| Ngưỡng 0,8 và 0,5 | Đổi độ nhạy của `SLOW` và `CONGESTED`. | |

## 6.5 Chịu lỗi và đảm bảo dữ liệu

| Sự cố | Điều gì xảy ra | Phục hồi |
|---|---|---|
| Location Service khởi động lại | Dừng nhận; dữ liệu đã ghi nằm trong Kafka; buffer trace trong RAM mất. | Đọc tiếp từ offset đã commit. Điểm bị mất buffer chỉ làm trace đầu tiên sau đó ngắn hơn. |
| GraphHopper chậm hoặc chết | Map matcher thử lại tối đa 3 lần cho mỗi trace; hết lần thì ghi dead-letter và đi tiếp. Lag `gps.traces` tăng. | GraphHopper sống lại, backlog được xả. Bản ghi dead-letter có thể phát lại. |
| Một spark-worker chết | Job streaming vẫn chạy (đã kiểm chứng), độ trễ tăng nhẹ (khoảng 9 giây). | Khởi động lại worker; Spark cấp lại executor. |
| spark-stream chết | Dừng cập nhật ClickHouse. | Khởi động lại, Spark đọc checkpoint và tiếp tục từ offset đã lưu. |
| Dữ liệu trùng, muộn, mất | Trùng và muộn bị chặn ở trace builder và traffic stage; trễ nhỏ được watermark hấp thụ; mất chỉ làm ít mẫu hơn (độ tin cậy giảm). | Không cần can thiệp. |
| Spark ghi lại cùng cửa sổ | Có thể có nhiều dòng cho cùng khóa trong ClickHouse. | `ReplacingMergeTree` giữ bản mới nhất; đọc bằng `FINAL`. |

**Mức đảm bảo:** *at-least-once* từ Kafka đến các stage Go và đến Spark. Kết quả cuối cùng *hiệu lực như exactly-once* nhờ ghi đè theo khóa cửa sổ (idempotent sink).

## 6.6 Quan sát hệ thống

| Cần biết | Xem ở đâu |
|---|---|
| Simulator đã gửi/lỗi bao nhiêu | `GET :8090/status` |
| Lag từng consumer group | Kafka UI, mục Consumers |
| Bản ghi lỗi và lý do | Kafka UI, topic `gps.dead-letter` |
| Job Spark có chạy, batch mất bao lâu | Spark UI `:4040`, tab Structured Streaming |
| Độ trễ pipeline, thông lượng, mức tắc nghẽn | Dashboard Grafana |
| Truy vấn tự do | `docker exec traffic-system-clickhouse-1 clickhouse-client --user traffic --password traffic -q "..."` |

## 6.7 Bảo mật (hiện tại)

Đây là môi trường học tập nên chưa bật các lớp sau, cần thêm khi đưa vào thực tế: xác thực thiết bị khi gọi `/v1/ingest`, giới hạn tốc độ gọi, TLS, mật khẩu mạnh cho ClickHouse và Grafana, mã hóa hoặc ẩn danh `driver_id` (vị trí là dữ liệu cá nhân). Các container Go và GraphHopper đã chạy với `cap_drop: ALL` và `no-new-privileges`; Location Service để hệ thống file chỉ đọc.

## 6.8 Hạn chế đã biết

- Map matching là điểm nghẽn khi tải cao (mục 6.4).
- Trạng thái ở `/v1/traffic/states` nằm trong RAM; chưa tô màu đường trên `/map` theo dữ liệu Spark.
- Baseline hiện học từ vài giờ dữ liệu mô phỏng nên chỉ phủ một vài giờ trong tuần.
- File Parquet nhỏ, chưa có compaction.
- Kafka một broker, ClickHouse một node.
- Replayer ở chế độ `--loop` làm vị trí tài xế nhảy mỗi vòng; trace chứa điểm nhảy sẽ không khớp và vào dead-letter.
