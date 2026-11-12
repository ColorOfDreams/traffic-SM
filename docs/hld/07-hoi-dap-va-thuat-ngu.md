# 7. Hỏi đáp thường gặp và thuật ngữ

## 7.1 Câu hỏi hay gặp khi bảo vệ

**Dữ liệu GPS lấy từ đâu? Có phải dữ liệu thật không?**
Không phải dữ liệu thật. `gps-simulator` mô phỏng một đội tài xế đi trên đường thật ở TP.HCM (tuyến lấy từ GraphHopper), có nhiễu, có lỗi dữ liệu và có thể bật sự cố hoặc giờ cao điểm. Cổng `POST /v1/ingest` có định dạng cố định nên thiết bị thật có thể thay simulator mà không sửa phần còn lại.

**Trước đây nhận GPS từ CSV, giờ khác gì?**
Trước: Location Service chỉ có cổng HTTP `POST /locations`; CSV chỉ là nguồn thử, được công cụ đọc rồi bắn từng dòng vào cổng đó, và Kafka được cấu hình nhưng code chưa dùng. Bây giờ: simulator là server chạy liên tục, gửi theo lô vào `/v1/ingest`, dữ liệu đi qua Kafka và nhiều stage. CSV chỉ còn là đường tùy chọn (`gps-replayer`).

**Hệ thống này thể hiện đặc điểm Big Data ở đâu?**
Khối lượng và tốc độ (hàng nghìn sự kiện mỗi giây, liên tục), đa dạng (JSON, Parquet, GeoJSON, không gian), độ tin cậy (nhiễu, trùng, trễ). Dùng đúng công cụ của hệ sinh thái Big Data: Kafka (truyền tải), Spark (stream và batch), Parquet data lake, ClickHouse (OLAP), Docker Compose. Có số đo thông lượng và độ trễ.

**Vì sao cần Kafka? Gọi thẳng từ ingest sang xử lý không được sao?**
Kafka tách các stage, làm vùng đệm khi một stage chậm (như lúc 3.000 tài xế thì backlog nằm trong Kafka thay vì làm mất dữ liệu), cho phép nhiều bên đọc cùng một dữ liệu (Go và Spark cùng đọc `gps.matched`) và phát lại khi cần.

**Vì sao khóa message là `driver_id`?**
Để các điểm của cùng một tài xế vào cùng partition, giữ đúng thứ tự thời gian và để buffer trace theo tài xế luôn nằm ở một nơi. Thứ tự giữa các tài xế khác nhau không cần.

**Lambda architecture là gì và dự án áp dụng thế nào?**
Hai đường cùng xử lý một nguồn: đường nhanh (Spark Streaming) cho kết quả gần thời gian thực nhưng dùng tốc độ chuẩn có sẵn; đường chậm (Spark batch) đọc toàn bộ lịch sử để tính tốc độ chuẩn chính xác hơn rồi đưa ngược lại cho đường nhanh. Ưu điểm: nhanh mà vẫn chính xác dần. Nhược điểm: phải duy trì hai job.

**Event time và processing time khác nhau thế nào? Watermark để làm gì?**
Event time là lúc sự kiện thực sự xảy ra (`recorded_at`); processing time là lúc hệ thống nhận được. Dữ liệu đến trễ và sai thứ tự nên cửa sổ phải theo event time. Watermark 30 giây cho Spark biết "chờ trễ tối đa 30 giây" để chốt cửa sổ và giải phóng bộ nhớ.

**Vì sao ClickHouse có thể có nhiều dòng cho cùng một cửa sổ?**
Spark ở chế độ update phát lại cửa sổ khi có thêm dữ liệu. `ReplacingMergeTree(updated_at)` giữ bản mới nhất sau khi merge; truy vấn dùng `FINAL` để chắc chắn lấy bản mới nhất ngay cả khi chưa merge.

**Hệ thống có exactly-once không?**
Giao nhận là at-least-once (có thể xử lý lại một bản ghi sau sự cố). Kết quả cuối cùng tương đương exactly-once vì ghi đè theo khóa cửa sổ (sink idempotent). Chưa dùng transaction Kafka.

**Map matching hoạt động thế nào và vì sao cần?**
Tọa độ GPS lệch vài mét nên không biết xe ở đường nào. GraphHopper dùng mô hình Markov ẩn với Viterbi để chọn chuỗi cạnh đường hợp lý nhất cho một chuỗi điểm. Có `traversal_key` mới gom được tốc độ theo từng đoạn đường.

**Vì sao so với tốc độ chuẩn thay vì tốc độ tuyệt đối? Và vì sao phân vị 85?**
20 km/h là tắc trên đường lớn nhưng bình thường trên ngõ nhỏ. Phân vị 85 là tốc độ thoải mái của phần lớn lái xe: không bị trung bình kéo xuống bởi lúc tắc, không bị tối đa kéo lên bởi xe chạy ẩu.

