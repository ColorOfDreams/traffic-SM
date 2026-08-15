# Congestion runtime — rolling lookback 5 phút

## 1. Input

Worker đọc Kafka `gps.matched.v2`, consumer group `location-congestion-matched-v2`, với khóa tổng hợp:

```text
congestion_key = graph_version + traversal_key
```

Observation chỉ được dùng khi `matched=true`, `traffic_eligible=true`, `speed_observation_candidate=true`, `status=IN TRIP`, loại xe là `car` hoặc `bike`, có `traversal_key`, speed hợp lệ và road class có reference speed. Candidate speed yêu cầu GPS nguồn có `horizontal_acc <20m`, `speed_acc <=5m/s` và speed trong `0–120 km/h`. Bản ghi trùng `(segment, vehicle_type, driver_id, recorded_at)` bị loại.

## 2. Cửa sổ và lịch tính

Worker nhận Kafka liên tục. Tại mỗi mốc update cách nhau 5 phút:

```text
window_start = update_time - 5 phút
window_end   = update_time
giữ observation có recorded_at >= window_start
```

Đây là rolling lookback theo thời điểm worker tính, không phải tumbling event-time window. Với `window=update_interval=300s`, các lần chạy bình thường không tạo nhịp publish chồng lấn 60 giây như kiến trúc cũ.

## 3. Tổng hợp theo driver

Trong từng `(segment, vehicle_type, driver_id)`:

```text
driver_median_speed = median(speed_mps)
driver_ratio = clamp(driver_median_speed / vehicle_reference_speed, 0, 1)
```

Một driver có một phiếu, bất kể gửi bao nhiêu GPS point. Kết quả chung:

```text
vehicle_ratio = median(driver_ratio của các driver cùng vehicle_type)
vehicle_score = 1 - vehicle_ratio
```

## 4. Điều kiện đủ dữ liệu

Measurement của mỗi vehicle type hợp lệ độc lập khi có:

```text
distinct_vehicle_driver_count >= 5
```

Car đủ có thể publish dù bike thiếu và ngược lại. Loại thiếu không công bố measurement mới, ghi `{type}_data_sufficient=0` cho state đã có và áp dụng fallback riêng từ lần đủ dữ liệu gần nhất.

## 5. Phân loại và publish

| `vehicle_ratio` | Trạng thái |
|---:|---|
| `>= 0.7` | `FREE` |
| `>= 0.5` và `< 0.7` | `MODERATE` |
| `>= 0.2` và `< 0.5` | `SLOW` |
| `< 0.2` | `CONGESTED` |

Kết quả đủ dữ liệu của từng loại được publish trực tiếp mỗi 5 phút. State machine và trạng thái overall đã bị bỏ; các field chung cũ được dọn khi worker ghi lại edge.

## 6. Fallback độc lập

Fallback được kiểm tra mỗi phút, không chờ lần tính congestion 5 phút tiếp theo:

```text
0:00–5:59 → giữ nguyên
6:00       → hạ một bậc
9:00       → hạ thêm một bậc
12:00      → hạ thêm một bậc nếu có thể
```

Ví dụ: `CONGESTED → SLOW → MODERATE → FREE`. Số bước được suy từ elapsed time nên scheduler bỏ lỡ tick vẫn bắt kịp đúng trạng thái. `FREE` với `data_sufficient=0` là fallback, không phải bằng chứng vừa đo được đường thông thoáng.

## 7. Output Tile38

Khi đủ dữ liệu, worker ghi các nhóm field chính:

```text
{type}_traffic_status, {type}_raw_traffic_status, {type}_data_sufficient=1
{type}_ratio, {type}_score, {type}_sample_count, {type}_driver_count
window_started_at, window_ended_at
window_seconds=300, update_interval_seconds=300
last_sufficient_at, fallback_step=0, updated_at
```

Khi thiếu dữ liệu, worker giữ snapshot và ghi `data_sufficient=0`, `last_sufficient_at`, `fallback_step`, `fallback_initial_delay_seconds=360`, `fallback_step_interval_seconds=180`.

## 8. Kafka offset và bộ nhớ

Dữ liệu tổng hợp vẫn nằm trong bucket RAM cho lookback 5 phút. Mỗi driver giữ một sorted slice compact `{speed float64, recordedAtUnixNano int64}`. Timestamp tăng dần được append O(1); event out-of-order dùng binary search; timestamp trùng bị loại ngay trên slice. Không còn `seenByDriver → map[timestamp]struct{}` và không còn `time.Time` trong từng sample.

Prune so sánh trực tiếp UnixNano và compact slice tại chỗ. Benchmark 6 triệu observation cho thấy peak working set giảm từ `3.783,29 MiB` xuống `1.411,38 MiB` (`-62,69%`) mà output không đổi. Xem [10-performance-and-optimization.md](10-performance-and-optimization.md).

Phần chờ commit Kafka chỉ giữ record có offset lớn nhất của từng topic-partition, thay vì giữ con trỏ của mọi record trong 5 phút. Metric committed vẫn đếm tổng số record đã nhận. Offset vẫn chỉ commit trong flush; đây là quyết định mở vì có thể phải replay gần một cửa sổ khi worker dừng trước boundary.

## 9. Bất biến và kiểm chứng

- Mẫu cũ hơn `update_time - 5 phút` không tham gia measurement.
- Một driver có một ratio trên mỗi segment/type tại lần tính.
- Một loại xe thiếu 5 driver không ngăn loại còn lại tạo measurement.
- State và fallback car/bike không được ghi đè lẫn nhau.
- Kết quả đủ dữ liệu đổi trực tiếp, không qua candidate state.
- Fallback phải đúng tại `5:59`, `6:00`, `8:59`, `9:00`, `12:00`.
- `go test ./...` kiểm chứng logic; direct benchmark đã chứng minh 10.000 matched point/s trong 10 phút. Replay production và benchmark 35.000 matched point/s vẫn cần cho coverage, accuracy, Kafka lag, CPU, GC và peak RAM.
