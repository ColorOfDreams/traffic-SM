# Simulator Service

Service độc lập tạo GPS stateful tại Hà Nội và dùng Vegeta gửi batch CSV vào `location-service`. Đây là full-pipeline simulator; nó không ghi thẳng Kafka hoặc Tile38.

## Luồng

```text
POST /runs
→ gọi hai GraphHopper để tạo/cache round-trip car và motorcycle
→ tạo driver state trên các route thật
→ mỗi tick cập nhật vị trí/tốc độ/bearing/noise theo scenario
→ gps-simulator-targets sinh Vegeta JSON targets
→ Vegeta POST CSV đến location-service /locations
→ report JSON
```

Route hiện chỉ hỗ trợ Hà Nội, dùng sáu anchor, mặc định 12 route cho mỗi loại xe. Round-trip đặt `ch.disable=true` vì thuật toán round-trip không chạy với CH profile như route điểm-điểm.

## API

| Method | Path | Kết quả |
|---|---|---|
| `GET` | `/health` | `{"status":"ok"}` |
| `POST` | `/runs` | Tạo run, HTTP 202 |
| `GET` | `/runs/current` | Snapshot run hiện tại |
| `POST` | `/runs/current/stop` | Dừng run đang chạy |
| `POST` | `/replays` | Replay hai file GPS thật theo nhịp 1x |
| `GET` | `/replays/current` | Trạng thái và bộ đếm replay |
| `POST` | `/replays/current/stop` | Dừng replay đang chạy |

Replay đọc cả `fake_gps.csv` và `fake_gps_part_2.csv`, tự xử lý part 2 không có header,
loại quan sát trùng giữa hai file và dịch timeline đã chọn về hiện tại. Các trường GPS/nghiệp vụ
được giữ nguyên; chỉ thời gian và namespace `driver_id` thay đổi. Ví dụ:

```json
{
  "source_start": "2026-07-23T08:28:00+07:00",
  "duration_seconds": 300
}
```

`duration_seconds` từ 15 đến 300. Replay và performance run không được chạy đồng thời.

Input chính xác của `POST /runs`:

```json
{
  "city": "hanoi",
  "driver_count": 1000,
  "duration_seconds": 300,
  "requests_per_minute": 12,
  "bike_percent": 70,
  "scenario": "realistic",
  "seed": 42
}
```

JSON decoder từ chối field lạ. `traffic_refresh_ms` và `auto_pan` là cấu hình trình duyệt, tuyệt đối không gửi vào API này.

Giá trị hợp lệ:

- `driver_count`: `1000`, `5000`, `10000`, `20000`, `40000`.
- `duration_seconds`: số nguyên từ `15` đến `300`; `300` tương đương 5 phút thời gian thực.
- `requests_per_minute`: `12`, `30`, `60`.
- `bike_percent`: `0..100`.
- `scenario`: `normal`, `rush_hour`, `stop_go`, `realistic`.
- `city`: `hanoi`, `hochiminh` hoặc `all`. Với `all`, `driver_count` là số tài xế mỗi thành phố và tổng tải gấp đôi.

Run đi qua các phase `preparing_routes → running_load → completed`; trạng thái có thể là `running`, `completed`, `failed`, `stopped`. Chỉ một run được hoạt động tại một thời điểm. State nằm trong RAM và mất khi restart container.

Số GPS dự kiến:

```text
expected_points = driver_count × requests_per_minute × duration_seconds / 60
```

`realistic` vẫn deterministic theo `seed`, nhưng mỗi driver có cruise factor riêng, các lần dừng ngắn không đồng bộ, GPS position/bearing noise và speed accuracy biến thiên. Route là đường thật do GraphHopper tạo; chế độ này không dùng LLM để sáng tạo tọa độ.

`rush_hour` ưu tiên driver quanh các nút giao, cầu và trục thường đông của từng thành phố nhưng vẫn giữ lưu lượng trên tuyến thường. Mỗi anchor có một mức cường độ riêng để kết quả có đủ FREE, MODERATE, SLOW và CONGESTED; hotspot nặng có stop-and-go. Seed vẫn quyết định kết quả để demo có thể lặp lại.

Để dùng dữ liệu nguồn thật, gọi `/replays` hoặc mở trang Congestion. Replay giữ nguyên GPS/nghiệp vụ nguồn, chỉ dịch timeline về hiện tại và namespace lại `driver_id`.

## Thời gian congestion khi demo

Runtime mặc định vẫn là production `5m/5m`. Compose cho phép override mà không sửa file:

```powershell
$env:CONGESTION_WINDOW='1m'
$env:CONGESTION_UPDATE_INTERVAL='1m'
docker compose up -d --force-recreate location-service
```

Sau demo, xóa hai biến môi trường hoặc đặt lại `5m` trước khi recreate service. Override chỉ thay lịch lookback/tính; không thay ngưỡng 5 driver, công thức, car/bike hoặc fallback.

## Cấu hình

| Biến | Mặc định |
|---|---|
| `PORT` | `8090` |
| `TARGET_URL` | `http://location-service:8080/locations` |
| `GRAPHHOPPER_URLS` | Hai GraphHopper replica |
| `GRAPHHOPPER_TIMEOUT` | `15s` |
| `ROUTES_PER_VEHICLE` | `12` |
| `RESULT_DIR` | `/tmp` |

## Test

```powershell
go test ./internal/routes ./internal/simulation ./cmd/gps-simulator-targets ./cmd/simulator-service
```

Chạy service trong Compose performance để location-service dùng collection test:

```powershell
docker compose -f docker-compose.yml -f docker-compose.perf.yml up -d --build simulator-service
```
