# Performance benchmark

Tài liệu này là nguồn số liệu performance hiện hành. Kết quả smoke test `1.000 driver / 60 giây` trước đây đã bị thay thế và không được dùng để kết luận capacity cho kiến trúc congestion 5 phút.

Capacity được đo ở hai ranh giới độc lập:

1. Full pipeline: `HTTP → gps.raw → map matching → gps.matched → congestion`. Bài này tìm bottleneck toàn hệ thống.
2. Direct congestion: generator → `gps.matched.perf.<run-id>` → congestion → Tile38 test. Bài này giả định upstream đã cấp đủ observation hợp lệ và đo riêng congestion.

Không được dùng throughput tới `gps.matched` của bài full pipeline làm tải đầu vào giả định cho congestion. Nếu map matching không theo kịp, congestion chỉ nhận phần dữ liệu upstream tạo được.

## Full pipeline — 10.000 GPS point/s

Trạng thái: **đang chạy, chưa có kết luận pass/fail cuối cùng**.

```text
run_id              = gps-10000-20260814-082121.856447130
city                = hanoi
driver_count        = 10.000
duration            = 900s (15 phút)
requests_per_minute = 60
bike_percent        = 50
scenario            = normal
seed                = 42
target_rate         = 10.000 GPS point/s
expected_points     = 9.000.000
```

Run dùng `10.000` identity gửi mỗi giây. Nó kiểm tra throughput `10.000 point/s`, không mô phỏng cardinality `50.000 driver` gửi mỗi 5 giây.

## Snapshot lúc 15:23:47 +07:00

Simulator ở `status=running`, `phase=running_load`. Location-service uptime `245.191s`; congestion chưa tới tick 300 giây đầu tiên.

### Pipeline counters

| Stage | Metric | Giá trị |
|---|---|---:|
| Ingestion | Requests | 143 |
| Ingestion | GPS received | 1.430.000 |
| Ingestion | GPS published | 1.430.000 |
| Ingestion | GPS rejected/filtered | 0 / 0 |
| Ingestion | Kafka publish failed | 0 |
| Ingestion | API latency avg/max | 313,31 / 1.255,89 ms |
| Match | Raw consumed/committed | 607.333 / 607.333 |
| Match | Buffered drivers/points | 6.183 / 60.274 |
| Match | Traces | 18.293 |
| Match | Observations | 556.123 |
| Match | Traffic eligible | 446.061 |
| Match | Requests/Kafka publish failed | 0 / 0 |
| Match | Latency avg/max | 39,74 / 1.033,08 ms |
| Congestion | Matched consumed | 547.037 |
| Congestion | Used | 438.794 |
| Congestion | Flushes | 0 — chưa tới tick 300s |

Tại snapshot, chênh lệch tích lũy giữa GPS đã publish và raw đã consume là:

```text
1.430.000 - 607.333 = 822.667 event
```

Đây là bằng chứng pipeline matching đang chậm hơn ingress tại thời điểm đo. Chênh lệch counter là proxy của backlog, chưa thay thế phép đo Kafka consumer-group lag chính thức. Phải kiểm tra nó còn tăng hay thu hẹp ở các snapshot tiếp theo.

Khoảng cách matched observation giữa match và congestion nhỏ hơn:

```text
556.123 - 547.037 = 9.086 observation
```

Do đó bottleneck quan sát được nằm trước congestion, chủ yếu ở map matching/GraphHopper; chưa có bằng chứng congestion worker là bottleneck.

### Container resources

| Container | CPU | RAM | Network I/O |
|---|---:|---:|---:|
| location-service | 169,38% | 509,4 MiB | 371 / 216 MB |
| Kafka | 212,03% | 786,3 MiB | 174 / 130 MB |
| GraphHopper 1 | 129,80% | 1,970 GiB | 20,7 / 17 MB |
| GraphHopper 2 | 187,07% | 2,016 GiB | 20,7 / 17 MB |
| Tile38 | 1,08% | 595,6 MiB | 9 / 6,87 kB |

CPU trên 100% nghĩa là container dùng nhiều hơn một core. Tổng RAM của năm container chính xấp xỉ `5,86 GiB` trên Docker limit `7,627 GiB`; headroom còn khoảng `1,77 GiB`, chưa tính simulator, cAdvisor, Kafka UI và Docker overhead.

Không được suy memory leak từ hai snapshot khác phase. Cần đo location-service ngay sau từng tick congestion 5 phút để xác nhận bucket được prune và RAM có quay về mức ổn định hay không.

## Tiêu chí kết luận

Run chỉ được coi là đạt khi có đủ các bằng chứng sau:

