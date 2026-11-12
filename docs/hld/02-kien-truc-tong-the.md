# 2. Kiến trúc tổng thể (High-Level Design)

## 2.1 Ba ý tưởng thiết kế chính

1. **Kafka là trục trung tâm.** Mọi stage chỉ đọc một topic và ghi một topic. Stage nào chậm hoặc chết thì dữ liệu nằm chờ trong Kafka, không làm sập stage khác. Đây là cách tách rời (decoupling) và tạo vùng đệm.
2. **Kiến trúc Lambda.** Có hai đường tính toán trên cùng dữ liệu:
   - *Speed layer* (đường nhanh): Spark Structured Streaming trả trạng thái tắc nghẽn trong vài chục giây.
   - *Batch layer* (đường chậm): Spark batch đọc lại toàn bộ lịch sử trong data lake để tính tốc độ chuẩn chính xác hơn, rồi đưa ngược lại cho đường nhanh.
3. **Tách "việc nặng" khỏi "việc nhẹ".** Map matching (gọi GraphHopper) là bước nặng nhất, chạy bằng worker song song trong Location Service. Phần tổng hợp theo cửa sổ để Spark làm vì nó cần phân tán và quản lý trạng thái theo thời gian.

## 2.2 Sơ đồ khối

![Kiến trúc tổng thể](../images/arch.png)

```mermaid
flowchart TB
    subgraph SRC[Nguồn dữ liệu]
        SIM[gps-simulator<br/>:8090]
        REP[gps-replayer<br/>CSV tùy chọn]
    end
    subgraph LS[Location Service - Go :8080]
        ING[/POST /v1/ingest/]
        TB[Trace builder]
        MM[Map matcher<br/>N worker]
        TS[Traffic stage<br/>RAM]
    end
    subgraph KF[Kafka - 8 partition mỗi topic]
        RAW[(gps.raw)]
        TR[(gps.traces)]
        MA[(gps.matched)]
        DL[(gps.dead-letter)]
        CG[(traffic.congestion)]
    end
    GH[GraphHopper<br/>:8989]
    T38[Tile38<br/>:9851]
    subgraph SP[Cụm Spark]
        SS[spark-stream<br/>Structured Streaming]
        SB[spark-baseline<br/>batch]
    end
    LK[(Data lake<br/>Parquet)]
    CH[(ClickHouse<br/>:8123)]
    GF[Grafana :3000]

    SIM --> ING
    REP --> RAW
    ING --> RAW
    RAW --> TB --> TR --> MM --> MA
    MM <--> GH
    MA --> TS
    MA --> SS
    SS --> CH
    SS --> CG
    SS --> LK
    LK --> SB
    SB --> LK
    SB --> CH
    CH --> GF
    TB -.lỗi.-> DL
    MM -.lỗi.-> DL
    T38 -.cạnh đường.-> LS
```

## 2.3 Các tầng logic

| Tầng | Thành phần | Nhiệm vụ |
|---|---|---|
| Thu thập | gps-simulator, gps-replayer, `POST /v1/ingest` | Tạo hoặc nhận GPS, kiểm tra, ghi vào Kafka. |
| Truyền tải | Apache Kafka (KRaft, 1 broker) | Log sự kiện bền vững, phân vùng theo `driver_id`, giữ thứ tự theo tài xế. |
| Chuẩn bị dữ liệu | Trace builder, Map matcher (Go), GraphHopper | Từ điểm rời rạc thành quan sát có `traversal_key` (đoạn đường). |
| Phân tích | Spark Streaming, Spark Batch | Cửa sổ thời gian, trung vị tốc độ, mức tắc nghẽn, baseline p85. |
| Lưu trữ | ClickHouse, Parquet data lake, Tile38 | Lịch sử truy vấn nhanh, kho dữ liệu thô cho batch, tra cứu không gian. |
| Trình bày | Grafana, Kafka UI, `/map` | Dashboard, quan sát topic, bản đồ demo. |

## 2.4 Vì sao chọn công nghệ này

