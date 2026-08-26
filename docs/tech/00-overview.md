# Overview — context và kiến trúc đích

## Mục tiêu

Hệ thống suy ra congestion theo directed road segment từ GPS của tài xế ô tô và xe máy. Kết quả phục vụ bản đồ, routing và ETA của hệ thống bên ngoài.

Ưu tiên của thiết kế congestion mới là **độ ổn định của tín hiệu đầu ra**. Team này không kiểm soát routing consumer; nếu producer thay đổi trạng thái quá thường xuyên, tuyến đang chạy và ETA có thể dao động theo.

## Ranh giới trách nhiệm

| Thành phần | Trách nhiệm |
|---|---|
| `location-service` | Nhận GPS, chuẩn hóa, map match, tổng hợp congestion, ghi Tile38 và cung cấp Traffic API |
| GraphHopper | Map matching HMM theo profile car/motorcycle |
| Kafka | Tách ingestion, matching và congestion; giữ event và consumer offset |
| Tile38 | Lưu geometry cùng trạng thái congestion đã công bố |
| UI | Đọc trạng thái, không tự tính hoặc tự fallback |
| Routing/ETA | Consumer bên ngoài; không thuộc phạm vi sửa đổi của repository này |

## Luồng dữ liệu đích

```text
Nguồn GPS
→ POST /locations
→ CanonicalEvent
→ Kafka gps.raw.v2, key=driver_id
→ trace theo driver + GraphHopper
→ MatchedObservation
→ Kafka gps.matched.v2, key=graph_version:traversal_key
→ accumulator theo tumbling event-time window 5 phút
→ time weight theo từng recorded_at, gần 1–2; grace 90 giây
→ mỗi vehicle type yêu cầu ≥5 driver và publish độc lập
→ time-weighted average ratio; driver count không đổi severity
→ trạng thái FREE/MODERATE/SLOW/CONGESTED
→ Tile38
→ Traffic API/UI/routing
```

Sequence diagram: [07-sequence-diagrams.md](07-sequence-diagrams.md). HLD diagram: [09-hld-diagram.md](09-hld-diagram.md).

## Các quyết định chính

- Congestion dùng tumbling event-time window 5 phút, grace 90 giây và final-only.
- Mỗi observation hợp lệ đóng góp một mẫu; tần suất gửi khác nhau giữa driver là điểm cần đo bằng replay.
- Car và bike có measurement riêng; loại nào có ít nhất 5 driver thì loại đó được publish.
- Công bố tối đa một measurement cho một segment trong mỗi cửa sổ 5 phút.
- Bỏ state machine xác nhận hai tick; nếu giữ nó, thay đổi có thể bị trễ gần 10 phút.
- Thiếu dữ liệu không đồng nghĩa đường `FREE`; fallback giữ mốc 6 phút đầu và 3 phút cho mỗi bậc tiếp theo.

## Lý do chọn 5 phút

- Tăng khả năng tích lũy đủ tài xế trên segment.
- Cửa sổ 5 phút làm mượt biến động tức thời; dữ liệu mới có trọng số cao hơn vừa phải.
- Giới hạn tần suất tác động đến routing/ETA còn tối đa một lần mỗi 5 phút.
- Mỗi observation chỉ được tổng hợp một lần thay vì bị tính lại ở nhiều rolling tick.
- Giảm số chu kỳ tính và ghi Tile38 so với kiến trúc cũ `3m/60s`.

Đánh đổi: congestion mới hoặc vừa tan có thể được phản ánh chậm gần một cửa sổ. Đây là đánh đổi chủ động để ưu tiên ổn định khi consumer không thể thay đổi.

## Trạng thái triển khai

Runtime đã dùng `CONGESTION_WINDOW=5m`, `CONGESTION_UPDATE_INTERVAL=5m`, ngưỡng 5 driver độc lập cho car/bike và không còn state machine hai tick. Xem [08-open-decisions.md](08-open-decisions.md) cho các phép đo còn thiếu.