- Simulator `completed`, received/published bằng `9.000.000`, không reject.
- Kafka consumer lag không tăng liên tục hoặc được tiêu hết trong thời gian hồi phục đã chấp nhận.
- Có ít nhất hai flush congestion thành công sau khi đã có dữ liệu.
- `flush_failed=0`, `tile38_failed=0`; missing edge được giải thích nếu khác 0.
- Car và bike đều tạo measurement độc lập, không ghi đè fallback của nhau.
- RAM location-service không tăng không giới hạn qua các tick 5 phút.
- API latency và match latency được đánh giá theo percentile hoặc histogram; average đơn lẻ không đủ.

## Snapshot sau tick congestion đầu tiên — 15:25:01 +07:00

Simulator vẫn `running_load`; location-service uptime `318,883s`. Bốn congestion worker đã đi qua cùng scheduler boundary đầu tiên.

| Metric | Giá trị |
|---|---:|
| GPS published | 2.170.000 |
| Raw consumed/committed | 1.215.503 / 1.215.262 |
| Match observations | 1.035.493 |
| Congestion consumed/used | 1.025.341 / 821.511 |
| Congestion flushes | 4 |
| Flush failed | 0 |
| Buckets flushed | 2.191 |
| Congestion records committed | 933.022 |
| Tile38 updates | 2.191 |
| Tile38 missing/failed | 0 / 0 |
| Flush latency average/max | 7.025,31 / 7.267,30 ms |

Raw backlog proxy tại snapshot:

```text
2.170.000 - 1.215.503 = 954.497 event
```

So với snapshot trước, backlog proxy tăng `131.830` event trong khoảng 74 giây. Vì vậy matching chưa theo kịp ingress `10.000 point/s` trong khoảng đo này. Congestion bám sát output của matching hơn:

```text
1.035.493 - 1.025.341 = 10.152 observation
```

Kết luận tạm thời:

- Congestion và Tile38 đã hoàn thành tick đầu tiên không lỗi.
- Flush khoảng 7 giây, nhỏ hơn chu kỳ 300 giây nhưng cần tiếp tục theo dõi khi bucket/data tăng.
- Bottleneck hiện hành vẫn là map matching trước congestion.
- Run chưa đạt capacity target vì raw backlog vẫn tăng.

Snapshot container ngay sau flush:

| Container | CPU | RAM |
|---|---:|---:|
| location-service | 169,04% | 657,8 MiB |
| Kafka | 88,44% | 905,8 MiB |
| GraphHopper 1 | 180,84% | 1,902 GiB |
| GraphHopper 2 | 238,27% | 1,974 GiB |
| Tile38 | 3,31% | 523,2 MiB |

RAM location-service tăng từ `509,4 MiB` lên `657,8 MiB` giữa hai snapshot đang phát tải. Chưa thể gọi đây là leak; phải kiểm tra sau tick thứ hai và sau giai đoạn drain.

## Snapshot cần bổ sung

1. Phút 10 của `running_load`.
2. Khi simulator `completed`.
3. Sau khi dừng phát tải 5–10 phút để đo thời gian tiêu backlog và RAM hồi phục.

## Direct congestion — 50.000 tài xế, 10.000 matched point/s

Đây là benchmark capacity chính cho kiến trúc congestion 5 phút. Nó không cần dữ liệu GPS thật và cố ý bỏ qua HTTP, validation, lọc trace và GraphHopper.

### Hợp đồng tải

| Thuộc tính | Giá trị |
|---|---:|
| Tài xế | 50.000 identity |
| Car / bike | 25.000 / 25.000, xử lý độc lập |
| Chu kỳ mỗi tài xế | 1 observation / 5 giây |
| Tổng tải | 10.000 observation / giây |
| Thời lượng | 600 giây |
| Tổng message kỳ vọng | 6.000.000 |
| Segment | 5.000 traversal thật đọc từ Tile38 test |
| Mật độ mỗi segment | 1 car + 1 bike / giây |
| Congestion | 4 worker, window 5 phút, update 5 phút |
| Speed ratio | `v/vff = 0,6` |

Mỗi message là một `MatchedObservation` hợp lệ: `matched=true`, `traffic_eligible=true`, trạng thái `IN_TRIP`, có `graph_version`, `traversal_key`, `road_class`, `vehicle_type` và tốc độ ứng viên. Generator dùng topic và consumer group mới cho từng run, chỉ ghi collection test không có hậu tố `_prod`.

### Cách chạy

Không chạy đồng thời simulator full pipeline hoặc location-service đang drain backlog. Từ thư mục repository:

