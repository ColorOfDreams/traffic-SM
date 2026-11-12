# Traffic System

Phân tích dữ liệu GPS tài xế xác định thông tin độ tắc nghẽn. Dữ liệu GPS hiện được mô phỏng bằng file CSV, phát lại vào Kafka như một luồng thời gian thực.

- **Location Service:** sử dụng ngôn ngữ go và framework gin.
- **GraphHopper:** sử dụng trực tiếp mã nguồn mở và có thể set up sau.
- **Tile38:** cơ sở dữ liệu không gian phục vụ dữ liệu vị trí thời gian thực.
- **Kafka:** bus dữ liệu giữa các bước xử lý (kèm **Kafka UI** để quan sát topic).
- **GPS Simulator:** server mô phỏng tài xế đi trên đường thật, điều khiển bằng API (profile `sim`).
- **GPS Replayer:** công cụ phát lại CSV vào Kafka (profile `replay`).
- **Spark + ClickHouse + Grafana:** xử lý stream/batch, lưu lịch sử và dashboard (profile `analytics`).

## Kiến trúc hiện tại

Ba service chạy trong cùng một Docker network:

| Service | Địa chỉ nội bộ |
|---|---|
| Location Service | `location-service:8080` |
| GraphHopper | `graphhopper:8989` |
| Tile38 | `tile38:9851` |
| Kafka | `kafka:29092` (từ máy host: `localhost:19092`) |
| Kafka UI | `kafka-ui:8080` (từ máy host: `http://localhost:8081`) |

Location Service có thể kết nối tới GraphHopper và Tile38 thông qua service name của Docker Compose, không sử dụng IP container cố định.

## Định hướng cấu trúc code

Phần Location Service viết lại sử dụng **Feature-first Pipeline với Matching Strategy**. Pipeline dùng một output map matching chung để có thể bắt đầu với GraphHopper và thay hoặc so sánh với phương pháp Tile38 xử lý từng GPS trong tương lai.

Xem cấu trúc package, luồng dữ liệu Kafka và các pattern tại [docs/traffic_structure.md](docs/traffic_structure.md).

Tài liệu thiết kế hệ thống (HLD, luồng dữ liệu, thành phần, thuật toán, vận hành, hỏi đáp) nằm trong [docs/hld/](docs/hld/README.md); báo cáo bài tập lớn ở `docs/Báo cáo BTL Big Data - Traffic.docx`.

## Yêu cầu

Máy phát triển cần có:

- Docker Desktop
- Docker Compose
- Git

Không bắt buộc cài Go, Java hoặc Maven trực tiếp trên máy. Các công cụ build đã được đóng gói trong Docker image.

## Clone dự án

Clone repository và tải GraphHopper submodule (thư mục `services/graphhopper` sẽ trống nếu thiếu bước này):

```bash
git clone --recurse-submodules <repository-url>
```

Nếu đã clone repository nhưng chưa có source GraphHopper:

```bash
git submodule update --init --recursive
```

## Chuẩn bị dữ liệu OpenStreetMap

Thư mục `data/` nằm trong `.gitignore` nên mỗi máy phải tự chuẩn bị. Tải bản trích xuất Việt Nam (khoảng 320 MB) và đặt tại:

```bash
mkdir -p data/osm/source
curl -L -o data/osm/source/vietnam-latest.osm.pbf https://download.geofabrik.de/asia/vietnam-latest.osm.pbf
```

Lần chạy đầu GraphHopper import đồ thị mất vài phút; kết quả được giữ trong Docker volume.

## Khởi động hệ thống

Build và khởi động hệ thống:

```bash
docker compose up --build -d
```

Kiểm tra trạng thái:

```bash
docker compose ps
```

Kết quả mong muốn là kafka, tile38, graphhopper và location-service đều `healthy` (`kafka-init` thoát với mã 0 sau khi tạo topic).

## Nạp cạnh đường vào Tile38 (để bản đồ `/map` hiện đường)

