# Performance và tối ưu congestion

Ngày cập nhật: 17/08/2026.

## 1. Kết luận hiện tại

- Congestion worker hiện dùng aggregate O(1) theo observation: `weighted_ratio_sum`, `total_weight`, exact/HLL driver counter và Bloom dedup trong một event-time accumulator.
- RAM không còn tăng theo toàn bộ speed sample hay map lồng theo từng driver; state tỷ lệ với segment active × vehicle type × tối đa hai window trong grace.
- Cửa sổ và nhịp publish mặc định đều là 5 phút.
- Chưa có benchmark live của implementation aggregate hiện tại, nên chưa chốt capacity 10k hoặc 35k matched observation/s.
- Full pipeline từng có bottleneck ở map matching/GraphHopper trước khi congestion nhận đủ tải.

## 2. Hai ranh giới benchmark phải tách riêng

```text
Full pipeline:
HTTP → gps.raw.v2 → TripGate → GraphHopper/map matching
     → gps.matched.v2 → congestion → Tile38

Direct congestion:
synthetic valid MatchedObservation → topic/group riêng
     → congestion → Tile38 test
```

Direct congestion pass không chứng minh ingestion/map matching pass. Full pipeline fail cũng không chứng minh congestion fail nếu matched input chưa đạt target.

## 3. Representation runtime

```text
(graph_version, traversal_key, vehicle_type, window_id)
└── một accumulator
    ├── weighted_ratio_sum + total_weight + sample_count
    ├── exact drivers đến 20 hoặc HLL[256]
    ├── Bloom filter 8192 bit / 4 hash
    └── first source offset + event-time window boundary
```

Mỗi observation hợp lệ thực hiện:

1. tìm reference speed và tính ratio;
2. kiểm tra Bloom cho `(driver_id, recorded_at)`;
3. cộng `ratio × time_weight` và `time_weight` vào accumulator;
4. cập nhật exact/HLL driver counter;
5. tăng sample count.

Khi hết grace 90 giây, flush đọc trực tiếp accumulator đã hoàn chỉnh, tính weighted average và `score=1-ratio`. Sau Tile38 thành công, accumulator final bị xóa và Kafka commit tiến tới safe frontier.

Trade-off:

- driver count trên 20 là ước lượng HLL;
- Bloom có false-positive nhỏ;
- trong grace có thể tồn tại hai accumulator cho một segment/type;
- nhiều observation của cùng driver vẫn có nhiều phiếu trong average.

## 4. Kết quả lịch sử — không phải benchmark code hiện tại

Benchmark cũ dùng 50.000 driver, 5.000 traversal, 10.000 matched observation/s trong 600 giây, tổng 6 triệu message. Full direct run consume/use đủ 6 triệu, không lỗi Tile38. Sau tối ưu representation compact slice/median, peak working set giảm từ khoảng `3.783 MiB` xuống `1.411 MiB` (`-62,69%`).

Các con số trên thuộc thuật toán đã bị thay thế: sorted speed slice và median theo driver. Chúng chỉ chứng minh harness và workload lịch sử, không được dùng làm capacity guarantee cho accumulator/HLL/Bloom hiện tại.

Full-pipeline run ở 10.000 GPS/s từng cho thấy backlog lớn trước `gps.matched.v2`, trong khi khoảng cách matched → congestion nhỏ hơn nhiều. Bằng chứng đó xác định GraphHopper/map matching là bottleneck quan sát được của run cũ, không phải SLA vĩnh viễn.

Artifact lịch sử:

- `data/benchmark-results/congestion-direct-20260814-154100-result.json`;
- `data/benchmark-results/congestion-direct-compact-20260814-160000-result.json`;
- generator `services/location-service/cmd/congestion-load`;
- quy trình chi tiết ở [../performance.md](../performance.md).

## 5. Kế hoạch benchmark hiện tại

### Giai đoạn A — correctness nhỏ

- fixture deterministic cho average, time weight, exact→HLL, Bloom duplicate, pruning và fallback;
- so sánh output với phép tính exact ngoài worker;
- xác nhận car/bike độc lập và minimum 5 driver.

### Giai đoạn B — direct congestion

Chạy lần lượt 10k và 35k matched/s, ít nhất hai window; sau đó soak 30–60 phút. Báo cáo:

- produced / failed;
- consumed / valid / used / duplicate / dropped;
- Kafka lag và committed offset;
- active aggregate/bucket count;
- Tile38 updated / missing / failed;
- flush duration avg/p95/max;
- CPU, RSS, Go heap, GC pause và goroutine;
- output sample cho car/bike.

Pass chỉ khi producer giữ target, worker bắt kịp, heap đạt plateau, không có flush/Tile38 error và output đúng fixture.

### Giai đoạn C — full pipeline

Dùng cùng contract tải GPS nhưng đo riêng:

- HTTP accepted/rejected;
- raw publish và raw consumer lag;
- GraphHopper request latency/error/retry;
- matched output rate;
- matched consumer lag;
- congestion/Tile38 metrics.

Không lấy GPS input rate làm matched throughput nếu matcher đang backlog.

### Giai đoạn D — dữ liệu thực

Replay long-tail theo hot/warm/cold segment, thành phố, road class, car/bike và giờ cao/thấp điểm. Báo coverage, error so với ground truth, detection delay và status flicker.

## 6. Thứ tự tối ưu nếu benchmark không đạt

1. Xác định stage backlog bằng counter/lag trước khi sửa.
2. Với matcher: profile GraphHopper latency, batching, worker/partition alignment và replica utilization.
3. Với congestion CPU: profile hash/accumulator merge và allocation, không đổi công thức trước khi có bằng chứng.
4. Với congestion RAM: đo active key/bucket và heap profile; kiểm tra bucket prune/late events.
5. Với flush: cân nhắc snapshot swap và bounded Tile38 writer pool nếu synchronous flush chặn poll đáng kể.
6. Với replay: thiết kế checkpoint/commit riêng; không rút ngắn commit bằng cách làm mất quan hệ với successful Tile38 flush.

## 7. Giới hạn kết luận

Hiện chỉ có unit/static verification cho code mới. Chưa có bằng chứng production accuracy, 35k matched/s, soak heap plateau hay end-to-end 10k GPS/s. Các nội dung này là việc phải đo, không phải cam kết hệ thống.
