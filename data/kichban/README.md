# Kịch bản demo ổn định

Thư mục chỉ giữ ba file production CSV đã được tạo từ hình học đường thật và kiểm tra bằng API local.

## 1. Lọc GPS và Map Matching

`01_filter_map_matching_18_valid_2_filtered.csv`

- 20 GPS tại Phố Cửa Nam.
- `road-centerline-clean`: 10 GPS đúng tim đường.
- `map-match-offset-4m`: 10 GPS lệch ngang khoảng 4 m.
- Một điểm có horizontal accuracy 35 m và một điểm có speed accuracy 6 m/s bị lọc.
- Còn 18 GPS hợp lệ; riêng trace lệch còn 8 điểm để Map Matching.

## 2. Congestion xe máy

`02_congestion_bike_20_driver_218_valid.csv`

- 20 tài xế, 220 GPS nguồn, 218 GPS hợp lệ.
- Một trace gồm 11 điểm và phủ 6 traversal liên tiếp quanh Ngã Tư Sở.
- Tốc độ 1,2 m/s để tạo trạng thái tắc rõ ràng.

## 3. Congestion ô tô

`03_congestion_car_20_driver_218_valid.csv`

- Cùng hình học và số lượng với xe máy nhưng `vehicle_type=car`.
- Tốc độ 4,0 m/s.
- Chạy sau kịch bản xe máy để Tile38 có đồng thời field của cả hai loại phương tiện.

## Thứ tự demo

1. Mở Lọc GPS và chạy dữ liệu mẫu; chỉ ra hai điểm vi phạm.
2. Mở Map Matching và chạy kịch bản có sẵn; chỉ ra GPS lệch và đường snap.
3. Mở Congestion, chạy Xe máy, đợi matched hoàn tất và bấm đoạn có màu để xem Tile38.
4. Chạy tiếp Ô tô, chuyển công tắc sang Ô tô và bấm cùng khu vực để xem field riêng của ô tô.

Các file được sinh lại bằng:

```powershell
node services\ui\scripts\generate-demo-fixtures.mjs
```
