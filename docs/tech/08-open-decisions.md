# Architecture decisions và việc còn phải đo

Ngày cập nhật: 14/08/2026.

## Đã chốt và đã triển khai

- Producer ưu tiên tín hiệu ổn định vì routing/ETA là consumer bên ngoài phạm vi thay đổi.
- Worker giữ observation trong 5 phút gần nhất và tính tối đa mỗi 5 phút.
- Car và bike là hai measurement độc lập, mỗi loại cần ít nhất 5 driver.
- Mỗi driver đóng góp median speed rồi một normalized ratio; segment dùng median các ratio.
- Bỏ state machine hai tick và publish trực tiếp kết quả đủ dữ liệu.
- Fallback độc lập: hạ bậc lần đầu sau 6 phút, sau đó mỗi 3 phút tới `FREE`.
- Traffic API ngừng đọc field overall/candidate; worker dọn chúng về `0` khi ghi lại edge.
- Phần chờ commit Kafka chỉ giữ offset mới nhất theo topic-partition để không tăng RAM tuyến tính theo toàn bộ record trong 5 phút.
- Sample RAM dùng sorted compact slice `{float64 speed, int64 recordedAtUnixNano}`; bỏ timestamp map lồng. A/B 6 triệu observation giảm peak working set `62,69%` mà output không đổi.

## Chưa chốt hoặc chưa được chứng minh

### OD-01 — Độ phủ của ngưỡng 5 driver mỗi loại

Giả định 15–30 tài xế trên segment đông xe chưa được xác nhận bằng matched production data. Cần replay theo thành phố, road class, loại xe và giờ cao/thấp điểm.

### OD-02 — Accuracy của traffic đã tổng hợp

Cần ground truth cùng segment và thời gian để đo confusion matrix trạng thái, sai số speed/ratio, độ trễ phát hiện và độ ổn định giữa hai lần publish.

### OD-03 — Hysteresis quanh ngưỡng

Chưa thêm dead-band. Chỉ xem xét nếu replay cho thấy ratio thường xuyên dao động sát `0.2`, `0.5`, `0.7`.

### OD-04 — Capacity thực tế

Direct benchmark đã chứng minh congestion chịu `10.000 matched point/s` trong 10 phút: consume/use đủ 6 triệu, không lỗi flush/Tile38. Nó không chứng minh full pipeline 10k GPS/s vì map matching tạo backlog, và chưa chứng minh `35.000 matched point/s`. Cần benchmark 35k ít nhất hai window và soak 30–60 phút, theo dõi RSS/heap, CPU, GC, latency Tile38 và số segment đủ dữ liệu. Xem [10-performance-and-optimization.md](10-performance-and-optimization.md).

### OD-05 — Dọn dữ liệu legacy

Các edge chưa được worker cập nhật có thể còn field overall/candidate cũ trong Tile38. API không đọc các field này; nếu cần xóa vật lý toàn bộ phải chạy migration có dry-run riêng.

### OD-06 — Chu kỳ commit Kafka

Consumer hiện commit offset trong flush 5 phút. Run direct consume đủ 6 triệu nhưng còn 30.000 record đã xử lý chưa commit khi process kết thúc. Cần quyết định commit ngắn hơn, state checkpoint hoặc replay/idempotency contract trước khi đổi hành vi.

### OD-07 — Phân bố tải theo segment

Benchmark hiện là dense stress 5.000 segment, 300 driver mỗi loại/segment. Chưa có fixture long-tail trên 222.000 segment hoặc replay production để đo hot/warm/cold coverage và memory theo số quan hệ segment-driver.

## Trạng thái triển khai

| Hạng mục | Runtime hiện tại |
|---|---|
| Lookback | Rolling 300s theo `recorded_at` tại thời điểm tính |
| Nhịp tính/publish | 300s |
| Ngưỡng | 5 driver độc lập cho car/bike |
| Ổn định nhãn | Publish trực tiếp, không state machine |
| Fallback | 6 phút, rồi 3 phút/bậc; scheduler kiểm tra mỗi phút |
| Compose | `CONGESTION_WINDOW=5m`, `CONGESTION_UPDATE_INTERVAL=5m` |
