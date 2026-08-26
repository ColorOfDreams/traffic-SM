# Congestion 5 phút

## Luồng dữ liệu

```text
Kafka gps.matched.v2
→ validate MatchedObservation
→ group theo graph_version + traversal_key + vehicle_type
→ xác định tumbling event-time window 5 phút
→ aggregate trực tiếp vào accumulator của window
→ chờ grace 90 giây
→ time-weighted average của speed ratio
→ distinct driver kiểm tra đủ dữ liệu
→ phân loại car/bike độc lập
→ cập nhật snapshot Tile38
→ commit Kafka offset
```

`traversal_key` là directed edge. Hai chiều đường, `car` và `bike` được tính độc lập.

## Input contract

Observation chỉ tham gia khi:

```text
matched = true
traffic_eligible = true
speed_observation_candidate = true
status = IN TRIP
vehicle_type ∈ {car, bike}
traversal_key != null
speed ∈ [0, 33.333...] m/s
road_class có reference speed
```

`OFFLINE` bị loại từ ingestion. `ONLINE` chỉ là lifecycle control cho TripGate và không vào GraphHopper/congestion. TripGate loại stop trước map matching khi có bằng chứng chuyển sang `ONLINE`; congestion worker không tự loại observation chỉ vì một số xe đứng trong khi xe khác vẫn chạy, do tín hiệu này cũng có thể là đèn đỏ cho phép rẽ.

Khóa aggregate là `(graph_version, traversal_key, vehicle_type)`. `recorded_at` là event-time UTC và `speed` dùng đơn vị m/s.

## Trạng thái trong RAM

Mỗi vehicle/window không giữ speed array theo driver. Nó giữ đúng một accumulator gồm:

- `weighted_ratio_sum`.
- `total_weight`.
- `sample_count`.
- Danh sách hash cố định để đếm chính xác tối đa 20 driver, sau đó dùng HyperLogLog 256 register.
- Bloom filter 8192 bit để chống trùng `(driver_id, recorded_at)` với bộ nhớ cố định.

Trong grace period có thể đồng thời tồn tại hai accumulator cho một segment/type: window đang chờ final và window hiện tại. Accumulator đã final và ghi Tile38 thành công bị xóa.

Không còn histogram, median từng driver, `personal stop` hay `shared delay` trong congestion worker. Một tài xế gửi nhiều observation sẽ đóng góp nhiều mẫu vào average; distinct driver chỉ quyết định dữ liệu có đủ điều kiện công bố hay không.

## Công thức

Với mỗi observation:

```text
ratio = clamp(speed / reference_speed, 0, 1)
```

Mỗi observation dùng trọng số theo chính `recorded_at`:

```text
time_weight = 1 + clamp((recorded_at - window_start) / 300s, 0, 1)
```

Observation đầu window có trọng số gần `1`, observation cuối window gần `2`. Mỗi observation cộng trực tiếp:

```text
weighted_ratio_sum += ratio × time_weight
total_weight       += time_weight

measured_ratio = weighted_ratio_sum / total_weight
score          = 1 - measured_ratio
```

Trọng số duy nhất trong phép average là thời gian. `driver_count` không nhân vào `score` và không làm thay đổi severity. Distinct driver được đếm chính xác đến 20 trong accumulator; trên ngưỡng đó dùng ước lượng HLL.

`current_speed = measured_ratio × reference_speed`.

## Đủ dữ liệu và phân loại

Mỗi vehicle type chỉ công bố measurement mới khi:

```text
driver_count >= 5
```

Ngưỡng áp dụng trên `score = 1 - measured_ratio`:

| Score | Status |
|---:|---|
| `<= 0.30` | `FREE` |
| `> 0.30` và `<= 0.50` | `MODERATE` |
| `> 0.50` và `<= 0.80` | `SLOW` |
| `> 0.80` | `CONGESTED` |

Ví dụ mọi xe đều đứng: khi đủ ít nhất 5 driver, `measured_ratio=0`, `score=1` và status là `CONGESTED`. Nhiều driver hơn làm bằng chứng mạnh hơn nhưng không thay đổi status.

## Rolling window, publish và fallback

Worker đọc Kafka liên tục và final theo mốc event-time cộng grace 90 giây:

```text
window_id    = floor(recorded_at / 5 phút)
window_end   = window_start + 5 phút
final_at     = window_end + 90 giây
```

Observation đến trong grace vẫn được cộng vào window gốc. Observation của window đã final bị bỏ, không chuyển sang window sau. Kafka safe-offset frontier luôn nằm trước observation đầu tiên của accumulator chưa final; restart sẽ replay để dựng lại state RAM còn mở.

Khi một vehicle type không còn đủ 5 driver, state gần nhất được đánh dấu `data_sufficient=0`. Fallback được kiểm tra mỗi phút: giữ nguyên đến `5:59`, hạ một bậc ở phút 6, rồi hạ tiếp mỗi 3 phút cho tới `FREE`. Car và bike fallback độc lập.

## Output Tile38

Hợp đồng field hiện có được giữ nguyên:

```text
{type}_traffic_status, {type}_raw_traffic_status
{type}_data_sufficient
{type}_current_speed, {type}_reference_speed
{type}_ratio, {type}_score
{type}_sample_count, {type}_driver_count
window_started_at, window_ended_at
window_seconds=300, update_interval_seconds=300
aggregation_method=5m_event_time_weighted_ratio_average
last_sufficient_at, fallback_step, updated_at
```

## Giới hạn và kiểm chứng

- `driver_count` chính xác đến 20 và là ước lượng HLL khi lớn hơn 20.
- Bloom filter có xác suất false-positive nhỏ: trong bucket quá đông, một observation hợp lệ có thể bị xem là trùng. Kafka replay sau restart không nhân đôi state vì aggregate RAM được dựng lại từ đầu.
- Không có luật riêng phân biệt bệnh viện với đèn đỏ khi cả hai vẫn là `IN TRIP`; cần replay thực tế trước khi thêm POI hoặc traversal theo hướng rẽ.
- Cần đo coverage đủ 5 driver, sai số HLL, status confusion matrix, peak RAM/CPU/GC, Kafka lag và Tile38 latency dưới tải thật.

Unit test bao phủ time-weighted average, severity không phụ thuộc driver count, rolling prune, car/bike độc lập, minimum driver, fallback và hợp đồng Tile38.
