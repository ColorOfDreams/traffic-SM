# Báo cáo performance hệ thống GPS

Ngày đo: 05/08/2026

## Cách bắn tải

- 20.000 tài xế, mỗi tài xế có một GPS point sau 5 giây.
- Vegeta gửi `12 request/phút`, tương đương một HTTP request mỗi 5 giây.
- Mỗi request là một file CSV chứa 20.000 GPS point, trung bình khoảng 3,23 MB.
- Thời gian bắn là 6 phút: 72 request, tổng cộng 1.440.000 GPS point, tương đương khoảng 4.000 point/giây.
- Sau khi bắn, script chờ 185 giây để congestion flush cửa sổ cuối.

```text
Vegeta → POST /locations → Kafka gps.raw.v2 → GraphHopper
       → Kafka gps.matched.v2 → congestion → Tile38
```

HTTP `202` chỉ xác nhận toàn bộ GPS trong request đã được Kafka nhận. Map matching và congestion tiếp tục chạy bất đồng bộ sau response này.

## Worker và goroutine

Worker là vai trò xử lý công việc; goroutine là cơ chế nhẹ của Go dùng để chạy worker đồng thời. location-service hiện là một process/container, bên trong có 8 match worker và 4 congestion worker chạy bằng goroutine.

```text
1 location-service container
├── HTTP server
├── 8 match goroutine
└── 4 congestion goroutine
```

Ưu điểm: goroutine nhẹ, dùng ít RAM, khởi động nhanh và worker khác vẫn chạy khi một worker đang chờ I/O. Hạn chế: các worker dùng chung CPU, RAM và process; một match worker retry sẽ giữ partition của nó, còn lỗi permanent hiện có thể làm toàn bộ location-service thoát. Goroutine không phải container và không có cách ly tài nguyên riêng.

## Baseline đã đạt

Cấu hình: 2 GraphHopper, trace 5 point, overlap 1, `gps_accuracy=10`.

### HTTP và Kafka ingestion

| Chỉ số | Kết quả |
|---|---:|
| HTTP thành công | 100% (72/72) |
| Vegeta mean / P95 / P99 | 400 / 565 / 809 ms |
| Vegeta max | 826 ms |
| Đọc CSV và đưa vào Kafka | 346 ms/request |
| Chờ Kafka delivery callback | 12 ms/request |
| Tổng server-side | 358 ms/request |
| GPS nhận và publish | 1.440.000 / 1.440.000 |
| Kafka publish lỗi | 0 |

Phần lớn HTTP latency nằm ở việc đọc CSV 20.000 dòng và enqueue Kafka. Thời gian chờ Kafka xác nhận chỉ khoảng 12 ms.

### Map matching

| Chỉ số | Kết quả |
|---|---:|
| Raw record consume / commit | 1.440.000 / 1.440.000 |
| Trace gửi GraphHopper | 274.342 |
| Map matching trung bình | 5,56 ms/trace |
| Throughput trung bình | khoảng 773 trace/giây |
| Trung bình mỗi replica | khoảng 386 trace/giây |
| Retry / request lỗi | 0 / 0 |
| Kafka raw lag sau run | 0 |

Thời gian map matching không nằm trong HTTP latency vì được xử lý phía sau Kafka.

### Congestion và Tile38

| Chỉ số | Kết quả |
|---|---:|
| Congestion window | 3 phút |
| Flush / flush lỗi | 12 / 0 |
| Tile38 update | 6 |
| Tile38 lỗi | 0 |
| Kafka matched lag sau run | 0 |

### Tài nguyên

| Service | CPU trung bình | CPU peak | RAM trung bình | RAM peak |
|---|---:|---:|---:|---:|
| location-service | 0,758 core | 1,890 | 367 MB | 770 MB |
| GraphHopper 1 | 0,701 | 1,773 | 2.192 MB | 2.251 MB |
| GraphHopper 2 | 0,684 | 1,796 | 2.047 MB | 2.206 MB |
| Kafka | 0,767 | 1,946 | 763 MB | 868 MB |
| Tile38 | 0,013 | 0,082 | 307 MB | 317 MB |

