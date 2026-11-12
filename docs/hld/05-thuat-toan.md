# 5. Thuật toán và quy tắc tính

## 5.1 Gom trace và điểm gối

**Vì sao không khớp từng điểm một?** Một điểm đứng lẻ có thể nằm giữa hai con đường song song; không biết xe đang đi đường nào. Một *chuỗi* điểm có hướng đi và thứ tự nên GraphHopper chọn được đường hợp lý nhất.

**Quy tắc đóng trace** (mỗi tài xế một buffer): đóng khi đủ `TRACE_POINTS` (5) điểm, hoặc khoảng thời gian từ điểm đầu đến điểm cuối trong buffer đạt `TRACE_MAX_DURATION` (30 giây). Cần tối thiểu `TRACE_MIN_POINTS` (2) điểm.

**Điểm gối (overlap):** sau khi đóng trace, giữ lại 2 điểm cuối làm 2 điểm đầu của trace kế tiếp. Nhờ vậy trace sau có ngữ cảnh về hướng đi và các đoạn đường không bị đứt ở ranh giới giữa hai trace.

![Trace gối đầu](../images/trace_overlap.png)

**Vấn đề và cách xử lý:** điểm gối đã được tính tốc độ ở trace trước. Nếu tính lại ở trace sau thì cùng một điểm vào tổng hợp hai lần (và gây lỗi "recorded_at is older than the last observation" ở traffic stage). Cách xử lý: `Trace.CarriedPoints` ghi số điểm đầu là điểm gối; sau khi map matching, `matching.FreshObservations` bỏ các quan sát có `point_index < CarriedPoints`. Điểm gối vẫn được gửi cho GraphHopper để khớp đường nhưng không đi tiếp.

## 5.2 Map matching

GraphHopper khớp chuỗi điểm vào đồ thị đường bằng mô hình Markov ẩn (HMM) với thuật toán Viterbi (Newson và Krumm, 2009): với mỗi điểm, tập các cạnh gần là "trạng thái"; xác suất phát xạ tính theo khoảng cách từ điểm đến cạnh (với `gps_accuracy` = 10 m), xác suất chuyển tính theo chênh lệch giữa khoảng cách đường thẳng và khoảng cách đi theo đường. Kết quả là chuỗi cạnh có khả năng cao nhất.

Mỗi điểm sau khi khớp có:

- `traversal_key`: mã cạnh có hướng, định danh duy nhất của "đoạn đường" trong toàn hệ thống;
- `eligible_for_traffic`: đúng khi điểm đã khớp **và** loại đường (`road_class`) thuộc nhóm `motorway`, `trunk`, `primary`, `secondary`, `tertiary` (kể cả các nhánh `_link`). Đường nhỏ như `residential`, `service` bị loại vì mẫu ít và tốc độ phụ thuộc vào việc xe dừng đỗ, rẽ ngõ hơn là tắc nghẽn;
- `max_speed_kmh`: tốc độ tối đa của cạnh, dùng làm tốc độ chuẩn khi chưa có baseline.

Adapter Go (`adaptResponse`) kiểm tra chặt phản hồi: số điểm trả về phải bằng số điểm gửi, không trùng chỉ số, điểm đã khớp phải có `traversal_key` và `eligible_for_traffic`, điểm không khớp không được đánh dấu đủ điều kiện, `max_speed` phải dương và hữu hạn. Phản hồi sai là lỗi của lần gọi đó và được thử lại.

**Chọn profile:** `vehicle_type = car` dùng profile `car`; `bike` dùng profile `motorcycle`. Trong tính toán sau này `bike` được đổi tên thành `motorcycle` để thống nhất.

## 5.3 Mức tắc nghẽn

Với mỗi khóa `(graph_version, traversal_key, vehicle_type)` trong một cửa sổ 10 giây:

