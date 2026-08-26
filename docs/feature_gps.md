| Feature          | Ý nghĩa                                                   | Nhận xét với dữ liệu mẫu                              |
| ---------------- | --------------------------------------------------------- | ----------------------------------------------------- |
| `driver_id`      | ID của tài xế hoặc thiết bị                               | Tất cả là `1`, tức cùng một xe                        |
| `t_timestamp`    | Thời gian rút gọn trong bản ghi/chuyến                    | `00:04.4`, `00:09.4`… tăng khoảng 5 giây              |
| `lat`            | Vĩ độ GPS                                                 | `10.7783785`                                          |
| `lng`            | Kinh độ GPS                                               | `106.70171`                                           |
| `bearing`        | Hướng thiết bị/xe, tính theo độ từ hướng Bắc              | `0°` Bắc, `90°` Đông, `180°` Nam, `270°` Tây          |
| `bearing_acc`    | Sai số ước tính của bearing                               | Đều bằng `0`; có thể thiết bị không cung cấp          |
| `horizontal_acc` | Độ chính xác vị trí theo phương ngang, thường là mét      | `3` nghĩa là sai số GPS ước tính khoảng 3 m           |
| `speed`          | Tốc độ tại điểm GPS                                       | Khoảng `0.003–0.006`; phải kiểm tra đơn vị            |
| `speed_acc`      | Sai số/độ chính xác của tốc độ                            | `1.5`, thường hiểu là sai số khoảng 1,5 m/s           |
| `time_delta`     | Khoảng thời gian dự kiến giữa hai lần lấy GPS             | Đều là `5`, tức khoảng 5 giây                         |
| `vertical_acc`   | Độ chính xác theo phương thẳng đứng, thường tính bằng mét | `1`; không phải gia tốc thẳng đứng nếu lấy từ GPS API |
| `status`         | Trạng thái hoạt động của tài xế                           | `IN TRIP`: đang trong chuyến                          |
| `vehicle_type`   | Loại phương tiện                                          | `bike`: xe máy                                        |
| `time`           | Thời gian ngày tháng ở dạng dễ đọc                        | `7/24/2026 5:00`; đã bị làm tròn đến phút             |
| `timestamp`      | Thời gian Unix dạng số, thường là mili giây               | Excel hiển thị `1.78E+12`, làm mất phần số chi tiết   |
| `altitude`       | Độ cao so với mực nước biển, thường là mét                | Khoảng `58.6–58.7 m`                                  |
| `side`           | Phía của đường hoặc phía tương đối sau xử lý              | Trống trong dữ liệu này; cần xem code sinh dữ liệu    |
| `delta_time`     | Thời gian thực tế từ điểm GPS trước đến điểm hiện tại     | `4.986`, `5.004`… giây                                |
| `distance`       | Khoảng cách từ điểm trước tới điểm hiện tại               | Đều `0` vì tọa độ gần như không thay đổi              |
