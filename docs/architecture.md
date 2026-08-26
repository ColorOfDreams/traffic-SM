# Kiến trúc và luồng dữ liệu

## Trạng thái

Tài liệu này mô tả kiến trúc runtime được cập nhật ngày 14/08/2026. Ingestion, map matching và congestion rolling 5 phút đều đã có trong code và cấu hình.

HLD chi tiết: [tech/09-hld-diagram.md](tech/09-hld-diagram.md). Sequence diagram: [tech/07-sequence-diagrams.md](tech/07-sequence-diagrams.md).

## Luồng chính

```text
Simulator/thiết bị GPS
→ POST /locations (CSV 19 cột)
→ CanonicalEvent
→ Kafka gps.raw.v2, key=driver_id
→ TripGate ONLINE/PENDING_START/ACTIVE
→ Kafka compacted driver.trip-gate.v1, key=driver_id
→ match worker + GraphHopper
→ MatchedObservation
→ Kafka gps.matched.v2, key=graph_version:traversal_key
→ congestion window 5 phút theo recorded_at
→ car/bike tính riêng; mỗi loại kiểm tra tối thiểu 5 driver
→ traffic status
→ Tile38 graph-edge collection
→ Traffic API/UI và routing/ETA bên ngoài
```

## 1. Nhận và chuẩn hóa GPS

`POST /locations` nhận CSV tối đa 10 MiB với 19 cột:

```text
driver_id,t_timestamp,lat,lng,bearing,bearing_acc,horizontal_acc,speed,
speed_acc,time_delta,vertical_acc,status,vehicle_type,time,timestamp,
altitude,side,delta_time,distance
```

Hợp đồng quan trọng:

- `lat/lng` dùng đơn vị độ.
- `speed` chuẩn hóa về m/s; tốc độ `0` được giữ.
- `horizontal_acc` dùng mét; `IN TRIP` lớn hơn `20m` bị lọc khỏi luồng location. Giá trị đúng `20m` vẫn được map matching nhưng không dùng làm speed observation.
- Speed ngoài `0–120 km/h` thành `null`; `IN TRIP` có `speed_acc >5m/s` hoặc `vertical_acc >30m` bị lọc khỏi luồng location.
- `status=OFFLINE` bị lọc. `ONLINE` được publish như lifecycle control ngay cả khi accuracy thấp, nhưng không được đưa vào trace hoặc GraphHopper.
- Thời gian nguồn được hiểu theo `Asia/Ho_Chi_Minh`, chuyển thành UTC trong `recorded_at`.
- Chỉ `status=IN TRIP` tham gia congestion.
- Vehicle được chuẩn hóa về `car` hoặc `bike`.

HTTP `202` chỉ xác nhận event hợp lệ đã được publish vào Kafka, không xác nhận đã có kết quả map matching hoặc congestion.

## 2. Trace và map matching

Mỗi driver có buffer riêng:

Trước trace, TripGate xử lý lifecycle: `ONLINE → PENDING_START → ACTIVE`. `PENDING_START` chỉ mở khi có hai tick từ `2m/s`, dịch chuyển `10m`, hoặc chờ đủ `30s`. Điểm đứng cuối chuyến được giữ tối đa `60s`: nếu xe chạy tiếp chúng trở lại trace; nếu nhận `ONLINE` chúng bị bỏ và trace đóng ngay. State transition được lưu vào compacted topic `driver.trip-gate.v1`; state làm việc dùng chung trong RAM của các match worker.

| Thuộc tính | Giá trị runtime |
|---|---:|
| Trace flush | 30 giây theo event-time của driver |
| Điểm mới tối thiểu | 5 |
| Lookahead | 2 điểm cuối |
| Max point gap | 20 giây |
| Inactivity timeout | 2 phút |
| GraphHopper GPS accuracy | 10m |
| Match workers | 8 |

Nếu mốc flush chưa có đủ 5 điểm mới, buffer được giữ đến mốc kế tiếp. Hai điểm cuối được match lại với dữ liệu tương lai nhưng timestamp trùng không được publish lại.

Output là `MatchedObservation`; directed edge được định danh bằng `(graph_version, traversal_key)`.

## 3. Congestion — runtime

Worker chỉ nhận observation hợp lệ:

```text
matched=true
traffic_eligible=true
status=IN TRIP
vehicle_type ∈ {car,bike}
traversal_key != null
speed và reference speed hợp lệ
```

Luồng tổng hợp:

```text
MatchedObservation
→ xác định tumbling event-time window 5 phút
→ cộng ratio × time_weight trực tiếp vào accumulator
→ chờ grace 90 giây rồi final
→ time-weighted average ratio, trọng số theo từng recorded_at gần 1–2
→ với từng vehicle_type: yêu cầu distinct driver >= 5
→ score = 1-ratio; driver count không tham gia severity
→ phân loại car/bike độc lập theo score 0.3/0.5/0.8
→ publish từng loại tối đa một lần mỗi chu kỳ 300s
```

State machine hai tick đã bị bỏ. Fallback độc lập giữ mốc 6 phút đầu, sau đó 3 phút/bậc và được kiểm tra mỗi phút. Chi tiết và bất biến nằm tại [congestion.md](congestion.md).

## 4. Tile38

Geometry edge được import trước. Congestion chỉ cập nhật field bằng `FSET`:

```text
object_id = <graph_version>_e<edge_id>_<f|r>
edge_id   = traversal_key / 2
f/r       = traversal_key chẵn/lẻ
```

Tile38 giữ snapshot mới nhất theo `graph_version + traversal_key`, không phải kho lịch sử window. Nếu edge chưa có geometry trong collection, worker không tự tạo edge mới.

## 5. Traffic API, UI và routing

UI lấy các `traversal_key` đang nhìn thấy từ PMTiles, gọi `POST /ui/traffic/query` kèm `vehicle_type=car|bike`, rồi gắn đúng trạng thái loại xe đó vào MapLibre feature-state.

Routing/ETA là consumer bên ngoài và không thuộc quyền thay đổi của team này. Đây là lý do producer giới hạn congestion publish còn một lần mỗi cửa sổ 5 phút. UI poll thường xuyên không đồng nghĩa trạng thái backend thay đổi thường xuyên.

## 6. Trạng thái và lưu trữ

- Kafka: event trung gian và consumer offset.
- RAM của location-service: trace map matching, window congestion đang mở và display state fallback.
- Tile38: geometry cùng snapshot congestion mới nhất.
- UI: feature-state hiển thị, không tự tính congestion hoặc fallback.

## 7. Ranh giới chưa chốt

- Có thêm hysteresis quanh ngưỡng hay không và độ rộng bao nhiêu.
- Thời điểm xóa vật lý các field overall/candidate legacy khỏi toàn bộ edge chưa được worker ghi lại.
- Coverage thật của ngưỡng 5 tài xế riêng cho car/bike trên từng thành phố/road class/khung giờ.

Các mục này không được tự suy đoán khi triển khai; xem [tech/08-open-decisions.md](tech/08-open-decisions.md).