```
điểm_hợp_lệ   = matched ∧ traffic_eligible ∧ status = "IN TRIP" ∧ traversal_key ≠ null ∧ speed ≥ 0
tốc_độ_hiện_tại = trung vị (median) của speed các điểm hợp lệ trong cửa sổ
tham_chiếu    = baseline(giờ_trong_tuần)  nếu có,  ngược lại max_speed của đoạn
speed_ratio   = min(1, tốc_độ_hiện_tại / tham_chiếu)
congestion_score = 1 − speed_ratio
level = FREE       nếu speed_ratio ≥ 0,8
        SLOW       nếu 0,5 ≤ speed_ratio < 0,8
        CONGESTED  nếu speed_ratio < 0,5
        UNKNOWN    nếu không có tham chiếu hợp lệ
confidence = min(sample_count / 2, driver_count / 2, 1)
```

![Phân bố speed_ratio](../images/ratio.png)

**Vì sao dùng trung vị mà không dùng trung bình?** Một xe dừng đèn đỏ hay một xe chạy rất nhanh sẽ kéo lệch trung bình; trung vị bền với giá trị ngoại lai.

**Vì sao so với tốc độ chuẩn thay vì tốc độ tuyệt đối?** 20 km/h là tắc trên đường cao tốc nhưng bình thường trên đường hẻm. Tỉ lệ so với chuẩn của chính đoạn đó mới có nghĩa.

**`confidence`:** kết quả dựa trên 1 mẫu của 1 tài xế đáng tin hơn là không có gì nhưng kém xa kết quả từ nhiều xe. Độ tin cậy tăng dần và bão hòa ở 1 khi có từ 2 mẫu và 2 tài xế trở lên (với ngưỡng tối thiểu hiện tại là 1).

**Ví dụ:** đoạn có tốc độ tối đa 40 km/h (11,1 m/s). Trong cửa sổ, 4 mẫu tốc độ 3,5; 4,0; 4,2; 9,0 m/s. Trung vị = (4,0 + 4,2) / 2 = 4,1 m/s. `speed_ratio` = 4,1 / 11,1 = 0,37 nên mức `CONGESTED`, điểm 0,63. Nếu dùng trung bình (5,2 m/s) tỉ lệ là 0,47, vẫn tắc nhưng chênh vì một xe chạy nhanh.

## 5.4 Spark Structured Streaming (`congestion_stream.py`)

| Bước | Chi tiết |
|---|---|
| Đọc | Kafka `gps.matched`, `startingOffsets=latest`, `failOnDataLoss=false`. |
| Phân tích cú pháp | `from_json` với schema cố định; bỏ bản ghi thiếu `driver_id` hoặc `recorded_at`; `event_time = to_timestamp(recorded_at)`; `bike` đổi thành `motorcycle`. |
| **Nhánh 1 - data lake** | Ghi mọi quan sát ra Parquet `/lake/matched`, chia `date`/`hour`, trigger 30 giây. |
| **Nhánh 2 - tắc nghẽn** | Lọc điểm hợp lệ (mục 5.3) → `withWatermark(event_time, 30s)` → `groupBy(window(event_time, 10s), graph_version, traversal_key, vehicle_type)` → `percentile_approx(speed, 0.5)`, `count`, `approx_count_distinct(driver_id)`, `max(max_speed_mps)`. |
| Chế độ ghi | `outputMode("update")`: chỉ phát các cửa sổ có thay đổi trong micro-batch; trigger 5 giây. |
| Làm giàu | Trong `foreachBatch`: tính `hour_of_week`, nối trái với baseline mới nhất (nếu có thư mục `/lake/baseline/run=*`), tính `reference`, `ratio`, `score`, `level`, `confidence`. |
| Ghi ra | ClickHouse (HTTP, theo từng partition của executor), Kafka `traffic.congestion` (key `traversal_key`). |
| Phục hồi | Checkpoint trong `/lake/_checkpoints/` (hai query: `matched` và `congestion`). |

**Event time và watermark.** Cửa sổ theo *thời điểm sự kiện xảy ra* (`recorded_at`), không phải lúc Spark nhận được. Watermark 30 giây nghĩa là Spark chờ dữ liệu trễ tối đa 30 giây rồi mới "chốt" cửa sổ và giải phóng trạng thái. Đánh đổi: watermark lớn thì chịu được dữ liệu trễ nhiều hơn nhưng tốn bộ nhớ và chốt chậm hơn.

