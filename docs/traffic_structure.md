# Cấu trúc Traffic System

## Kiến trúc

Dự án sử dụng **Feature-first Pipeline với Matching Strategy**.

```text
GPS request
→ validate và canonicalize
→ CanonicalEvent
→ Matching Strategy
→ MatchedObservation
→ congestion
→ lưu và trả kết quả
```

Matching Strategy cho phép thay đổi phương pháp map matching:

```text
GraphHopper:
CanonicalEvent → buffer → Trace → GraphHopper → MatchedObservation

Tile38 Point:
CanonicalEvent → tìm edge gần GPS → chấm điểm → MatchedObservation
```

Pipeline và congestion chỉ sử dụng `MatchedObservation`, không phụ thuộc response riêng của GraphHopper hoặc Tile38.

## Cấu trúc dự kiến

Đây là cấu trúc định hướng ở cấp package. Tên và số lượng file chỉ được quyết định khi bắt đầu code.

```text
traffic-system/
├── docker-compose.yml
│
├── data/
│   ├── gps/
│   ├── osm/
│   └── matching-evaluation/
│
├── services/
│   ├── graphhopper/
│   ├── tile38/
│   │
│   └── location-service/
│       ├── cmd/
│       │   ├── gps-api/
│       │   ├── matching-worker/
│       │   ├── congestion-worker/
│       │   └── matching-eval/
│       │
│       ├── internal/
│       │   ├── gps/
│       │   ├── trace/
│       │   ├── matching/
│       │   │   ├── graphhopper/
│       │   │   └── tile38point/
│       │   ├── traffic/
│       │   ├── pipeline/
│       │   ├── evaluation/
│       │   ├── httpapi/
│       │   ├── eventstream/
│       │   ├── tile38/
│       │   └── config/
│       │
│       ├── testdata/
│       │   └── matching/
│       │
│       ├── go.mod
│       ├── go.sum
│       └── Dockerfile
│
└── tools/
    └── gps-benchmark/
```

## Trách nhiệm package

| Package | Trách nhiệm |
|---|---|
| `gps` | Validate và chuyển GPS đầu vào thành `CanonicalEvent` |
| `trace` | Buffer GPS theo tài xế và tạo trace cho strategy cần chuỗi điểm |
| `matching` | Định nghĩa đầu ra chung và chọn phương pháp map matching |
| `matching/graphhopper` | Dùng trace để gọi GraphHopper rồi chuyển kết quả sang output chung |
| `matching/tile38point` | Dùng vị trí và hướng của từng GPS để tìm edge phù hợp trong Tile38 |
| `pipeline` | Điều phối dữ liệu giữa các bước |
| `traffic` | Gom observation và tính trạng thái giao thông |
| `evaluation` | Chạy cùng dữ liệu qua nhiều strategy và so sánh kết quả |
| `httpapi` | Nhận request và trả HTTP response |
| `eventstream` | Giao tiếp với Kafka hoặc message stream |
| `config` | Đọc và kiểm tra cấu hình |

## Pattern dự kiến

| Pattern | Áp dụng |
|---|---|
| Pipeline | Luồng GPS → matching → congestion |
| Strategy | Chọn GraphHopper, Tile38 Point hoặc phương pháp khác |
| Adapter | Chuyển output riêng của từng matcher sang `MatchedObservation` |
| Sliding Window | Gom GPS thành trace khi strategy yêu cầu |
| Worker Pool | Giới hạn số tác vụ map matching chạy đồng thời |

Pattern chỉ được triển khai khi bắt đầu viết phần code cần sử dụng nó.

## Nguyên tắc phụ thuộc

- `gps` không phụ thuộc matching.
- `trace` không phụ thuộc GraphHopper.
- Pipeline không chứa thuật toán map matching.
- Congestion không đọc response riêng của GraphHopper hoặc Tile38.
- Mọi strategy phải trả output matching chung.

## Thứ tự triển khai

```text
gps
→ hợp đồng MatchedObservation
→ trace
→ matching/graphhopper
→ pipeline
→ evaluation
→ matching/tile38point
→ congestion
```
