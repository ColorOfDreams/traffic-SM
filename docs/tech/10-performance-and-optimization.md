# Performance, bottleneck và tối ưu congestion

Ngày đo và cập nhật: **14/08/2026**. Đây là báo cáo kỹ thuật hiện hành cho capacity của kiến trúc congestion rolling lookback 5 phút.

## 1. Kết luận điều hành

- Full pipeline chưa giữ được `10.000 GPS point/s`: backlog tăng trước `gps.matched`, bottleneck quan sát được nằm ở map matching/GraphHopper.
- Khi bỏ qua upstream và cấp trực tiếp `10.000 MatchedObservation/s`, congestion consume/use đủ 6 triệu observation trong 10 phút, không lỗi flush hoặc Tile38.
- Bản congestion ban đầu đạt throughput nhưng peak working set `3.783,29 MiB`; nguyên nhân chính là lưu mỗi timestamp hai lần và dùng map lồng theo từng tài xế.
- Sau tối ưu representation, peak working set còn `1.411,38 MiB`, giảm `62,69%`; CPU và flush latency cũng giảm, output không đổi.
- Chưa được suy ra capacity `35.000 matched point/s`, chưa có soak 30–60 phút và chưa có replay production để đo coverage/accuracy.

Hai ranh giới đo phải được hiểu độc lập:

```text
Full pipeline:
HTTP → gps.raw.v2 → GraphHopper/map matching → gps.matched.v2 → congestion → Tile38

Direct congestion:
synthetic valid MatchedObservation → topic/group riêng → congestion → Tile38 test
```

Direct pass không chứng minh HTTP/map matching pass. Full-pipeline fail không có nghĩa congestion fail nếu congestion chưa từng nhận đủ target input.

## 2. Full pipeline — phát 10.000 GPS point/s

Run:

```text
run_id              = gps-10000-20260814-082121.856447130
driver_count        = 10.000
duration target     = 900s
requests_per_minute = 60
bike_percent        = 50
expected_points     = 9.000.000
```

Snapshot đầu:

| Stage | Counter |
|---|---:|
| GPS published | 1.430.000 |
| Raw consumed | 607.333 |
| Match observations | 556.123 |
| Congestion consumed | 547.037 |

Backlog proxy trước matching:

```text
1.430.000 - 607.333 = 822.667 event
```

Khoảng cách match → congestion chỉ `9.086` observation. Snapshot tiếp theo cho thấy backlog raw tăng lên `954.497`, trong khi khoảng cách match → congestion là `10.152`. Vì vậy bottleneck quan sát được là map matching/GraphHopper, không phải congestion.

Tick congestion đầu tiên trong full pipeline vẫn thành công:

| Metric | Giá trị |
|---|---:|
| Flush | 4 worker boundary |
| Flush failed | 0 |
| Bucket flushed | 2.191 |
| Records committed | 933.022 |
| Tile38 update/missing/failed | 2.191 / 0 / 0 |
| Flush avg/max | 7.025 / 7.267 ms |

Kết luận: run này hữu ích để tìm bottleneck toàn pipeline, nhưng không phải phép đo capacity 10k/s của congestion vì upstream không cấp đủ matched observation.

## 3. Direct baseline — 50.000 tài xế, 10.000 matched/s

Hợp đồng tải:

| Thuộc tính | Giá trị |
|---|---:|
| Identity | 50.000 tài xế |
| Car / bike | 25.000 / 25.000 |
| Chu kỳ mỗi tài xế | 1 observation / 5 giây |
| Tổng tải | 10.000 observation/s |
| Thời lượng | 600 giây |
| Tổng message | 6.000.000 |
| Segment thật | 5.000 traversal từ Tile38 test |
| Worker | 4 |
| Window / update | 300s / 300s |
| Ratio giả lập | `v/vff = 0,6` |

Run baseline: `congestion-direct-20260814-154100`.

