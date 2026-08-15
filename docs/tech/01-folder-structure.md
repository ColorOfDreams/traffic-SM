# Cấu trúc thư mục

## Top-level (`traffic-system/`)

| Thư mục/file | Nội dung |
|---|---|
| `services/` | Toàn bộ service (Go services, GraphHopper vendor, Tile38, UI) |
| `data/` | Dữ liệu chạy: `osm/` (map nguồn + graph-cache GraphHopper cho `vietnam-20260730-motorcycle-v1`), `gps-fake/` (CSV GPS giả lập dùng cho location-service và simulator-service), `benchmark-results/`, `map-matching-cases/` (fixture test map matching), `tile38-load-test/` |
| `tools/` | Script vận hành/đo hiệu năng: `gps-benchmark/`, `e2e-observe.ps1`, `reset-tile38-traffic.ps1` |
| `docs/` | Tài liệu nghiệp vụ/kiến trúc (bao gồm thư mục `tech/` này) |
| `docker-compose.yml`, `docker-compose.perf.yml` | Compose chính và override cho benchmark hiệu năng |
| `.gitmodules` | `services/graphhopper` là git submodule |

## `services/`

| Service | Vai trò |
|---|---|
| `location-service` | Service lõi: HTTP ingestion, Kafka produce/consume GPS raw + matched, client gọi GraphHopper, tính congestion, client Tile38, API phục vụ UI |
| `simulator-service` | Sinh/replay GPS trace, gọi HTTP tới `location-service` (không dùng Kafka trực tiếp) |
| `graphhopper` | GraphHopper upstream (submodule, ~18k file) — chỉ `Dockerfile` và `config/` được tùy biến cho project này |
| `tile38` | Dockerfile đóng gói Tile38 |
| `ui` | Frontend Vite/React hiển thị bản đồ và dashboard |

## `services/location-service/`

| Path | Nội dung |
|---|---|
| `main.go` | Entrypoint: khởi tạo config, Kafka producer, HTTP server |
| `config.go` | `appConfig` + `loadConfig()` — toàn bộ biến môi trường (Kafka, GraphHopper, Tile38, congestion, tuning matching) |
| `cmd/canonical-audit/main.go` | CLI audit chất lượng CanonicalEvent |
| `cmd/gps-vegeta-targets/` | Thư mục dự trữ, hiện chưa có `main.go` |
| `cmd/graph-edge-importer/main.go` | CLI import geometry edge tĩnh vào Tile38 |
| `cmd/matcher-compare/main.go` | CLI so sánh output giữa các matcher |
| `cmd/performance-controller/` | Thư mục dự trữ, hiện trống |
| `internal/graphhopper/client.go` | Client HTTP gọi GraphHopper map matching |
| `internal/kafka/client.go` | Wrapper Kafka producer (dùng `franz-go`) |
| `internal/tile38/client.go` | Client Tile38 mức thấp |
| `internal/tile38match/client.go` | Matcher thay thế dựa trên Tile38 (chọn qua `MATCHER_KIND=tile38`, mặc định dùng GraphHopper) |
| `internal/location/model.go` | `CanonicalEvent`, `Trace`, `MatchStatus`, `MatchedObservation` — xem [02-schema.md](02-schema.md) |
| `internal/location/api.go` | Handler HTTP `/locations` |
| `internal/location/canonical.go` | Logic chuẩn hóa/lọc GPS thô thành CanonicalEvent |
| `internal/location/match.go` | Consumer topic raw, gom trace theo driver, gọi GraphHopper, producer topic matched |
| `internal/location/congestion.go` | Consumer topic matched, gom bucket theo segment, tính trạng thái, ghi Tile38 |
| `internal/location/metrics.go` | Metrics kiểu Prometheus cho pipeline match/congestion |
| `internal/ui/api.go` | Endpoint HTTP phục vụ UI (chung) |
| `internal/ui/traffic_api.go` | Endpoint `POST /ui/traffic/query`, đọc field Tile38 |
| `internal/ui/model.go` | DTO response cho UI API |
| `internal/ui/e2e_test_api.go` | Harness test end-to-end (cũng gọi `producer.Produce`) |

Mỗi file `*.go` kể trên có `*_test.go` tương ứng cùng thư mục.