Làm một lần sau khi GraphHopper đã import xong. Vùng xuất được định nghĩa bằng file biên GeoJSON trong `data/graph-areas/` (file `hochiminh-boundary.geojson` tạo ra area `hochiminh`).

```bash
# 1. Xuất cạnh đường chính trong vùng ra GeoJSONSeq
docker compose run --rm --no-deps \
  -v "$PWD/data/graph-areas:/data/areas:ro" -v "$PWD/data/graph-edges:/data/edges" \
  graphhopper java -jar /app/graphhopper-web.jar export-edges /app/config/config.yml \
  --areas-dir /data/areas --output-dir /data/edges \
  --graph-version vietnam-20260730-motorcycle-v1 --limit 0

# 2. Nạp vào Tile38 (tên collection phải nằm trong GPS_EDGE_COLLECTIONS)
docker run --rm --network traffic-system_traffic-network \
  -v "$PWD/services/location-service:/src:ro" -v "$PWD/data/graph-edges:/edges:ro" -w /src \
  golang:1.26-alpine go run ./cmd/graph-edge-importer \
  -input /edges/hochiminh-graph-edges-vietnam-20260730-motorcycle-v1.geojsonseq \
  -graph-version vietnam-20260730-motorcycle-v1 -tile38-address tile38:9851 \
  -collection hochiminh_graph_edges_vietnam_20260730_motorcycle_v1 -dry-run=false
```

Lệnh viết cho bash (Git Bash trên Windows cần thêm `MSYS_NO_PATHCONV=1` phía trước). Trong PowerShell, đổi `$PWD` thành `${PWD}` và dấu `\` cuối dòng thành dấu backtick.

## Dữ liệu GPS giả lập và phát lại vào Kafka

Sinh file CSV (cần GraphHopper đang chạy; chỉ dùng thư viện chuẩn của Python). Tuyến đi lấy từ đường thật ở TP.HCM, có vài vùng tắc nghẽn mô phỏng:

```bash
python tools/gps-fake-generator/generate.py --drivers 30 --minutes 15
# -> data/gps-fake/fake_gps.csv
```

Phát lại vào topic `gps.raw`. `--speed 1` là thời gian thực; timestamp được dời để dòng đầu tiên rơi vào thời điểm hiện tại:

```bash
docker compose --profile replay run --rm gps-replayer --speed 1 --max-drivers 30
```

Tùy chọn: `--loop` (phát lặp), `--max-rows N`, `--rebase=false` (giữ nguyên timestamp), `--speed` lớn hơn 1 (thử tải; timestamp sẽ đi trước giờ thực). Dừng bằng Ctrl+C trong chính terminal đó. Đừng dừng bằng `timeout` ngoài host: container có thể vẫn chạy ngầm, hai luồng phát chồng nhau sẽ bị từ chối vì timestamp lùi (vào `gps.dead-letter`).

Xem kết quả ở:

- Kafka UI `http://localhost:8081`: các topic `gps.raw` → `gps.traces` → `gps.matched`, và `gps.dead-letter` cho message hỏng.
- Trạng thái tắc nghẽn mới nhất: `http://localhost:8080/v1/traffic/states` (lọc bằng `?level=CONGESTED`).

## Server mô phỏng tài xế (nguồn dữ liệu chính)

`gps-simulator` là một server chạy liên tục: mỗi tài xế là một agent đi trên đường thật (tuyến lấy từ GraphHopper), gửi vị trí 1 lần/giây tới cổng ingest `POST /v1/ingest` của Location Service. Cổng này kiểm tra bản ghi rồi ghi vào Kafka `gps.raw` và trả `202`; luồng giống thật: *điện thoại → API → Kafka*.

```bash
docker compose --profile sim up -d gps-simulator     # mặc định 50 tài xế
curl localhost:8090/status                            # đếm sự kiện, lỗi, sự cố đang chạy
```

Điều khiển khi đang chạy (API tại `:8090`):