| Metric | Giá trị |
|---|---:|
| Produced / failed | 6.000.000 / 0 |
| Consumed / used | 6.000.000 / 6.000.000 |
| Slow producer tick | 0 |
| Producer tick max | 278,11 ms |
| Flush / failed | 8 / 0 |
| Flush latency avg/max | 2.290,25 / 2.531,05 ms |
| Tile38 update/missing/failed | 10.000 / 0 / 0 |
| Records committed | 5.970.000 |
| Working set peak congestion | 3.783,29 MiB |
| CPU congestion avg/max mẫu 5s | 34,86% / 173,00% |

Throughput đạt nhưng RAM là rủi ro chính.

## 4. Nguyên nhân RAM cao

Representation cũ:

```text
segment
→ vehicle_type
  → driver_id
    → []{speed float64, recorded_at time.Time}
    → map[recorded_at_unix_nano]struct{}
```

Mỗi sample vừa nằm trong slice, vừa có timestamp trong hash map. `time.Time` lớn hơn `int64`, còn mỗi driver/segment tạo thêm map allocation, bucket và pointer. Trong run dense, mỗi segment có 300 car driver + 300 bike driver tại boundary 5 phút, làm số quan hệ segment-driver và overhead map rất lớn.

RAM quan sát của baseline tăng theo cửa sổ:

```text
~1 phút   578 MiB
~3 phút 1.011 MiB
~5 phút 1.998 MiB
~8 phút 3.347 MiB
peak     3.783 MiB
```

Prune cũ còn tái tạo timestamp map cho từng driver, tạo thêm allocation và áp lực GC.

## 5. Tối ưu đã triển khai

Representation mới:

```text
segment
→ vehicle_type
  → driver_id
    → sorted []{speed float64, recorded_at_unix_nano int64}
```

Xử lý:

1. Timestamp tăng dần đi fast append O(1), là đường chạy phổ biến của GPS.
2. Timestamp cũ/out-of-order dùng binary search để tìm vị trí.
3. Timestamp đã có bị loại ngay trên slice; không cần `seenByDriver` map.
4. Prune so sánh `int64` với cutoff và compact slice tại chỗ.
5. Median vẫn đọc cùng tập speed; rolling lookback và khóa chống trùng không đổi.

Không đổi:

- `MatchedObservation` hoặc Kafka schema.
- Khóa `(graph_version, traversal_key, vehicle_type, driver_id, recorded_at)`.
- Rolling lookback theo `recorded_at`.
- Median từng driver rồi median driver ratio.
- Ngưỡng 5 driver, car/bike, fallback, API và Tile38 schema.

Trade-off: chèn event out-of-order cần dịch phần sau của slice, O(n). Nếu production có tỷ lệ out-of-order cao, phải đo riêng trước khi tăng tải.

## 6. Benchmark A/B sau tối ưu

Run tối ưu: `congestion-direct-compact-20260814-160000`. Input và môi trường cô lập giống baseline.

| Metric | Baseline | Tối ưu | Thay đổi |
|---|---:|---:|---:|
| Produced / consumed / used | 6M / 6M / 6M | 6M / 6M / 6M | Không đổi |
| Produce failed / slow tick | 0 / 0 | 0 / 0 | Không đổi |
| Producer tick max | 278,11 ms | 233,54 ms | -16,03% |
| Working set peak congestion | 3.783,29 MiB | 1.411,38 MiB | **-62,69%** |
| CPU congestion average | 34,86% | 26,80% | -23,12% |
| CPU max mẫu 5s | 173,00% | 103,44% | -40,21% |
| Flush latency average | 2.290,25 ms | 1.763,46 ms | -23,00% |
| Flush latency max | 2.531,05 ms | 1.911,54 ms | -24,48% |
| Flush / failed | 8 / 0 | 8 / 0 | Không đổi |
| Tile38 update/missing/failed | 10.000 / 0 / 0 | 10.000 / 0 / 0 | Không đổi |
| Records committed | 5.970.000 | 5.970.000 | Không đổi |

