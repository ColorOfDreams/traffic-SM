# Kiểm thử và performance

## Ba mức kiểm thử

1. Unit test kiểm tra validation, map matching adapter, congestion và API.
2. `/test` hoặc `/traffic-test` kiểm tra một fixture có giải thích từng stage.
3. `/performance` chạy simulator stateful qua full pipeline và đo tải/UI.

Không dùng performance test thay cho kiểm thử đúng/sai của từng case. Nên chốt case E2E nhỏ trước, sau đó mới tăng tải.

## Unit test

Các nhóm gần nhất đã được người dùng chạy thành công:

```powershell
cd services/location-service
go test ./internal/location ./internal/graphhopper ./internal/tile38 ./internal/ui

cd ../simulator-service
go test ./internal/routes ./internal/simulation ./cmd/gps-simulator-targets ./cmd/simulator-service

cd ../ui
npm run build
```

GraphHopper đã chạy Maven reactor thành công toàn parent project. Các test trọng tâm cho phần khôi phục `FILTERED` nằm tại `MapMatchingTest` và `MapMatchingResourceTest`.

## E2E trực quan

- `/test`: xem CSV input, publish API, Kafka raw, Kafka matched, từng point map matching và Tile38.
- `/traffic-test`: chạy fixture và quan sát overlay được cập nhật.
- Fixture stop-and-go Cửa Nam trước đây tạo congestion trên traversal `5381398` với 3 driver; sau khi nâng ngưỡng lên 5, fixture này chỉ kiểm tra trạng thái thiếu dữ liệu cho đến khi được bổ sung đủ driver. Stage Tile38 hiển thị `sample_count`, `driver_count`, `aggregation_method`, `window_seconds` và `update_interval_seconds` để giải thích con số cuối.

Khi đọc bảng point:

- `match_status` là cách điểm được xử lý.
- `matched` là cuối cùng có edge hay không.
- `FILTERED + true` là điểm đã được khôi phục từ transition path.
- Congestion còn yêu cầu `traffic_eligible=true`, `status=IN TRIP` và reference speed hợp lệ.

## Performance full pipeline

Khởi động bằng collection test:

```powershell
docker compose -f docker-compose.yml -f docker-compose.perf.yml up -d --build
```

Mở `/performance` rồi chọn driver, thời lượng, request/phút, tỷ lệ bike, scenario, seed, traffic refresh và auto-pan. Hai tùy chọn cuối chỉ ở browser; API simulator chỉ nhận bảy trường đầu.

API tương đương:

```powershell
$body = @{
  city                = "hanoi"
  driver_count        = 1000
  duration_seconds    = 60
  requests_per_minute = 12
  bike_percent        = 70
  scenario            = "normal"
  seed                = 42
} | ConvertTo-Json

Invoke-RestMethod -Method Post -Uri http://localhost:8090/runs `
  -ContentType "application/json" -Body $body
```

Chờ phase đi từ `preparing_routes` sang `running_load`. Congestion giữ dữ liệu 5 phút gần nhất và đánh giá mỗi 5 phút; kết quả xuất hiện sau lần refresh UI kế tiếp. Fallback được kiểm tra riêng mỗi phút.

## Benchmark hiện hành

Không dùng lại kết quả `1.000 driver / 60 giây` làm mốc capacity. Benchmark hiện hành và các snapshot thực tế của bài `10.000 GPS point/s` nằm tại [performance.md](performance.md).

Một run chưa hoàn thành hoặc chưa đi qua ít nhất hai tick congestion 5 phút chỉ là snapshot chẩn đoán, không phải kết luận hệ thống đạt tải.

## Ma trận tăng tải đề xuất

Chạy lần lượt `1k → 5k → 10k → 20k → 40k`, giữ seed/scenario cố định để so sánh. Mỗi mức phải chạy ít nhất hai chu kỳ 5 phút hoàn chỉnh; bài test ổn định nên chạy 15–60 phút. Dừng tăng tải nếu Kafka lag tăng liên tục, latency không hồi phục, GraphHopper timeout, Tile38 lỗi hoặc FPS UI giảm dưới ngưỡng chấp nhận.

## Không làm bẩn production

`docker-compose.perf.yml` là bắt buộc cho dữ liệu giả. Xác nhận biến runtime của location-service trỏ vào collection không có `_prod` trước khi chạy tải. Không xóa collection graph; traffic field nằm cùng object edge, nên thao tác xóa nhầm collection sẽ mất cả geometry.
