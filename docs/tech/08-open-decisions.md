# Quyết định kiến trúc và việc còn phải đo

Ngày cập nhật: 17/08/2026.

## Đã chốt và đã triển khai

- Tumbling event-time window 5 phút, grace 90 giây, final-only.
- Car và bike là hai measurement độc lập; mỗi loại cần ít nhất 5 driver phân biệt.
- Congestion dùng một accumulator cho mỗi segment/type/window với `weighted_ratio_sum` và `total_weight`, driver exact đến 20 rồi HLL 256 register, Bloom filter 8192 bit/4 hash.
- Observation mới có trọng số thời gian cao hơn, từ gần 1 đến gần 2 theo chính `recorded_at`; kết quả là time-weighted average ratio.
- Score là `1-ratio`; số driver chỉ quyết định sufficiency với ngưỡng tối thiểu 5.
- Không còn median/speed slice theo từng driver, `SegmentVisit`, personal-stop hoặc shared-delay trong congestion worker.
- TripGate xử lý pickup/dropoff có tín hiệu lifecycle trước map matching và lưu phase trong compacted topic `driver.trip-gate.v1`.
- Dừng trong chuyến được giữ tối đa 60 giây; có chuyển động lại thì phát buffer để bảo toàn đèn đỏ/ùn tắc.
- Fallback car/bike độc lập: giữ 6 phút, sau đó hạ một bậc mỗi 3 phút đến `FREE`.
- Offset congestion chỉ commit sau khi Tile38 flush thành công; pending offset chỉ giữ giá trị lớn nhất theo topic-partition.

## Chưa chốt hoặc chưa được chứng minh

### OD-01 — Coverage của ngưỡng 5 driver

Chưa có replay production theo thành phố, road class, loại xe và khung giờ. Cần đo tỷ lệ segment đủ dữ liệu, thời gian từ khi bắt đầu window đến khi đủ mẫu và độ lệch giữa car/bike.

### OD-02 — Accuracy của score và ngưỡng trạng thái

Cần ground truth cùng traversal/time để đo sai số speed/ratio, confusion matrix, detection delay và flicker quanh các ngưỡng `0.30`, `0.50`, `0.80`. Chỉ thêm hysteresis khi dữ liệu cho thấy status rung đáng kể.

### OD-03 — Tác động của phép xấp xỉ

Driver count trên 20 dùng HLL và dedup dùng Bloom. Cần benchmark sai số thực tế, false-positive và đối chiếu time-weighted average với phép tính exact theo từng observation.

### OD-04 — Nhiều sample từ cùng driver

Một driver có thể đóng góp nhiều sample trong 5 phút, trong khi distinct driver chỉ kiểm tra sufficiency. Cần replay để xác nhận driver có tần suất gửi cao không làm lệch ratio; nếu có, thiết kế cap/per-driver aggregate phải là một thay đổi thuật toán riêng.

### OD-05 — Capacity hiện tại

Số đo 6 triệu observation/10 phút và peak working set khoảng 1.411 MiB là artifact của implementation compact slice/median trước đây. Nó không chứng minh capacity của accumulator/HLL/Bloom hiện tại. Cần benchmark lại 10k rồi 35k matched/s, soak 30–60 phút và fixture long-tail.

Full pipeline trước đây tạo backlog ở map matching/GraphHopper tại 10k GPS/s. Capacity congestion và capacity end-to-end phải được báo cáo riêng.

### OD-06 — Chu kỳ commit và recovery

Matcher và congestion đều dùng safe commit frontier nên crash sẽ replay phần dữ liệu còn nằm trong RAM. TripGate dựng lại state khi raw replay chồng lên checkpoint. Pipeline vẫn chưa transactional exactly-once giữa Kafka, GraphHopper và Tile38; cần kiểm chứng crash/rebalance bằng Kafka thật và định lượng lượng replay tối đa.

### OD-07 — Dwell không có ONLINE

TripGate chỉ loại pickup/dropoff chắc chắn khi nhận `ONLINE`. Không được loại chỉ vì nhiều xe đứng và một vài xe chạy, vì đèn đỏ cho phép rẽ có cùng hình thái. Nếu cần cải thiện, phải đánh giá tín hiệu map/POI/light phase hoặc mô hình có ground truth.

### OD-08 — Lưu lịch sử traffic

Tile38 chỉ giữ latest snapshot. Nếu routing/analytics cần lịch sử, phải chốt schema, retention, partition key, khả năng replay và storage riêng; không mở rộng Tile38 thành event store.

### OD-09 — Production security

Container đã harden ở mức capability/filesystem, nhưng HTTP API chưa có auth/rate limit rõ ràng. Trước khi expose phải chốt trusted network/API gateway, authentication, authorization và secret management.

## Runtime contract

| Hạng mục | Giá trị hiện tại |
|---|---|
| Window / publish | 300s tumbling / final sau grace 90s |
| Accumulator | một state cho mỗi segment/type/window |
| Ngưỡng | 5 distinct driver cho từng car/bike |
| Driver counter | exact `<=20`, HLL khi `>20` |
| Time weight | gần 1 → gần 2 theo độ mới |
| Fallback | 6 phút, rồi 3 phút/bậc |
| Aggregation method | `5m_event_time_weighted_ratio_average` |