Kết luận: baseline xử lý ổn định khoảng 4.000 GPS point/giây trên máy thử nghiệm, không restart và không còn Kafka lag sau run.

Kết quả gốc: `traffic-system/data/benchmark-results/gps-20000-20260805-085215`.

## Thử nghiệm 4 replica thất bại

Cấu hình: 4 GraphHopper, trace 8 point, `gps_accuracy=6`.

- Docker API và cAdvisor nhiều lần timeout.
- location-service restart giữa benchmark.
- 83 request GraphHopper lỗi, 5/8 match worker bị giữ trong retry.
- Map matching trung bình tăng lên khoảng 1,32 giây, lớn nhất 6,53 giây.
- HTTP server-side lớn nhất 10,58 giây.
- Watchdog dừng benchmark sau 8 phút, không có kết quả throughput hoàn chỉnh.

Kết luận: không dùng run này để so sánh performance. Việc đổi ba yếu tố cùng lúc cũng không xác định được yếu tố nào gây suy giảm.

Kết quả gốc: `traffic-system/data/benchmark-results/gps-20000-20260805-093553`.

## Variant trace 8 và accuracy 6 đã đạt

Cấu hình: 2 GraphHopper, trace 8 point, overlap 1, `gps_accuracy=6`.

| Chỉ số | Baseline 5/10 | Variant 8/6 | Thay đổi |
|---|---:|---:|---:|
| HTTP mean | 400 ms | 326 ms | giảm 18,5% |
| HTTP P95 | 565 ms | 701 ms | tăng 24,1% |
| HTTP P99 | 809 ms | 802 ms | gần như ngang |
| HTTP max | 826 ms | 815 ms | giảm 1,3% |
| Server-side mean | 358 ms | 293 ms | giảm 18,1% |
| Trace gửi GraphHopper | 274.342 | 156.595 | giảm 42,9% |
| Map matching mean | 5,56 ms | 5,41 ms | giảm 2,7% |
| Match retry/lỗi | 0 / 0 | 0 / 0 | không đổi |

| Service | CPU TB baseline | CPU TB variant | RAM TB baseline | RAM TB variant |
|---|---:|---:|---:|---:|
| location-service | 0,758 | 0,492 | 367 MB | 476 MB |
| GraphHopper 1 + 2 | 1,385 | 0,846 | 4.239 MB | 3.815 MB |
| Kafka | 0,767 | 0,583 | 763 MB | 779 MB |
| Tile38 | 0,013 | 0,012 | 307 MB | 328 MB |

- 1.440.000 GPS point được consume và commit đầy đủ.
- Kafka raw/matched lag sau run bằng 0.
- Không có retry, lỗi match, lỗi congestion, lỗi Tile38, restart hoặc OOM.
- 12 congestion flush và 9 Tile38 update hoàn tất.
- Tỷ lệ matched trên fake GPS thay đổi nhẹ từ 12,77% xuống 12,42%; chưa dùng số này để kết luận chất lượng.

Kết luận: trace 8 giảm đáng kể số request và CPU GraphHopper, đồng thời cải thiện latency trung bình. P95 chưa tốt hơn và P99 gần như không đổi. Cấu hình 8/6 đạt yêu cầu ổn định nhưng vẫn cần dữ liệu GPS thật để đánh giá chất lượng matching.

Kết quả gốc: `traffic-system/data/benchmark-results/gps-20000-20260805-101337`.

## Capacity 30.000 tài xế đã đạt

Cấu hình: 2 GraphHopper, trace 8 point, overlap 1, `gps_accuracy=6`.