```bash
curl -X POST localhost:8090/drivers  -d '{"count": 1000}'          # đổi số tài xế
curl -X POST localhost:8090/scenario -d '{"rush_hour": true}'      # bật 3 vùng tắc cố định
curl -X POST localhost:8090/scenario -d '{"drop_rate":0.05,"duplicate_rate":0.02,"late_rate":0.05}'  # lỗi dữ liệu
curl -X POST localhost:8090/incidents -d '{"lat":10.7769,"lng":106.7009,"radius_m":600,"duration_s":300,"speed_factor":0.08}'
curl -X DELETE localhost:8090/incidents/inc-1
```

`speed_factor` là tỉ lệ tốc độ còn lại ở tâm vùng (0.08 = còn 8%). Các tùy chọn `drop_rate`, `duplicate_rate`, `late_rate` tạo mất, trùng và đến muộn sai thứ tự để kiểm tra khả năng chịu dữ liệu bẩn. Các tham số tĩnh: `SIM_DRIVERS`, `SIM_BBOX`, `SIM_TICK`, `SIM_SEED` (xem `docker-compose.yml`).

Hai cách cũ vẫn dùng được: `gps-replayer` (phát lại CSV) và `POST /locations` (xử lý đồng bộ, không qua Kafka).

## Phân tích với Spark, ClickHouse và Grafana

Bật cụm phân tích (cần khoảng 4 GB RAM thêm):

```bash
docker compose --profile analytics up -d      # clickhouse, spark-master, 2 spark-worker, spark-stream, grafana
```

| Thành phần | Địa chỉ |
|---|---|
| Grafana (tài khoản `admin`/`admin`, xem ẩn danh được) | `http://localhost:3000` |
| Spark master UI | `http://localhost:8082` |
| Spark streaming job UI | `http://localhost:4040` |
| ClickHouse HTTP (`traffic`/`traffic`) | `http://localhost:8123` |

Luồng xử lý:

1. **Spark Structured Streaming** (`spark/jobs/congestion_stream.py`) đọc `gps.matched`, gom theo cửa sổ event-time 10 giây (watermark 30 giây) cho từng đoạn đường và loại xe, tính tốc độ trung vị, so với tốc độ chuẩn rồi ghi:
   - ClickHouse `traffic.congestion_states` (lịch sử, truy vấn nhanh),
   - Kafka `traffic.congestion` (cho consumer khác),
   - data lake Parquet `/lake/matched` (chia theo ngày/giờ, volume Docker `lake`).
2. **Spark batch** (`spark/jobs/baseline_batch.py`) đọc data lake, tính tốc độ free-flow (phân vị 85) theo đoạn đường × giờ trong tuần, ghi Parquet `/lake/baseline/run=<epoch>` và ClickHouse `traffic.baseline_speed`. Job streaming tự đọc bản mới nhất ở mỗi micro-batch, nên không cần khởi động lại:

   ```bash
   docker compose --profile analytics --profile batch run --rm spark-baseline
   # job cần dữ liệu đủ lâu; đặt BASELINE_MIN_SAMPLES nhỏ hơn (mặc định 20) khi thử:
   docker compose --profile analytics --profile batch run --rm -e BASELINE_MIN_SAMPLES=5 spark-baseline
   ```

   Khi chưa có baseline, tốc độ chuẩn là tốc độ tối đa của đường theo GraphHopper (`reference_source = graphhopper_max_speed`); có baseline thì cột này là `batch_baseline`.
3. **Grafana** có sẵn dashboard "Traffic - tổng quan tắc nghẽn" (số đoạn đường theo mức, top đoạn tắc nhất, độ trễ pipeline, thông lượng).

Truy vấn mẫu:

```bash
docker exec traffic-system-clickhouse-1 clickhouse-client --user traffic --password traffic -q \
  "SELECT level, count() FROM traffic.congestion_states FINAL WHERE window_start > now() - INTERVAL 1 MINUTE GROUP BY level"
```

