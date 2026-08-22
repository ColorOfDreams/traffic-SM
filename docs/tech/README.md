# Tech docs — mục lục

Bộ tài liệu kỹ thuật cho pipeline:

```text
GPS ingestion → map matching → congestion → Tile38 → UI/routing
```

## Trạng thái runtime

Từ ngày 14/08/2026, code, test và `docker-compose.yml` dùng cùng hợp đồng congestion:

- Giữ các observation trong 5 phút gần nhất theo `recorded_at`.
- Tính và publish tối đa một lần mỗi 5 phút cho mỗi segment.
- Car và bike là hai measurement độc lập; mỗi loại đủ dữ liệu khi có ít nhất 5 driver.
- Một accumulator cho mỗi segment/type/window 5 phút, time-weighted average theo từng `recorded_at`; distinct driver chỉ kiểm tra sufficiency.
- Nhãn congestion được publish trực tiếp, không dùng state machine xác nhận hai tick; TripGate lifecycle là state machine riêng trước map matching.
- Fallback chạy độc lập: lần đầu ở phút 6, sau đó mỗi 3 phút tới `FREE`.
- API bắt buộc chọn `vehicle_type=car|bike` và không trả trạng thái overall trộn.

| File | Nội dung |
|---|---|
| [TECHNICAL_OVERVIEW.md](TECHNICAL_OVERVIEW.md) | Bản kỹ thuật cô đọng: kiến trúc, schema, runtime và hiệu năng hiện tại |
| [../../techdocs/technical-degisn.md](../../techdocs/technical-degisn.md) | Technical design as-built đầy đủ và các giới hạn đã biết |
| [00-overview.md](00-overview.md) | Context, phạm vi và kiến trúc tổng quan |
| [01-folder-structure.md](01-folder-structure.md) | Cấu trúc repository |
| [02-schema.md](02-schema.md) | Schema event, observation, aggregation và Tile38 |
| [03-kafka.md](03-kafka.md) | Topic, key, partition và consumer group |
| [04-gps-ingestion.md](04-gps-ingestion.md) | Input/output GPS ingestion |
| [05-map-matching.md](05-map-matching.md) | Input/output map matching |
| [06-congestion.md](06-congestion.md) | Thuật toán congestion 5 phút và fallback |
| [07-sequence-diagrams.md](07-sequence-diagrams.md) | Sequence diagram các luồng chính |
| [08-open-decisions.md](08-open-decisions.md) | Quyết định đã chốt và việc còn phải đo |
| [09-hld-diagram.md](09-hld-diagram.md) | HLD diagram bằng Mermaid |
| [10-performance-and-optimization.md](10-performance-and-optimization.md) | Full-pipeline/direct benchmark, bottleneck và A/B tối ưu RAM |

Tài liệu nghiệp vụ chi tiết nằm tại [`docs/congestion.md`](../congestion.md); kiến trúc tổng thể nằm tại [`docs/architecture.md`](../architecture.md).

## Quy ước

- `recorded_at` là thời gian của observation, lưu UTC và dùng để loại mẫu ngoài lookback.
- `driver_count` là số tài xế phân biệt: exact đến 20, sau đó là ước lượng HLL; không phải số GPS point.
- `traversal_key` định danh directed edge; hai chiều được tính độc lập.
- Giá trị chưa được đo bằng replay production phải được ghi rõ là giả định hoặc quyết định mở.
