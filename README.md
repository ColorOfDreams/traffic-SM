# Traffic System

Hệ thống nhận GPS của tài xế, map matching lên graph đường và tính trạng thái giao thông theo từng chiều (`traversal_key`). Hệ thống hỗ trợ `car` và `bike`; kết quả được tính riêng theo loại xe rồi hợp nhất để hiển thị giống một traffic overlay duy nhất.

## Kiến trúc

```text
GPS CSV
→ POST /locations
→ chuẩn hóa và kiểm tra dữ liệu
→ Kafka gps.raw.v2
→ GraphHopper map matching (car hoặc motorcycle profile)
→ Kafka gps.matched.v2
→ congestion event-time: accumulator 5 phút, grace 90 giây, final-only
→ car và bike tính độc lập; mỗi loại cần ít nhất 5 tài xế
→ cập nhật field của graph edge trong Tile38
→ Traffic API
→ UI MapLibre + PMTiles
```

Runtime hiện tại đã dùng cửa sổ và nhịp tính 5 phút. Car/bike có measurement và fallback riêng; mỗi loại publish khi có ít nhất 5 tài xế, không cần chờ loại còn lại.

Các thành phần chính:

| Thành phần | Vai trò | Địa chỉ local |
|---|---|---|
| `location-service` | Nhận GPS, worker map matching, congestion và API UI | `localhost:8080` |
| `graphhopper-1` | Map matching/routing replica 1 | `localhost:8989` |
| `graphhopper-2` | Map matching/routing replica 2 | `localhost:8990` |
| `tile38` | Lưu geometry graph và field traffic | `localhost:9851` |
| `kafka` | Chuyển `gps.raw.v2` và `gps.matched.v2` | `localhost:19092` |
| `simulator-service` | Sinh hành trình Hà Nội và bắn tải full pipeline | `localhost:8090` |
| `ui` | Bản đồ, debug E2E và performance | `localhost:5173` khi chạy Vite |

Đọc thêm:

- [Kiến trúc và luồng dữ liệu](docs/architecture.md)
- [Map matching](docs/map-matching.md)
- [Công thức congestion](docs/congestion.md)
- [Kiểm thử và performance](docs/testing.md)
- [Location Service](services/location-service/README.md)
- [Simulator Service](services/simulator-service/README.md)
- [Traffic Manager UI](services/ui/README.md)

## Khởi động

Yêu cầu: Docker Desktop, Docker Compose và Git. GraphHopper là submodule:

```powershell
git submodule update --init --recursive
docker compose up -d --build
docker compose ps
```

Các dấu hiệu sẵn sàng:

```powershell
Invoke-RestMethod http://localhost:8080/health
Invoke-RestMethod http://localhost:8989/health
Invoke-RestMethod http://localhost:8990/health
Invoke-RestMethod http://localhost:8090/health
Invoke-RestMethod http://localhost:9851/ping
```

## Dữ liệu graph trong Tile38

Base Compose dùng collection sạch dành cho dữ liệu thật:

```text
hanoi_graph_edges_vietnam_20260730_motorcycle_v1_prod
hochiminh_graph_edges_vietnam_20260730_motorcycle_v1_prod
```

Hai collection đã được import lần lượt `84,846` và `120,186` edge. `docker-compose.perf.yml` cố ý chuyển `location-service` sang collection test không có hậu tố `_prod`, tránh làm bẩn dữ liệu thật:

```powershell
docker compose -f docker-compose.yml -f docker-compose.perf.yml up -d --build
```

Không chạy performance chỉ với base Compose nếu không muốn ghi traffic giả vào collection `_prod`.

## Các trang UI

| Route | Mục đích |
|---|---|
| `/` | Bản đồ traffic dành cho người dùng |
| `/manager` | Quan sát graph, traffic và thử map matching |
| `/test` | Theo dõi từng stage E2E từ CSV đến Tile38 |
| `/traffic-test` | Chạy fixture rồi quan sát traffic overlay |
| `/performance` | Điều khiển simulator full pipeline và đo hiệu năng UI |

## Trạng thái hiện tại

- Preprocessing GPS, trace buffer và map matching cơ bản đã hoạt động.
- GraphHopper dùng profile riêng cho car/motorcycle và tôn trọng access của từng loại xe.
- `MATCHED`, `FILTERED`, `UNMATCHED` đã đi xuyên GraphHopper → Go → Kafka → màn hình E2E.
- Điểm `FILTERED` có thể được khôi phục traversal từ transition HMM và vẫn dùng cho congestion.
- Congestion có cold-start theo road class, tách car/bike, time-weighted average ratio, 4 mức màu và ngưỡng tối thiểu 5 driver.
- Congestion giữ dữ liệu 5 phút gần nhất, tính mỗi 5 phút; car và bike được tính/publish hoàn toàn độc lập với ngưỡng 5 tài xế cho từng loại.
- Traffic overlay dùng PMTiles, lọc road class theo zoom và query Traffic API theo các traversal đang thấy.
- Backend giữ trạng thái khi thiếu driver trong 6 phút, hạ bậc đầu tiên, rồi cứ 3 phút hạ thêm một bậc tới `FREE`; UI chỉ hiển thị Tile38.
- Simulator Hà Nội sinh route GraphHopper stateful và bắn qua toàn bộ pipeline bằng Vegeta.
- Benchmark hiện hành là run `10.000 GPS point/s` trong 15 phút; xem [Performance benchmark](docs/performance.md). Kết quả `1.000 driver/60 giây` cũ không còn được dùng làm mốc capacity.

## Việc còn lại

- Replay matched production data để chứng minh coverage và accuracy của ngưỡng 5 tài xế riêng cho car/bike.
- Học free-flow từ lịch sử thay cho chỉ dùng cold-start cố định.
- Chứng minh coverage của ngưỡng 5 tài xế mỗi loại, các ngưỡng ratio và độ trễ cửa sổ bằng replay dữ liệu matched thực cùng performance test.
- Gộp nhiều directed edge thành một đoạn đường trực quan hơn.
- Benchmark dài với `5k–40k` driver, ghi lại latency, lag, CPU/RAM và FPS thay vì chỉ dựa vào việc container chạy.
- Xác thực congestion bằng GPS thực và nguồn tham chiếu cùng thời gian/tuyến.

## Dừng hệ thống

```powershell
docker compose down
```

Không dùng `docker compose down -v` trừ khi chủ động muốn xóa Kafka, Tile38 và cache GraphHopper; thao tác đó làm mất dữ liệu trong named volumes.
