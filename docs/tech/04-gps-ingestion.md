# GPS ingestion — input/output

Chi tiết quy tắc lọc: `docs/architecture.md` mục 1, `docs/congestion.md` mục 2. File này chỉ tóm input/output theo dạng structured để tra nhanh.

## Input

`POST /locations` (`internal/location/api.go:119`), body CSV tối đa 10 MiB, header đúng 19 cột:

```text
driver_id, t_timestamp, lat, lng, bearing, bearing_acc, horizontal_acc, speed,
speed_acc, time_delta, vertical_acc, status, vehicle_type, time, timestamp,
altitude, side, delta_time, distance
```

## Xử lý (`internal/location/canonical.go`)

| Bước | Quy tắc |
|---|---|
| Bắt buộc | `driver_id`, `lat`/`lng` đúng miền, `horizontal_acc` không âm, `status` |
| Lọc trước Kafka | Chỉ record không đủ trường bắt buộc hoặc không có vehicle type hỗ trợ; `horizontal_acc >= 20m` vẫn được publish để map matching |
| Speed | `<0` hoặc `>120 km/h (33,33 m/s)` chuyển thành `null`; `speed=0` được giữ |
| Congestion eligibility | Cần `IN TRIP`, speed hợp lệ, `horizontal_acc <20m`, có `speed_acc` và `speed_acc <=5m/s` |
| Field phụ | Sentinel (`bearing_acc=-1`, `speed_acc=-1`, v.v.) chuyển thành `null`/ghi `quality_flags`, không reject cả record |
| Chuẩn hóa vehicle_type | `car`, `car_sharing`, `partner`, `truck`, `bus` → `car`; `bike`, `motorbike`, `motorcycle`, `scooter` → `bike` |
| Thời gian | `time` + `t_timestamp` ghép thành `recorded_at` (UTC, nguồn là giờ Việt Nam) |
| `status` | Chỉ `IN TRIP` được dùng cho congestion; `ONLINE`/`OFFLINE` vẫn có thể lưu nhưng không tham gia tính toán |

## Output

`CanonicalEvent` (schema đầy đủ ở [02-schema.md](02-schema.md)) → publish Kafka `gps.raw.v2`, key = `driver_id`.

Response HTTP: `received`, `published`, `rejected`, `publish_failed`. HTTP `202` chỉ xác nhận batch hợp lệ đã vào Kafka, **không** xác nhận đã có kết quả congestion.

`filtered_horizontal_accuracy` được giữ trong response/metrics để tương thích nhưng runtime mới không lọc record chỉ vì `horizontal_acc`; counter này mặc định bằng `0`.

## Số liệu audit thật (từ `fake_gps.csv` + part 2, xem `docs/congestion.md` mục 15)

```text
Received : 599,998
Published: 482,120
Rejected : 326
Filtered : 117,552
```

```text
bearing_acc = -1     : ~49.4%
speed = -1            : ~33.3%
speed_acc = -1        : ~15.1%
horizontal_acc > 20m  : ~19.6%
IN TRIP, speed ~ 0     : ~89%
```