**Vì sao ghi cùng cửa sổ nhiều lần?** Ở chế độ update, khi có thêm mẫu thuộc cửa sổ cũ thì cửa sổ được phát lại với giá trị mới. ClickHouse `ReplacingMergeTree(updated_at)` giữ bản mới nhất; khi đọc dùng `FINAL`.

## 5.5 Spark batch tính baseline (`baseline_batch.py`)

```
baseline(đoạn, loại_xe, giờ_trong_tuần) = phân vị 85 của speed
    trên mọi điểm hợp lệ trong /lake/matched,
    chỉ giữ nhóm có sample_count ≥ BASELINE_MIN_SAMPLES (mặc định 20)
giờ_trong_tuần = ((thứ − 2 + 7) mod 7) × 24 + giờ     (thứ Hai = 0, theo giờ UTC+7)
```

- **Vì sao phân vị 85?** Tốc độ "thông thoáng" của một đoạn không nên lấy trung bình (đã lẫn cả lúc tắc) cũng không nên lấy tối đa (lẫn xe chạy ẩu, nhiễu). Phân vị 85 là quy ước phổ biến trong kỹ thuật giao thông cho tốc độ mà phần lớn lái xe thoải mái chạy.
- **Vì sao theo giờ trong tuần (168 nhóm)?** Cùng một đoạn, 8 giờ sáng thứ Hai khác 2 giờ chiều Chủ nhật. Baseline theo giờ giúp "chậm so với bình thường *vào giờ này*" thay vì "chậm so với lúc vắng".
- **Ghi an toàn:** ghi vào `_tmp-<epoch>` rồi đổi tên thành `run=<epoch>` để job streaming không bao giờ đọc thư mục ghi dở. Chỉ giữ 3 bản gần nhất.
- **Vòng phản hồi:** job streaming đọc thư mục `run=` mới nhất ở mỗi micro-batch nên không cần khởi động lại. Cột `reference_source` cho biết một dòng dùng `batch_baseline` hay `graphhopper_max_speed`.
- **Hạn chế:** dữ liệu mô phỏng chỉ phủ vài giờ nên mỗi đoạn mới có baseline cho một vài giờ trong tuần. Cần chạy nhiều ngày để phủ đủ 168 nhóm.

## 5.6 Mô hình tài xế giả (simulator)

Mục tiêu: dữ liệu đủ giống thật để pipeline và thuật toán tắc nghẽn có cái để phát hiện.

| Thành phần | Mô hình |
|---|---|
| Tốc độ mong muốn | Xe máy 9 đến 13 m/s; ô tô 8,5 đến 14 m/s (khoảng 31 đến 50 km/h), chọn ngẫu nhiên cho mỗi tài xế. |
| Gia tốc, phanh | Tăng tốc tối đa 2,2 m/s² (xe máy), 1,8 m/s² (ô tô); phanh 3,5 m/s². Tốc độ thay đổi theo giới hạn này nên không "nhảy". |
| Vào cua | Nếu phía trước (25 m) có góc rẽ lớn hơn 40° thì tốc độ mục tiêu tối đa 3,5 m/s. |
| Vùng chậm (sự cố, điểm nóng giờ cao điểm) | Hệ số tốc độ `f = s + (1 − s)·(d/R)²` với `s` là `speed_factor` ở tâm, `d` khoảng cách tới tâm, `R` bán kính; chạm bán kính thì `f = 1`. Khi `f < 0,6`: chạy dừng-đi theo sóng sin để giống kẹt xe thật. |
| Giờ cao điểm | `rush_hour = true` bật các điểm nóng cố định. |
| Nhiễu GPS | Sai số ngang 3 đến 9 m (độ lệch chuẩn bằng 1/3 sai số báo cáo), nhiễu tốc độ 0,2 m/s, nhiễu hướng 3°; không báo hướng (-1) khi tốc độ dưới 0,5 m/s. |
| Lỗi dữ liệu | `drop_rate` (mất), `duplicate_rate` (trùng), `late_rate` với `late_max_secs` (đến muộn, sai thứ tự). |

Tuyến đi là tuyến thật từ GraphHopper nên điểm sinh ra nằm trên đường thật, và map matching có đáp án để so sánh.