Tiết kiệm peak working set: `2.371,91 MiB`. Collector tối ưu có 115 mẫu congestion, chu kỳ 5 giây và không có lỗi lấy mẫu.

## 7. Kiểm tra tính đúng của output

Edge Tile38 kiểm tra sau cả hai run có cùng kết quả:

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

Unit test bao phủ duplicate timestamp, out-of-order insertion, prune, median, car/bike độc lập và fallback. `go test ./...` pass sau thay đổi.

Đây là kiểm tra deterministic bằng dữ liệu synthetic, chưa thay thế accuracy validation với ground truth thực.

## 8. Ý nghĩa với 222.000 segment và 35.000 point/s

Benchmark direct dùng 5.000 segment nóng:

```text
10.000 point/s × 300s / 5.000 segment = 600 observation/segment/window
```

Tức khoảng 300 car + 300 bike driver/segment trong fixture. Đây là dense stress, cao hơn giả định nghiệp vụ 15–30 tài xế trên đa số segment.

Nếu rải đều 10.000 point/s trên 222.000 segment:

```text
10.000 × 300 / 222.000 ≈ 13,5 observation/segment/window trước khi chia car/bike
```

Nhiều segment sẽ không đủ 5 driver cho từng loại. Production thực tế là long-tail: ít đường rất nóng và nhiều đường lạnh. Vì vậy cần benchmark phân bố long-tail và replay production, không dùng uniform distribution để kết luận coverage.

Ngoại suy thô peak congestion sau tối ưu từ 10k lên 35k/s là khoảng `1.411 × 3,5 ≈ 4,9 GiB`, nhưng đây không phải capacity guarantee. GC, số quan hệ segment-driver, out-of-order, Kafka và Tile38 làm scaling phi tuyến.

## 9. Vấn đề còn lại và thứ tự tối ưu

1. **Kafka commit gắn với flush 5 phút.** Cả hai run consume đủ 6 triệu nhưng chỉ commit 5,97 triệu khi process kết thúc; 30.000 record cuối đã xử lý nhưng chưa commit. Nếu crash trước boundary, recovery có thể đọc lại gần một cửa sổ. Cần thiết kế commit thường xuyên hơn mà vẫn bảo đảm replay/idempotency.
2. **Soak/heap plateau.** Hai window chưa chứng minh heap ổn định lâu dài. Cần 30–60 phút cùng heap/GC profile.
3. **35.000 matched/s.** Phải chạy thật, không suy tuyến tính từ 10k/s.
4. **Phân bố long-tail 222k segment.** Cần fixture hot/warm/cold và báo coverage car/bike.
5. **Map matching full pipeline.** GraphHopper/matching là bottleneck trước congestion tại 10k GPS/s; tối ưu congestion không giải quyết ingress toàn pipeline.
6. **Flush đồng bộ.** Worker hiện dừng poll trong lúc tính/ghi Tile38. Với nhiều active segment hơn, cân nhắc swap snapshot và flush bất đồng bộ/bounded writer pool.
7. **Accuracy.** Cần ground truth cùng segment/time để đo speed error, ratio error, confusion matrix, detection delay và flicker.

## 10. Artifact và tái hiện

Baseline:

- `data/benchmark-results/congestion-direct-20260814-154100-result.json`
- `data/benchmark-results/congestion-direct-20260814-154100-cadvisor.jsonl`
- `data/benchmark-results/congestion-direct-20260814-154100-cadvisor-errors.jsonl`

Tối ưu:

- `data/benchmark-results/congestion-direct-compact-20260814-160000-result.json`
- `data/benchmark-results/congestion-direct-compact-20260814-160000-cadvisor.jsonl`
- `data/benchmark-results/congestion-direct-compact-20260814-160000-cadvisor-errors.jsonl`

Generator: `services/location-service/cmd/congestion-load`. Quy trình chạy chi tiết nằm trong `docs/performance.md`; báo cáo này là bản tổng hợp trong `docs/tech`.