Kịch bản demo gợi ý: chạy simulator vài phút ở trạng thái bình thường → chạy `spark-baseline` → bật `rush_hour` hoặc tạo `incident` → quan sát số đoạn `CONGESTED` tăng trên Grafana.

### Kết quả đo thử (máy phát triển, 12 CPU / 16 GB, 1 broker, 1 location-service)

| Tài xế | Sự kiện/giây vào | Lag `gps.traces` | Độ trễ end-to-end tới ClickHouse |
|---|---|---|---|
| 300 | 299 | 0 | khoảng 10 giây |
| 1.000 | 999 | vài trăm | khoảng 11 giây |
| 3.000 | 3.097 | 56.881 và tăng | 57 giây |

Ở 3.000 tài xế, bước map matching (Location Service gọi GraphHopper) là điểm nghẽn; hạ về 300 tài xế thì backlog xả hết sau khoảng 110 giây. Hướng mở rộng: nhiều bản sao Location Service chung consumer group (topic có 8 partition) và nhiều bản GraphHopper. Chịu lỗi: dừng một `spark-worker` thì job streaming vẫn chạy, ClickHouse tiếp tục nhận dữ liệu (trễ khoảng 9 giây).

## Các endpoint kiểm tra

| Service | Endpoint |
|---|---|
| Location Service | `http://localhost:8080/health` |
| GraphHopper | `http://localhost:8989/health` |
| Tile38 | `http://localhost:9851/ping` |
| Kafka UI | `http://localhost:8081` |
| GPS Simulator | `http://localhost:8090/status` |
| Bản đồ | `http://localhost:8080/map` |
| Trạng thái tắc nghẽn | `http://localhost:8080/v1/traffic/states` |

Có thể kiểm tra bằng PowerShell:

```powershell
Invoke-RestMethod http://localhost:8080/health
Invoke-RestMethod http://localhost:8989/health
Invoke-RestMethod http://localhost:9851/ping
```

## Kiểm tra kết nối nội bộ

Location Service gọi GraphHopper:

```bash
docker compose exec location-service wget -qO- http://graphhopper:8989/health
```

Location Service gọi Tile38:

```bash
docker compose exec location-service wget -qO- http://tile38:9851/ping
```

## Dừng hệ thống

Dừng và xóa các container:

```bash
docker compose down
```

Dừng hệ thống và xóa cả dữ liệu Tile38 cùng GraphHopper cache:

```bash
docker compose down -v
```

Lưu ý: `docker compose down -v` sẽ xóa các named volume và khiến GraphHopper phải import lại dữ liệu OSM trong lần chạy tiếp theo.

## Trạng thái hiện tại

- [x] GraphHopper được build từ source bằng Maven và Java 25.
- [x] Tile38 sử dụng image phiên bản cố định `1.38.0`.
- [x] Location Service được build bằng Go 1.26 và Gin.
- [x] Các service chạy trong cùng Docker network, health check hoạt động.
- [x] Pipeline Kafka: `gps.raw` → trace builder → `gps.traces` → map matcher (GraphHopper) → `gps.matched` → tính tắc nghẽn; message lỗi vào `gps.dead-letter`.
- [x] Server mô phỏng tài xế (agent trên đường thật) gửi qua cổng ingest vào Kafka, có API điều khiển, sự cố và lỗi dữ liệu.
- [x] Spark Structured Streaming + Spark batch (baseline theo giờ trong tuần) + ClickHouse + data lake Parquet + Grafana.
- [x] Replayer phát lại CSV vào Kafka; công cụ sinh CSV giả lập từ đường thật.
- [x] Kafka UI để quan sát topic.
- [x] Lịch sử tắc nghẽn được lưu ở ClickHouse và data lake.
- [ ] Trạng thái trong Location Service (`/v1/traffic/states`) vẫn chỉ nằm trong RAM; chưa tô màu đường trên `/map` theo dữ liệu Spark.
- [ ] Map matching là điểm nghẽn khi tải cao (xem bảng đo thử); chưa tách thành nhiều bản sao.