- 120 request trong 10 phút, mỗi request chứa 30.000 GPS point.
- Tổng cộng 3.600.000 point, trung bình khoảng 6.000 point/giây.
- HTTP thành công 100%; mean 576 ms, P95 890 ms, P99 1,06 giây, max 1,13 giây.
- Server-side trung bình 526 ms: đọc CSV/enqueue Kafka 516 ms, chờ Kafka delivery 11 ms.
- Kafka pending peak là 6.634 record, chưa chạm giới hạn producer buffer 10.000.
- 418.209 trace; map matching trung bình 5,52 ms; không retry hoặc lỗi.
- 3.600.000 raw record được consume và commit đầy đủ.
- 16 congestion flush, trung bình 60 ms; 19 Tile38 update; không lỗi.
- Kafka raw/matched lag hiện tại bằng 0; không container nào restart hoặc OOM.

| Service | CPU trung bình | CPU peak | RAM trung bình | RAM peak |
|---|---:|---:|---:|---:|
| location-service | 0,954 core | 2,206 | 760 MB | 1.241 MB |
| GraphHopper 1 | 0,738 | 1,903 | 1.688 MB | 1.872 MB | 
| GraphHopper 2 | 0,754 | 1,869 | 2.229 MB | 2.342 MB |
| Kafka | 0,849 | 1,958 | 798 MB | 1.025 MB |
| Tile38 | 0,012 | 0,081 | 302 MB | 315 MB |

Kết luận: đây là capacity test mới nhất. Cấu hình hiện tại chịu                              
 ổn định 30.000 tài xế trên máy thử nghiệm. Latency tăng theo kích thước batch nhưng vẫn thấp hơn giới hạn 5 giây và Kafka producer vẫn còn headroom.

Kết quả gốc: `traffic-system/data/benchmark-results/gps-30000-20260805-102732`.

## Capacity 40.000 tài xế — phát hiện nghẽn Kafka producer buffer

Ngày đo: 06/08/2026. Cấu hình: 2 GraphHopper, trace 8 point, overlap 1, `gps_accuracy=6`.

- 72 request trong 6 phút, mỗi request chứa 40.000 GPS point.
- Tổng cộng 2.880.000 point, trung bình khoảng 8.090 point/giây.

### Lần 1 — Kafka producer dùng buffer mặc định (10.000 record)

| Chỉ số | Kết quả |
|---|---:|
| HTTP thành công | 100% (72/72) |
| Vegeta mean / P95 / P99 | 1,73 s / 4,76 s / 9,44 s |
| Vegeta max | 9,74 s |
| Kafka pending peak | 10.001 record |
| CSV processing trung bình / lớn nhất | 1.304 ms / 9.673 ms |
| Kafka delivery wait trung bình / lớn nhất | 31 ms / 413 ms |
| Match retry attempts | 4 |
| Match requests_failed | 4 |

`kafka_pending_peak` chạm gần đúng giới hạn `MaxBufferedRecords` mặc định của franz-go (10.000), khớp với mốc cảnh báo headroom đã ghi ở benchmark 30.000 tài xế (6.634/10.000). Khi buffer đầy, `Produce()` bị chặn chờ chỗ trống, kéo theo CSV processing latency tăng gần tới `RecordDeliveryTimeout` (10s) — giải thích trực tiếp P99/max của Vegeta.

Kết quả gốc: `traffic-system/data/benchmark-results/gps-40000-graphhopper`.

### Sửa: tăng `kgo.MaxBufferedRecords` lên 50.000

Thay đổi trong `internal/kafka/client.go`, chạy lại đúng cấu hình.

| Chỉ số | Buffer 10.000 | Buffer 50.000 | Thay đổi |
|---|---:|---:|---:|
| Vegeta mean | 1,73 s | 1,09 s | giảm 37% |
| Vegeta P95 | 4,76 s | 1,73 s | giảm 63,5% |
| Vegeta P99 | 9,44 s | 2,64 s | giảm 72% |
| Vegeta max | 9,74 s | 2,85 s | giảm 71% |
| Kafka pending peak | 10.001 | 37.494 | còn ~25% headroom tới trần mới |
| CSV processing trung bình / lớn nhất | 1.304 / 9.673 ms | 959 / 2.642 ms | giảm mạnh |
| Match retry attempts / requests_failed | 4 / 4 | 0 / 0 | hết lỗi |