| Công nghệ | Lý do chọn | Đánh đổi |
|---|---|---|
| **Kafka** | Log bền vững, phát lại được, phân vùng theo khóa, nhiều consumer độc lập. Rất hợp luồng GPS. | Vận hành nặng hơn hàng đợi đơn giản; ở đây chỉ chạy 1 broker nên chưa có nhân bản. |
| **Go cho Location Service** | Goroutine nhẹ, hợp việc nhiều I/O song song (gọi GraphHopper). Một binary nhỏ. | Phải tự viết phần consumer, shard worker (dùng franz-go). |
| **GraphHopper** | Map matching mã nguồn mở, dùng dữ liệu OSM, có profile `car` và `motorcycle`. Bản fork bổ sung `traversal_key`, `max_speed_kmh`, `eligible_for_traffic` vào kết quả `/match`. | Tốn RAM (heap tới 5 GB cho Việt Nam); là điểm nghẽn khi tải cao. |
| **Tile38** | Lưu hình học cạnh đường, truy vấn theo vùng/điểm gần nhất, phục vụ bản đồ demo. | Chỉ là phần phụ trợ; luồng chính không phụ thuộc Tile38. |
| **Spark Structured Streaming** | Cửa sổ event-time, watermark cho dữ liệu đến muộn, cùng API với batch, có checkpoint. | Micro-batch nên độ trễ tối thiểu khoảng vài giây. |
| **Parquet data lake** | Định dạng cột, nén tốt, Spark đọc nhanh, tách lưu trữ khỏi tính toán. | Nhiều file nhỏ vì ghi mỗi 30 giây; chưa có compaction. |
| **ClickHouse** | Cột, rất nhanh với truy vấn tổng hợp theo thời gian; `ReplacingMergeTree` phù hợp ghi cập nhật lặp. | Không thiết kế cho cập nhật từng dòng; phải dùng `FINAL` hoặc `argMax` khi đọc. |
| **Grafana** | Datasource ClickHouse có sẵn, dashboard dựng bằng file JSON provisioning. | Chỉ hiển thị, không tô màu đường trên bản đồ. |
| **Docker Compose** | Một lệnh dựng cả hệ thống, chia profile để bật tắt từng nhóm. | Một máy; chưa có điều phối nhiều node như Kubernetes. |

Vì sao không dùng **Flink**? Flink có độ trễ thấp hơn (xử lý từng bản ghi) và quản lý trạng thái tốt, nhưng Spark cho phép dùng chung một công cụ cho cả streaming lẫn batch baseline, nên hợp kiến trúc Lambda hơn và đỡ phải học hai hệ thống. Nếu cần độ trễ dưới vài giây thì đổi job streaming sang Flink, các phần còn lại giữ nguyên vì chỉ phụ thuộc vào topic `gps.matched`.

## 2.5 Ranh giới giữa các khối (hợp đồng)

| Ranh giới | Hợp đồng |
|---|---|
| Thiết bị → Location Service | HTTP JSON, trường theo `gps.RequestPayload` (xem file 03). Kết quả `202` + danh sách bản ghi bị từ chối. |
| Location Service → Kafka | Message JSON, key = `driver_id`. |
| Map matcher → GraphHopper | `POST /match` (body GPX) với `traversal_keys=true`, `gps_accuracy`; trả `matched_points`. |
| Kafka `gps.matched` → Spark | JSON một dòng mỗi quan sát, schema `OBSERVATION_SCHEMA` trong `congestion_stream.py`. |
| Spark → ClickHouse | HTTP `INSERT ... FORMAT JSONEachRow` vào `traffic.congestion_states`. |
| Spark batch → Spark streaming | Thư mục Parquet `/lake/baseline/run=<epoch>` (ghi vào thư mục tạm rồi đổi tên để không bao giờ đọc bản dở dang). |

Vì mọi ranh giới là *topic hoặc file có schema*, có thể thay từng khối (ví dụ thay Spark bằng Flink, hoặc thay simulator bằng thiết bị thật) mà không đụng phần còn lại.

## 2.6 Sơ đồ triển khai (Docker Compose)

| Profile | Dịch vụ | Mục đích |
|---|---|---|
| (mặc định) | kafka, kafka-init, kafka-ui, tile38, graphhopper, location-service | Lõi xử lý GPS. |
| `sim` | gps-simulator | Nguồn dữ liệu mô phỏng. |
| `replay` | gps-replayer | Phát lại file CSV vào Kafka. |
| `analytics` | clickhouse, spark-master, spark-worker ×2, spark-stream, grafana | Phân tích, lưu trữ, dashboard. |
| `batch` | spark-baseline (kèm master và worker) | Job tính tốc độ chuẩn, chạy theo yêu cầu. |

Mạng nội bộ `traffic-network`; volume bền vững cho Kafka, ClickHouse, Grafana, Tile38, cache đồ thị GraphHopper và data lake `lake`.
