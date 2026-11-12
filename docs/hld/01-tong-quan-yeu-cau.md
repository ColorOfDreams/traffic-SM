# 1. Tổng quan và yêu cầu

## 1.1 Bài toán

Cho một đội xe (ô tô, xe máy) liên tục báo vị trí GPS, cần biết **đoạn đường nào đang chạy chậm hơn bình thường**, gần như theo thời gian thực. Đây là nền tảng của các ứng dụng bản đồ giao thông: tô màu đường, cảnh báo ùn tắc, chọn tuyến thay thế.

Khó khăn nằm ở ba chỗ:

- **GPS có nhiễu.** Điểm báo về lệch vài mét đến chục mét, nên không thể kết luận "xe đang ở đường A" chỉ bằng tọa độ. Cần *map matching*: khớp chuỗi điểm vào mạng đường.
- **Tốc độ thấp chưa chắc là tắc.** Đường hẻm vốn chậm, quốc lộ vốn nhanh. Phải so với tốc độ chuẩn *của chính đoạn đó, vào chính khung giờ đó*.
- **Khối lượng lớn và liên tục.** Mỗi tài xế gửi khoảng 1 điểm mỗi giây; hàng nghìn tài xế là hàng nghìn sự kiện mỗi giây, không dừng.

## 1.2 Vì sao đây là bài toán Big Data

| Đặc trưng | Biểu hiện trong dự án |
|---|---|
| Volume (khối lượng) | các đợt chạy thử đã sinh hơn 1,5 triệu sự kiện; 3.000 tài xế là khoảng 3.000 sự kiện mỗi giây. Dữ liệu tăng tuyến tính theo số tài xế và thời gian. |
| Velocity (tốc độ) | Dữ liệu đến liên tục, kết quả có giá trị trong vài chục giây. Độ trễ từ lúc gửi đến lúc có trên ClickHouse đo được khoảng 10 giây. |
| Variety (đa dạng) | GPS thô (JSON), chuỗi trace, quan sát đã khớp đường, trạng thái tắc nghẽn, đồ thị đường (GeoJSON), file Parquet. Cả loại xe (ô tô, xe máy) cũng đi theo hai đồ thị tốc độ khác nhau. |
| Veracity (độ tin cậy) | Nhiễu GPS, điểm trùng, điểm đến muộn sai thứ tự, điểm không khớp được đường. Hệ thống phải lọc và vẫn chạy đúng. |
| Value (giá trị) | Mức tắc nghẽn theo đoạn đường và theo thời gian, dùng để ra quyết định. |

## 1.3 Yêu cầu chức năng

| Mã | Yêu cầu |
|---|---|
| FR1 | Nhận sự kiện GPS qua HTTP (một bản ghi hoặc mảng tới 5.000 bản ghi), kiểm tra hợp lệ, từ chối bản ghi sai kèm lý do. |
| FR2 | Gom các điểm của từng tài xế thành chuỗi (trace) và khớp vào đoạn đường bằng GraphHopper. |
| FR3 | Tính mức tắc nghẽn (`FREE`, `SLOW`, `CONGESTED`, `UNKNOWN`) theo từng đoạn đường, loại xe, cửa sổ thời gian. |
| FR4 | Học tốc độ chuẩn theo đoạn đường và giờ trong tuần từ dữ liệu lịch sử và dùng lại cho tính toán thời gian thực. |
| FR5 | Lưu lịch sử trạng thái để truy vấn và hiển thị dashboard. |
| FR6 | Có công cụ tạo dữ liệu mô phỏng điều khiển được: số tài xế, giờ cao điểm, sự cố, lỗi dữ liệu. |
| FR7 | Bản ghi không xử lý được phải được giữ lại (dead-letter) để điều tra và phát lại. |

## 1.4 Yêu cầu phi chức năng

| Mã | Yêu cầu | Cách đáp ứng |
|---|---|---|
| NFR1 | Độ trễ đầu cuối vài chục giây | Kafka làm đệm, Spark micro-batch 5 giây, cửa sổ 10 giây. Đo được khoảng 10 giây ở 300 và 1.000 tài xế. |
| NFR2 | Không mất dữ liệu khi một thành phần khởi động lại | Kafka lưu log; consumer commit offset sau khi xử lý xong (at-least-once); Spark có checkpoint. |
| NFR3 | Chịu được dữ liệu bẩn | Kiểm tra đầu vào, lọc điểm bất thường, dead-letter, cơ chế bỏ điểm cũ và điểm trùng. |
| NFR4 | Kết quả không bị nhân đôi khi xử lý lại | Khóa tài xế giữ thứ tự; bảng ClickHouse dùng `ReplacingMergeTree` để bản cập nhật mới thay bản cũ. |
| NFR5 | Mở rộng ngang | Topic 8 partition, nhiều worker cho mỗi stage, cụm Spark có thể thêm worker. |
| NFR6 | Dựng lại được bằng một lệnh | Toàn bộ chạy bằng Docker Compose, chia profile (`sim`, `analytics`, `batch`, `replay`). |

## 1.5 Phạm vi và giả định

- Dữ liệu GPS là **mô phỏng**: tài xế giả đi trên đường thật nhưng không phải người thật. Cổng `POST /v1/ingest` giữ nguyên định dạng, nên thiết bị thật có thể thay simulator mà phần còn lại không đổi.
- Khu vực mặc định là một phần TP.HCM (`SIM_BBOX = 106.665,10.750,106.725,10.805`). Đồ thị đường lấy từ OSM Việt Nam; cạnh đường TP.HCM đã nạp vào Tile38 (collection của Hà Nội được cấu hình sẵn nhưng chưa nạp dữ liệu).
- Hệ thống chạy trên **một máy** với Docker Compose, một broker Kafka, một bản Location Service. Đây là mô hình để chứng minh kiến trúc, chưa phải triển khai production.
- Tốc độ chuẩn ban đầu là tốc độ tối đa của đường theo GraphHopper; khi job batch có đủ dữ liệu thì thay bằng tốc độ thực tế phân vị 85.

## 1.6 Ngoài phạm vi (hiện tại)

- Tô màu đường trên bản đồ `/map` từ dữ liệu Spark (mới có dashboard Grafana dạng bảng và đồ thị).
- Dự báo tắc nghẽn tương lai; chỉ phát hiện trạng thái hiện tại.
- Xác thực thiết bị, giới hạn tốc độ gọi API, mã hóa dữ liệu vị trí.
- Nén (compaction) file Parquet nhỏ.
