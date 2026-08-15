# Congestion 5 phút

## 1. Mục tiêu

Congestion đo mức chậm của tài xế trên từng directed segment so với reference speed. Producer ưu tiên tín hiệu ổn định cho routing/ETA bên ngoài, nên chỉ tính và công bố tối đa một lần mỗi 5 phút.

## 2. Luồng dữ liệu

```text
Kafka gps.matched.v2
→ validate và deduplicate
→ group theo graph_version + traversal_key + vehicle_type + driver_id
→ giữ observation trong 5 phút gần nhất
→ median speed từng driver
→ normalize theo reference speed
→ với từng loại xe: kiểm tra tối thiểu 5 driver
→ median driver ratio riêng cho car/bike
→ phân loại và fallback từng loại độc lập
→ cập nhật snapshot Tile38
```

`traversal_key` là directed edge; hai chiều đường được tính độc lập.

## 3. Input contract

Observation chỉ tham gia khi:

```text
matched = true
traffic_eligible = true
speed_observation_candidate = true
status = IN TRIP
vehicle_type ∈ {car, bike}
traversal_key != null
speed_mps và reference speed hợp lệ
```

GPS chất lượng thấp vẫn được map matching để giữ continuity của trace, nhưng speed không được tính congestion. Candidate speed yêu cầu `horizontal_acc <20m`, có `speed_acc <=5m/s` và speed trong `0–120 km/h`; speed ngoài miền này thành `null`. `speed=0` vẫn hợp lệ vì có thể là tín hiệu dừng thực.

Khóa chống trùng logic là `(graph_version, traversal_key, vehicle_type, driver_id, recorded_at)`.

## 4. Rolling lookback và nhịp tính

Worker đọc Kafka liên tục. Mỗi 5 phút, worker lấy thời điểm tính làm `window_ended_at`, đặt `window_started_at = window_ended_at - 5 phút`, loại mẫu cũ hơn mốc này rồi tổng hợp phần còn lại.

Đây là rolling lookback theo thời điểm tính, không phải tumbling event-time window. `recorded_at` quyết định mẫu còn nằm trong lookback hay không; lịch publish do worker điều khiển.

## 5. Median theo driver

```text
driver_median_speed = median(valid speed_mps của driver)
driver_ratio = clamp(driver_median_speed / vehicle_reference_speed, 0, 1)
vehicle_ratio = median(driver_ratio của các driver cùng vehicle_type)
vehicle_score = 1 - vehicle_ratio
```

Mỗi driver chỉ có một phiếu. Gửi nhiều GPS point hơn không làm tăng trọng số.

## 6. Điều kiện đủ dữ liệu

Measurement của từng loại xe hợp lệ độc lập khi có:

```text
vehicle_driver_count >= 5
```

Car đủ 5 driver có thể publish dù bike thiếu, và ngược lại. Loại xe thiếu dữ liệu giữ state cũ, được đánh dấu `data_sufficient=0` và chuyển sang fallback riêng.

Tổng tải 35.000 GPS point/s không chứng minh mọi segment đều đạt ngưỡng. Coverage phải được đo bằng replay matched data theo thành phố, road class, khung giờ và loại xe.

## 7. Trạng thái

| Ratio | Status |
|---:|---|
| `>= 0.7` | `FREE` |
| `>= 0.5` và `< 0.7` | `MODERATE` |
| `>= 0.2` và `< 0.5` | `SLOW` |
| `< 0.2` | `CONGESTED` |

State machine xác nhận hai tick đã bị bỏ. Mỗi kết quả car/bike đủ dữ liệu được publish trực tiếp tại tick 5 phút. Không còn trạng thái overall trộn hai loại xe.

## 8. Fallback

Fallback được scheduler riêng kiểm tra mỗi phút:

```text
0:00–5:59 → giữ trạng thái đủ dữ liệu gần nhất
6:00       → hạ một bậc
9:00       → hạ thêm một bậc
12:00      → hạ thêm một bậc nếu có thể
```

Ví dụ cho từng loại xe: `CONGESTED → SLOW → MODERATE → FREE`. `FREE` với `data_sufficient=0` là trạng thái fallback, không phải một measurement mới chứng minh đường thông thoáng. Fallback của bike không thay đổi state car và ngược lại.

## 9. Output Tile38

Đủ dữ liệu:

```text
car_traffic_status hoặc bike_traffic_status
{type}_raw_traffic_status, {type}_data_sufficient=1
{type}_ratio, {type}_score, {type}_sample_count, {type}_driver_count
window_started_at, window_ended_at
window_seconds=300, update_interval_seconds=300
last_sufficient_at, fallback_step=0, updated_at
```

Các field overall/candidate cũ được dọn khi worker ghi lại edge. Traffic API chỉ đọc prefix của `vehicle_type` được yêu cầu. Loại thiếu dữ liệu giữ `{type}_traffic_status`, `{type}_data_sufficient=0`, `{type}_last_sufficient_at` và `{type}_fallback_step`; delay chung là `360s`, step interval `180s`.

## 10. Chịu tải

Bucket speed sample vẫn nằm trong RAM trong lookback 5 phút. Representation hiện tại được tối ưu nhưng không thay đổi rolling-window hay kết quả:

```text
Trước:
samplesByDriver[driver] → []{float64 speed, time.Time recordedAt}
seenByDriver[driver]    → map[unix_nano]struct{}

Sau:
samplesByDriver[driver] → []{float64 speed, int64 recordedAtUnixNano}
```

Timestamp của mỗi driver được giữ theo thứ tự. Trường hợp phổ biến timestamp tăng dần dùng fast append. Dữ liệu out-of-order được chèn bằng binary search; timestamp trùng bị loại tại chính slice nên không cần hash map thứ hai. Prune 5 phút so sánh trực tiếp `int64` và compact slice tại chỗ.

Thay đổi này giữ nguyên khóa chống trùng, hỗ trợ out-of-order, median và schema Tile38. Payload một sample giảm từ `float64 + time.Time` xuống hai số 64-bit, đồng thời loại bỏ allocation/map entry timestamp theo từng tài xế. Benchmark 6 triệu observation giảm peak working set `62,69%`, từ `3.783,29 MiB` xuống `1.411,38 MiB`.

Trade-off: chèn một timestamp cũ cần dịch phần sau của slice, O(n). Trace GPS bình thường gần như tăng dần nên đi fast path O(1); nếu upstream tạo lượng out-of-order lớn cần đo riêng metric và CPU.

Phần Kafka chờ commit chỉ giữ record có offset cao nhất trên mỗi topic-partition, trong khi metric vẫn đếm tổng record đã xử lý. Điều này loại bỏ phần tăng RAM tuyến tính do giữ mọi con trỏ Kafka suốt 5 phút.

## 11. Kiểm chứng

Unit test bao phủ rolling prune 5 phút, ngưỡng 5 driver độc lập, median theo driver, car đủ/bike thiếu, fallback không ghi đè chéo, các mốc `5:59/6:00/8:59/9:00/12:00` và offset Kafka theo partition.

Trước production vẫn phải replay/dry-run để báo:

- Tổng observation đọc, hợp lệ, trùng và được dùng.
- Coverage đủ/thiếu 5 driver cho từng vehicle type theo segment và khung giờ.
- Sai số speed/ratio và confusion matrix status so với ground truth.
- Kafka lag, peak RAM, CPU, GC, Tile38 latency/failure.
- Độ ổn định trạng thái giữa các lần publish 5 phút.