```powershell
$runId = "congestion-direct-" + [DateTimeOffset]::UtcNow.ToString("yyyyMMdd-HHmmss")
$topic = "gps.matched.perf.$runId"
$group = "$runId-group"

docker compose exec kafka /opt/kafka/bin/kafka-topics.sh `
  --bootstrap-server kafka:29092 `
  --create --topic $topic --partitions 8 --replication-factor 1

docker compose -f docker-compose.yml -f docker-compose.perf.yml run --rm --no-deps `
  --entrypoint /app/congestion-load `
  location-service `
  --brokers kafka:29092 `
  --tile38 tile38:9851 `
  --topic $topic `
  --consumer-group $group `
  --duration 10m `
  --post-wait 30s |
  Tee-Object "data/benchmark-results/$runId-result.json"
```

JSON cuối lệnh phải được lưu cùng snapshot `docker stats`. Các trường quyết định:

- `produced = 6.000.000`, `produce_failed = 0`.
- `slow_ticks` và `maximum_tick_latency_ms` cho biết producer có giữ được 10.000/s hay không.
- `metrics.congestion.consumed` và Kafka group lag xác nhận worker đã theo kịp.
- `flush_failed = 0`, `tile38_failed = 0`, có ít nhất hai scheduler boundary 5 phút được quan sát nếu tính cả giai đoạn chờ phù hợp.
- RAM phải ổn định sau khi bucket cửa sổ cũ được prune; build thành công hoặc một flush thành công chưa đủ kết luận pass.

Container one-off dùng cùng image nên kế thừa healthcheck HTTP `/health`. Binary `congestion-load` không mở HTTP server; vì vậy nhãn Docker `unhealthy` trong lúc benchmark không phải lỗi benchmark. Dùng exit code, JSON cuối và Kafka/Tile38 metrics để kết luận.

### Kết quả

Run `congestion-direct-20260814-154100` bắt đầu lúc `15:38:05 +07:00` ngày 14/08/2026. GraphHopper, simulator, Kafka UI và location-service thường được dừng sau phút đầu để cô lập đúng ba thành phần: container direct, Kafka và Tile38.

| Kết quả | Giá trị |
|---|---:|
| Produced / failed | 6.000.000 / 0 |
| Congestion consumed / used | 6.000.000 / 6.000.000 |
| Slow producer tick | 0 |
| Producer tick max | 278,11 ms |
| Flush | 8 = 4 worker × 2 boundary |
| Flush failed | 0 |
| Flush latency avg / max | 2.290,25 / 2.531,05 ms |
| Bucket flushed | 10.000 |
| Tile38 update / missing / failed | 10.000 / 0 / 0 |
| Tile38 latency avg / max | 0,83 / 32,72 ms |
| Kafka records committed | 5.970.000 |
| Offset chưa commit khi process thoát | 30.000 |

Kết quả resource từ 112–119 mẫu cAdvisor, chu kỳ 5 giây:

| Thành phần | CPU avg / max | Working set peak |
|---|---:|---:|
| Direct producer + 4 congestion worker | 34,86% / 173,00% | 3.783,29 MiB |
| Kafka | 43,69% / 187,76% | 1.370,05 MiB |
| Tile38 | 2,39% / 61,73% | 571,33 MiB |

Hai GraphHopper còn xuất hiện trong 17 mẫu đầu của file cAdvisor trước khi được dừng; không tính chúng vào bảng direct. Collector không có lỗi lấy mẫu.

Ba edge Tile38 kiểm tra sau run đều cho cùng hợp đồng đầu ra:

```text
car_data_sufficient  = 1
car_driver_count     = 300
car_sample_count     = 300
car_ratio            = 0.6
car_traffic_status   = MODERATE
bike_data_sufficient = 1
bike_driver_count    = 300
bike_sample_count    = 300
bike_ratio           = 0.6
bike_traffic_status  = MODERATE
window_seconds       = 300
update_interval      = 300
fallback_initial     = 360
fallback_step        = 180
```

### Kết luận direct

Congestion **đạt throughput 10.000 matched point/s trong 10 phút** trên máy đo: producer không trễ tick, worker consume/use đủ 6 triệu observation, hai boundary hoàn thành trong khoảng 2,5 giây và Tile38 không lỗi. Car và bike được tổng hợp độc lập, cùng ra đúng ratio giả lập `0,6` và `MODERATE`.

