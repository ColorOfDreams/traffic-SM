# Tài liệu thiết kế hệ thống (HLD)

Bộ tài liệu này giải thích hệ thống **Traffic-SM**: nhận vị trí GPS của tài xế theo thời gian thực, khớp vào đường thật, rồi tính đoạn đường nào đang tắc. Đọc theo thứ tự dưới đây sẽ đi từ "hệ thống làm gì" đến "từng dòng dữ liệu đi đâu".

| # | File | Trả lời câu hỏi |
|---|---|---|
| 1 | [01-tong-quan-yeu-cau.md](01-tong-quan-yeu-cau.md) | Bài toán là gì, yêu cầu gì, phạm vi tới đâu, vì sao là Big Data? |
| 2 | [02-kien-truc-tong-the.md](02-kien-truc-tong-the.md) | Các khối lớn là gì, nối với nhau thế nào, vì sao chọn công nghệ đó? |
| 3 | [03-luong-du-lieu-va-mo-hinh.md](03-luong-du-lieu-va-mo-hinh.md) | Một điểm GPS đi qua những bước nào, mỗi topic/bảng chứa gì? |
| 4 | [04-thanh-phan.md](04-thanh-phan.md) | Từng service làm gì, cổng nào, cấu hình nào, hỏng thì sao? |
| 5 | [05-thuat-toan.md](05-thuat-toan.md) | Cách tính: gom trace, map matching, mức tắc nghẽn, baseline, mô hình tài xế giả. |
| 6 | [06-van-hanh-mo-rong-chiu-loi.md](06-van-hanh-mo-rong-chiu-loi.md) | Chạy thế nào, nghẽn ở đâu, mở rộng và chịu lỗi ra sao, số đo thực tế. |
| 7 | [07-hoi-dap-va-thuat-ngu.md](07-hoi-dap-va-thuat-ngu.md) | Câu hỏi hay gặp khi bảo vệ và bảng thuật ngữ. |

Tài liệu cũ vẫn còn giá trị: [../traffic_structure.md](../traffic_structure.md) mô tả chi tiết package Go trong Location Service.

## Hiểu hệ thống trong 5 phút

1. **Nguồn dữ liệu.** `gps-simulator` là một server chạy liên tục. Mỗi tài xế giả đi trên đường thật ở TP.HCM (tuyến lấy từ GraphHopper), mỗi giây gửi một điểm GPS có nhiễu tới `POST /v1/ingest`.
2. **Cổng vào.** Location Service kiểm tra từng bản ghi rồi ghi vào Kafka topic `gps.raw`, trả `202` ngay, không chờ xử lý.
3. **Gom và khớp đường.** Một stage gom các điểm của mỗi tài xế thành chuỗi 5 điểm (gối nhau 2 điểm) ghi vào `gps.traces`. Stage tiếp theo gọi GraphHopper để biết mỗi điểm nằm trên đoạn đường nào, ghi kết quả vào `gps.matched`.
4. **Tính tắc nghẽn.** Spark Structured Streaming đọc `gps.matched`, gom theo cửa sổ 10 giây cho từng đoạn đường và loại xe, lấy tốc độ trung vị, chia cho tốc độ chuẩn của đoạn đó. Tỉ lệ dưới 0,5 là `CONGESTED`, từ 0,5 đến dưới 0,8 là `SLOW`, từ 0,8 trở lên là `FREE`.
5. **Lưu và xem.** Kết quả vào ClickHouse (truy vấn lịch sử), Kafka `traffic.congestion` (cho hệ thống khác) và data lake Parquet. Grafana vẽ dashboard từ ClickHouse.
6. **Vòng học tốc độ chuẩn.** Một job Spark batch đọc data lake, tính tốc độ "thông thoáng" (phân vị 85) của từng đoạn theo từng giờ trong tuần. Job streaming tự đọc bản mới nhất, nên tốc độ chuẩn ngày càng sát thực tế.

```mermaid
flowchart LR
    SIM[GPS Simulator] -->|POST /v1/ingest| ING[Location Service<br/>ingest]
    ING --> RAW[(gps.raw)]
    RAW --> TB[Trace builder]
    TB --> TR[(gps.traces)]
    TR --> MM[Map matcher]
    MM <-->|/match| GH[GraphHopper]
    MM --> MA[(gps.matched)]
    MA --> SS[Spark Streaming<br/>window 10s]
    SS --> CH[(ClickHouse)]
    SS --> CG[(traffic.congestion)]
    SS --> LK[(Data lake Parquet)]
    LK --> SB[Spark Batch<br/>baseline p85]
    SB -->|baseline mới| SS
    SB --> CH
    CH --> GF[Grafana]
```

## Chạy thử nhanh

```bash
docker compose up -d                                  # kafka, tile38, graphhopper, location-service
docker compose --profile sim --profile analytics up -d # simulator, clickhouse, spark, grafana
curl localhost:8090/status                             # simulator đang gửi bao nhiêu sự kiện
# Grafana: http://localhost:3000   Spark UI: http://localhost:4040   Kafka UI: http://localhost:8081
```

Phần cài đặt đầy đủ (submodule GraphHopper, dữ liệu OSM, import cạnh đường vào Tile38) nằm trong [README.md](../../README.md) ở thư mục gốc.
