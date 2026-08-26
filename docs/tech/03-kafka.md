# Kafka

Nguồn: `docker-compose.yml` (service `kafka`, `kafka-init`, env của `location-service`).

## Broker

- Service `kafka`, image `apache/kafka:4.3.1`, KRaft mode (`KAFKA_PROCESS_ROLES: broker,controller`), không cần Zookeeper.
- Port host `19092:9092`; listener nội bộ giữa các container: `kafka:29092` — đây là địa chỉ `location-service` dùng qua `KAFKA_BROKERS`.
- `KAFKA_AUTO_CREATE_TOPICS_ENABLE: "false"` — topic phải được tạo tường minh bởi `kafka-init`.
- `KAFKA_NUM_PARTITIONS: "8"` (giá trị mặc định cluster; từng topic vẫn khai partition riêng khi tạo).
- `KAFKA_HEAP_OPTS: -Xms256m -Xmx768m`.

## Topic

`kafka-init` tạo 5 topic, mỗi topic `--partitions 8 --replication-factor 1`:

| Topic | Dùng thật (theo env location-service) |
|---|---|
| `gps.raw.v2` | Có — `KAFKA_RAW_TOPIC` |
| `gps.matched.v2` | Có — `KAFKA_MATCHED_TOPIC` |
| `driver.trip-gate.v1` | Có — `KAFKA_TRIP_GATE_TOPIC`, `cleanup.policy=compact` |
| `gps.raw` | Không — chỉ là default cứng trong `config.go`, compose ghi đè sang `.v2` |
| `gps.matched` | Không — tương tự |

**8 partition là giới hạn scale ngang** của cả match worker lẫn congestion worker — đã ghi nhận là rủi ro ở quy mô ~150.000 driver toàn quốc (xem [08-open-decisions.md](08-open-decisions.md)).

## Producer/consumer — chỉ nằm trong `location-service`

Grep xác nhận `simulator-service` và `ui` không import Kafka, không tham chiếu tên topic — chúng chỉ nói chuyện HTTP với `location-service` (`TARGET_URL: http://location-service:8080/locations`).

```text
POST /locations (api.go:119)
  → produce gps.raw.v2, key = driver_id
    (main.go:42 khởi tạo client; internal/kafka/client.go)

match worker (internal/location/match.go)
  → consumer group KAFKA_MATCHER_GROUP = "location-map-matching-raw-v2"
  → consume gps.raw.v2 (match.go:104-105)
  → gọi GraphHopper, tạo MatchedObservation
  → produce gps.matched.v2 (ProduceSync, match.go:402)
  → khi lifecycle phase đổi, produce driver.trip-gate.v1, key = driver_id

congestion worker (internal/location/congestion.go)
  → consumer group KAFKA_CONGESTION_GROUP = "location-congestion-matched-v2"
  → consume gps.matched.v2 (congestion.go:128-130)
  → ghi Tile38
```

Key của `gps.matched.v2` là `graph_version:traversal_key` (không phải `driver_id` như topic raw). Key này bảo đảm mọi observation của cùng một segment vào cùng partition/consumer owner, cần thiết cho accumulator event-time 5 phút.

## Env liên quan (từ `docker-compose.yml`, service `location-service`)

```text
KAFKA_BROKERS            = kafka:29092
KAFKA_RAW_TOPIC           = gps.raw.v2
KAFKA_MATCHED_TOPIC       = gps.matched.v2
KAFKA_TRIP_GATE_TOPIC     = driver.trip-gate.v1
KAFKA_MATCHER_GROUP       = location-map-matching-raw-v2
KAFKA_CONGESTION_GROUP    = location-congestion-matched-v2
MATCH_COUNT               = 8       # số worker match (goroutine) song song
MATCH_POLL_SIZE           = 100
CONGESTION_COUNT          = 4       # số worker congestion song song
CONGESTION_POLL_SIZE      = 1000
CONGESTION_WINDOW          = 5m     # giữ dữ liệu 5 phút gần nhất
CONGESTION_UPDATE_INTERVAL = 5m     # tính/publish mỗi 5 phút
```

Client wrapper dùng `github.com/twmb/franz-go/pkg/kgo`, `kgo.MaxBufferedRecords(50000)`, `kgo.RecordDeliveryTimeout(10*time.Second)` (`internal/kafka/client.go:19` trở đi).

## Cấu hình runtime

Compose khóa window/update ở `5m/5m`. Matcher safe frontier không vượt qua raw GPS đầu tiên còn nằm trong TripGate/trace/lookahead. Congestion safe frontier không vượt qua matched observation đầu tiên thuộc accumulator chưa final.

TripGate state được materialize trong RAM để xử lý nhanh và changelog vào compacted topic `driver.trip-gate.v1`. Topic này chỉ giữ lifecycle state mới nhất theo driver; logical congestion window vẫn nằm trong congestion worker. Tile38 chỉ giữ snapshot traffic mới nhất.

Kafka chỉ bảo đảm partition ownership/order trong phạm vi partition. Chính sách xử lý event đến muộn so với `recorded_at` vẫn cần watermark/grace rõ ràng; xem [08-open-decisions.md](08-open-decisions.md).