Chưa được coi là soak/memory pass dài hạn. Working set đạt đỉnh khoảng `3,69 GiB` và không có thời gian quan sát plateau sau nhiều hơn hai cửa sổ. Cần chạy 30–60 phút để xác nhận heap reuse/GC ổn định. Ngoài ra, commit chỉ xảy ra theo flush nên 30.000 observation cuối đã xử lý nhưng chưa commit khi binary thoát; restart sẽ đọc lại khoảng 3 giây dữ liệu và phải dựa vào tính idempotent của phép ghi.

Artifact:

- `data/benchmark-results/congestion-direct-20260814-154100-result.json`
- `data/benchmark-results/congestion-direct-20260814-154100-cadvisor.jsonl`
- `data/benchmark-results/congestion-direct-20260814-154100-cadvisor-errors.jsonl`

Bài full-pipeline phía trên vẫn cần giữ riêng vì nó chứng minh map matching chỉ tạo `556.123` observation từ `1.430.000` GPS đã publish tại snapshot đầu tiên; kết quả direct không chứng minh HTTP/map matching chịu được 10.000 GPS/s.

## A/B sau tối ưu sample memory

Run tối ưu `congestion-direct-compact-20260814-160000` bắt đầu lúc `16:02:34 +07:00` ngày 14/08/2026. Input và môi trường cô lập giống baseline: 50.000 tài xế, 5.000 segment, 10.000 matched observation/s trong 600 giây, 4 congestion worker và hai boundary 5 phút.

Tối ưu chỉ đổi representation nội bộ:

- Bỏ `seenByDriver[driver] → map[timestamp]struct{}`.
- Thay `time.Time` trong từng sample bằng `int64 UnixNano`.
- Giữ slice timestamp có thứ tự, fast append cho dữ liệu tăng dần.
- Binary search để deduplicate/chèn dữ liệu out-of-order.
- Prune compact slice tại chỗ; không tái tạo timestamp map ở mỗi flush.

Không thay đổi `MatchedObservation`, rolling lookback, khóa chống trùng, median, ngưỡng 5 tài xế, car/bike, fallback, API hoặc schema Tile38.

### So sánh

| Metric | Baseline | Tối ưu | Thay đổi |
|---|---:|---:|---:|
| Produced / consumed / used | 6M / 6M / 6M | 6M / 6M / 6M | Không đổi |
| Produce failed / slow tick | 0 / 0 | 0 / 0 | Không đổi |
| Producer tick max | 278,11 ms | 233,54 ms | -16,03% |
| Working set peak congestion | 3.783,29 MiB | 1.411,38 MiB | **-62,69%** |
| CPU congestion average | 34,86% | 26,80% | -23,12% |
| CPU congestion max mẫu 5s | 173,00% | 103,44% | -40,21% |
| Flush latency average | 2.290,25 ms | 1.763,46 ms | -23,00% |
| Flush latency max | 2.531,05 ms | 1.911,54 ms | -24,48% |
| Flush / failed | 8 / 0 | 8 / 0 | Không đổi |
| Tile38 update/missing/failed | 10.000 / 0 / 0 | 10.000 / 0 / 0 | Không đổi |
| Records committed | 5.970.000 | 5.970.000 | Không đổi |

Producer tick max giảm khoảng `16%`; giá trị chính xác không phải capacity SLA và có thể dao động giữa run. Collector tối ưu có 115 mẫu congestion và không có lỗi lấy mẫu.

Output Tile38 sau run giống baseline: cả car và bike có `driver_count=300`, `sample_count=300`, `ratio=0,6`, `traffic_status=MODERATE`, `window_seconds=300`, update `300`, fallback `360/180`.

### Kết luận tối ưu

Tối ưu sample memory thành công trong phạm vi đã chốt: giảm khoảng `2.371,91 MiB` working set mà không thay đổi output hoặc throughput. Flush và CPU cũng giảm vì không còn tạo lại hàng triệu timestamp hash entry trong prune.

Chưa được suy tuyến tính thành capacity 35.000/s. Nếu nhân thô theo tải, peak riêng congestion có thể khoảng `4,9 GiB`, nhưng phân bố segment-driver, GC và Kafka/Tile38 làm kết quả phi tuyến. Cần benchmark 35.000 matched/s hoặc soak 30–60 phút trước khi chốt cấu hình production. Commit vẫn gắn với flush 5 phút; 30.000 record cuối đã xử lý nhưng chưa commit khi process kết thúc, nên đây là vấn đề tiếp theo cần tách khỏi chu kỳ publish.

Artifact:

- `data/benchmark-results/congestion-direct-compact-20260814-160000-result.json`
- `data/benchmark-results/congestion-direct-compact-20260814-160000-cadvisor.jsonl`
- `data/benchmark-results/congestion-direct-compact-20260814-160000-cadvisor-errors.jsonl`