| Service | CPU TB (10k) | CPU TB (50k) | RAM TB (10k) | RAM TB (50k) |
|---|---:|---:|---:|---:|
| location-service | 1,191 | 1,386 | 607 MB | 663 MB |
| GraphHopper 1 | 1,344 | 1,163 | 2.075 MB | 2.166 MB |
| GraphHopper 2 | 1,272 | 1,239 | 1.851 MB | 1.953 MB |
| Kafka | 1,096 | 1,097 | 676 MB | 654 MB |
| Tile38 | 0,051 | 0,042 | 362 MB | 252 MB |

CPU/RAM trung bình gần như không đổi giữa hai lần chạy — bằng chứng đây là nghẽn cấu hình buffer (client-side), không phải thiếu tài nguyên CPU/RAM thật.

**Lưu ý quan trọng, khác với các benchmark 20.000/30.000 trước:** ở quy mô 40.000 tài xế, `raw_consumed` sau 185 giây chờ **chưa bằng** `gps_published` ở cả hai lần chạy (buffer 10.000: 2.779.612/2.880.000; buffer 50.000: 2.588.231/2.880.000) — nghĩa là **vẫn còn Kafka raw lag khi script kết thúc**, khác hẳn baseline 20k/30k đã đạt lag = 0. 185 giây chờ mặc định (thiết kế quanh window congestion 3 phút ở quy mô nhỏ hơn) không đủ để match worker rút hết backlog ở 40k. Không nên coi 40.000 tài xế là "đã đạt capacity ổn định" như kết luận ở mốc 30.000 — cần tăng `PostRunWaitSeconds` hoặc đo lag riêng sau khi script kết thúc trước khi kết luận.

Kết luận: tăng `MaxBufferedRecords` giải quyết đúng nút thắt buffer, cải thiện rõ rệt tail latency (P99 giảm 72%). Nhưng ở 40.000 tài xế hệ thống bắt đầu lộ giới hạn khác (raw lag không về 0 trong thời gian chờ chuẩn) — cần điều tra thêm trước khi công bố đây là capacity mới, và có thể cần tăng buffer hơn nữa (ví dụ 100.000) nếu định thử quy mô lớn hơn.

Kết quả gốc: `traffic-system/data/benchmark-results/gps-40000-graphhopper-buffer50k`.

## Cửa sổ congestion

Chi phí một lần flush hiện thấp, nên cả 2 và 3 phút đều khả thi về performance. Cửa sổ 2 phút giảm độ trễ hiển thị trung bình từ khoảng 1,5 phút xuống 1 phút, nhưng giảm số mẫu trên mỗi edge khoảng một phần ba và có thể làm traffic dao động hoặc nhấp nháy hơn.

Tạm thời giữ cửa sổ 3 phút để ưu tiên độ ổn định. Quyết định giảm xuống 2 phút chỉ nên thực hiện sau khi kiểm tra dữ liệu GPS thật, mật độ mẫu theo edge và hành vi refresh của UI. Một hướng khác là cập nhật UI mỗi 2 phút nhưng tính trên rolling window dài hơn để cân bằng độ mới và độ ổn định.

## Lệnh benchmark chuẩn

```powershell
powershell -ExecutionPolicy Bypass `
  -File tools\gps-benchmark\run-performance.ps1 `
  -Drivers 20000 `
  -EventsPerDriver 72 `
  -DurationMinutes 6
```

Fake GPS hiện chỉ dùng để đo độ ổn định và throughput, chưa dùng để kết luận chất lượng map matching hoặc congestion.
