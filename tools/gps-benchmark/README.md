# GPS pipeline benchmark

Tài liệu benchmark hiện tại dùng `simulator-service` stateful. Generator legacy đọc `fake_gps.csv` vẫn còn để tương thích, nhưng không phải đường chạy mặc định của `/performance`.

## Khởi động môi trường cách ly

```powershell
docker compose -f docker-compose.yml -f docker-compose.perf.yml --profile perf up -d --build
```

Override performance chuyển location-service sang collection test, không có hậu tố `_prod`.

Các màn hình:

- Simulator API: `http://localhost:8090`.
- cAdvisor: `http://localhost:8081`.
- Kafka UI: `http://localhost:8082`.
- GraphHopper replicas: `http://localhost:8989`, `http://localhost:8990`.
- UI performance: `http://localhost:5173/performance` khi Vite đang chạy.

## Full pipeline

```powershell
$body = @{
  city                = "hanoi"
  driver_count        = 10000
  duration_seconds    = 900
  requests_per_minute = 60
  bike_percent        = 50
  scenario            = "normal"
  seed                = 42
} | ConvertTo-Json

Invoke-RestMethod -Method Post -Uri http://localhost:8090/runs `
  -ContentType "application/json" -Body $body | ConvertTo-Json -Depth 8
```

Theo dõi:

```powershell
Invoke-RestMethod http://localhost:8090/runs/current | ConvertTo-Json -Depth 8
Invoke-RestMethod http://localhost:8080/metrics/performance | ConvertTo-Json -Depth 8
```

Run này phát 10.000 GPS point/s trong 15 phút vào toàn pipeline. Nó đo ingress và map matching trước khi đo congestion; nếu `gps.raw` có lag thì congestion không thực sự nhận đủ 10.000 matched point/s.

## Thu thập tài nguyên

Chạy collector trước run:

```powershell
.\tools\gps-benchmark\collect-cadvisor.ps1 `
  -OutputPath data\benchmark-results\gps-10000-full-pipeline-cadvisor.jsonl `
  -IntervalSeconds 5 `
  -DurationSeconds 360
```

Script replay/Vegeta cũ không còn là benchmark capacity chuẩn. `/performance` và `POST :8090/runs` dùng route GraphHopper + simulation stateful.

## Direct congestion

Để giả định upstream cấp đủ `10.000 MatchedObservation/s`, dùng `services/location-service/cmd/congestion-load`. Công cụ tạo 50.000 identity, mỗi tài xế gửi một lần trong 5 giây; car và bike tách riêng 25.000 identity mỗi loại. Nó phát 6.000.000 message trong 10 phút vào topic riêng và dùng 5.000 traversal thật từ collection test.

Không chạy bài này khi full pipeline còn phát hoặc drain backlog. Lệnh đầy đủ, hợp đồng schema và tiêu chí pass nằm tại [docs/performance.md](../../docs/performance.md).

## Tiêu chí đánh giá

- API `/locations` chủ yếu trả `202`; latency không tăng dần theo thời gian.
- Kafka lag của `location-map-matching-raw-v2` và `location-congestion-matched-v2` không tăng vô hạn.
- Cả hai GraphHopper có tải và không phát sinh timeout liên tục.
- `received = published`, `rejected = 0` với dữ liệu simulator hợp lệ.
- Congestion `records_committed` theo kịp observation consumed sau khi flush.
- Tile38 không tăng `failed`/`missing_edges` bất thường.
- UI giữ FPS/heap/Traffic API latency trong ngưỡng sản phẩm chấp nhận.

Kết luận riêng từng ranh giới: full pipeline phải kiểm tra lag của cả `gps.raw` và `gps.matched`; direct congestion chỉ kết luận khi producer giữ đủ 10.000 matched point/s, consumer hết lag, flush/Tile38 không lỗi và RAM ổn định qua cửa sổ 5 phút.