**Điểm nghẽn của hệ thống là gì?**
Map matching (Location Service gọi GraphHopper): khoảng 3.000 sự kiện mỗi giây trên một bản sao. Đã đo: 300 và 1.000 tài xế bám thời gian thực (10 đến 11 giây), 3.000 tài xế thì backlog tăng (độ trễ 57 giây). Hướng mở rộng: nhiều bản sao Location Service chung consumer group, nhiều bản GraphHopper.

**Khi một thành phần chết thì sao?**
Kafka giữ dữ liệu; Go đọc tiếp từ offset đã commit; Spark đọc checkpoint; GraphHopper chết thì thử lại 3 lần rồi ghi dead-letter; dừng một Spark worker thì job vẫn chạy (đã thử).

**Sao không dùng Flink?**
Cần dùng chung công cụ cho streaming và batch (Lambda), Spark làm được cả hai. Flink cho độ trễ thấp hơn; nếu cần có thể thay job streaming vì nó chỉ phụ thuộc topic `gps.matched`.

**Điểm hạn chế nên thừa nhận?**
Dữ liệu mô phỏng; chạy một máy, một broker; baseline mới học vài giờ dữ liệu; `/map` chưa tô màu từ Spark; file Parquet nhỏ chưa gộp; chưa dự báo.

## 7.2 Thuật ngữ

| Thuật ngữ | Giải thích |
|---|---|
| **GPS event** | Một bản ghi vị trí của tài xế tại một thời điểm. |
| **Trace** | Chuỗi điểm liên tiếp của một tài xế gom lại để khớp đường. |
| **Điểm gối (carried point)** | Điểm cuối của trace trước được lặp lại ở đầu trace sau để giữ ngữ cảnh; không tính tốc độ lần nữa. |
| **Map matching** | Gán chuỗi điểm GPS vào các đoạn đường trên bản đồ. |
| **Traversal key** | Mã định danh một đoạn đường có hướng (edge key của GraphHopper). |
| **Graph version** | Phiên bản đồ thị đường; khóa đoạn đường chỉ có nghĩa trong cùng một phiên bản. |
| **Cạnh (edge)** | Một đoạn đường giữa hai nút trong đồ thị; hai chiều có hai khóa. |
| **Profile** | Mô hình phương tiện của GraphHopper (`car`, `motorcycle`) quyết định đường nào đi được và tốc độ bao nhiêu. |
| **Speed ratio** | Tốc độ trung vị chia tốc độ tham chiếu, tối đa 1. |
| **Baseline / free-flow** | Tốc độ "thông thoáng" của một đoạn vào một giờ trong tuần (phân vị 85). |
| **Hour of week** | 0 đến 167: thứ Hai 00:00 là 0, Chủ nhật 23:00 là 167, theo giờ UTC+7. |
| **Event time** | Thời điểm sự kiện xảy ra. |
| **Watermark** | Mốc "đã chờ đủ dữ liệu trễ", sau mốc đó cửa sổ được chốt. |
| **Window (cửa sổ)** | Khoảng thời gian cố định (10 giây) để gom mẫu. |
| **Micro-batch** | Cách Spark Structured Streaming xử lý luồng bằng các lô nhỏ (ở đây mỗi 5 giây). |
| **Consumer group** | Nhóm consumer chia nhau partition của topic; mỗi partition chỉ một consumer trong nhóm đọc. |
| **Offset** | Vị trí của message trong một partition. |
| **Lag** | Số message đã ghi nhưng consumer chưa đọc. |
| **At-least-once** | Mỗi message được xử lý ít nhất một lần (có thể nhiều hơn khi phục hồi). |
| **Idempotent sink** | Nơi ghi mà ghi nhiều lần cùng một kết quả không làm sai dữ liệu. |
| **Dead-letter** | Topic chứa bản ghi không xử lý được cùng lý do lỗi. |
| **Backpressure** | Hiện tượng bên nhận chậm làm bên gửi phải chờ hoặc chậm theo. |
| **Data lake** | Kho dữ liệu thô dạng file (ở đây Parquet) để phân tích sau. |
| **Parquet** | Định dạng file cột, nén tốt, Spark đọc hiệu quả. |
| **Lambda architecture** | Kiến trúc có đường nhanh (stream) và đường chậm (batch) trên cùng dữ liệu. |
| **OLAP** | Xử lý phân tích: truy vấn tổng hợp trên nhiều dòng (ClickHouse). |
| **KRaft** | Chế độ Kafka tự quản lý metadata, không cần ZooKeeper. |
