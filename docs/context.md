# Context cho AI làm việc với Vinsmart Future Traffic System

## 1. Mục đích của tài liệu

Tài liệu này là điểm bắt đầu cho AI hoặc lập trình viên mới khi tiếp tục dự án.
Nó mô tả trạng thái đang tồn tại trong source code, không chỉ kiến trúc dự kiến.

Khi thông tin mâu thuẫn, ưu tiên theo thứ tự:

1. Source code và test hiện tại.
2. `traffic-system/docker-compose.yml`.
3. File cấu hình đang được mount vào container.
4. Tài liệu trong `docs/`.
5. `traffic-system/README.md`.

Một số tài liệu cũ chưa được cập nhật sau khi Kafka, nhiều worker và hai
GraphHopper replica được bổ sung. Không được triển khai dựa riêng vào README.

## 2. Mục tiêu nghiệp vụ

Hệ thống nhận chuỗi GPS của tài xế, bám các điểm GPS lên mạng đường có hướng,
tổng hợp tốc độ quan sát theo cạnh đường và cập nhật trạng thái giao thông để có
thể truy vấn theo không gian.

Phạm vi đã triển khai:

- Nhận GPS hàng loạt dưới dạng CSV qua HTTP.
- Validate và chuẩn hóa GPS.
- Đưa dữ liệu vào Kafka để xử lý bất đồng bộ.
- Gom trace GPS riêng theo tài xế.
- Map matching bằng GraphHopper.
- Tổng hợp congestion theo directed GraphHopper edge.
- Cập nhật field traffic lên geometry đã import trong Tile38.
- Thu thập performance metrics và có công cụ benchmark.

Phạm vi chưa thấy được triển khai hoàn chỉnh:

- API bbox/GeoJSON để frontend đọc trạng thái traffic.
- Frontend hiển thị bản đồ traffic.
- Travel Time Index dựa trên traversal enter/exit thực tế.
- Free-flow baseline học từ dữ liệu lịch sử.
- Confidence và ngưỡng số driver tối thiểu.
- TTL hoặc cơ chế chuyển traffic cũ về `unknown`.
- Lưu bền vững buffer trace/congestion khi process restart.

## 3. Cấu trúc repository cần quan tâm

```text
vinsmartfuture/
├── docs/                              Tài liệu thiết kế và benchmark
├── task/                              Nhật ký/checkpoint kỹ thuật
└── traffic-system/
    ├── docker-compose.yml             Cấu hình runtime hiện tại
    ├── data/                          OSM, GPS mẫu, graph export, benchmark
    ├── services/
    │   ├── location-service/          Pipeline chính viết bằng Go
    │   ├── graphhopper/               Source GraphHopper đã được tùy biến
    │   └── tile38/                    Image/config Tile38
    └── tools/gps-benchmark/           Công cụ bắn tải và thu metric
```

Các file đầu tiên nên đọc:

- `traffic-system/docker-compose.yml`
- `traffic-system/services/location-service/main.go`
- `traffic-system/services/location-service/config.go`
- `traffic-system/services/location-service/internal/location/model.go`
- `traffic-system/services/location-service/internal/location/api.go`
- `traffic-system/services/location-service/internal/location/canonical.go`
- `traffic-system/services/location-service/internal/location/match.go`
- `traffic-system/services/location-service/internal/location/congestion.go`
- `traffic-system/services/location-service/internal/graphhopper/client.go`
- `traffic-system/services/graphhopper/config/config.yml`
- `docs/performance.md`

## 4. Kiến trúc runtime hiện tại

```text
GPS CSV client
    |
    | POST /locations
    v
Location Service HTTP API
    |
    | CanonicalEvent, key = driver_id
    v
Kafka gps.raw.v2
    |
    | 8 match workers trong cùng location-service process
    v
Trace buffer theo driver_id trong RAM
    |
    | GPX trace, round-robin
    v
GraphHopper replica 1 / replica 2
    |
    | MatchedObservation
    v
Kafka gps.matched.v2
    |
    | 4 congestion workers trong cùng location-service process
    v
Congestion window trong RAM
    |
    | Tile38 FSET
    v
Directed graph edge trong Tile38
```

Các service/role trong Compose:

| Thành phần | Vai trò |
|---|---|
| `location-service` | HTTP ingestion, match workers, congestion workers |
| `kafka` | Event stream giữa các bước |
| `kafka-init` | Tạo topic rồi kết thúc |
| `graphhopper-1`, `graphhopper-2` | Hai replica map matching |
| `tile38` | Spatial store và field traffic |
| `cadvisor`, `kafka-ui` | Chỉ bật với profile `perf` |

## 5. Luồng dữ liệu và hợp đồng

### 5.1. HTTP CSV đến CanonicalEvent

```text
Client
→ CSV đúng 19 cột
→ parse + validate + canonicalize
→ CanonicalEvent JSON
→ Kafka gps.raw.v2
```

Endpoint:

- `POST /locations`: nhận CSV, giới hạn body 10 MiB.
- `GET /health`: health đơn giản của HTTP process.
- `GET /metrics/performance`: snapshot metric trong RAM.

Header CSV phải chứa chính xác các cột sau; thứ tự có thể thay đổi nhưng không
được thiếu, lặp hoặc thêm cột lạ:

```text
driver_id,t_timestamp,lat,lng,bearing,bearing_acc,horizontal_acc,speed,
speed_acc,time_delta,vertical_acc,status,vehicle_type,time,timestamp,
altitude,side,delta_time,distance
```

Quy tắc đáng chú ý:

- `lat`: `[-90, 90]`; `lng`: `[-180, 180]`.
- `bearing`: `-1` hoặc `[0, 360)`.
- Accuracy, speed và time delta không được âm.
- `status`: `IN TRIP`, `ONLINE` hoặc `OFFLINE`.
- `vehicle_type`: `car` hoặc `bike`.
- `side`, `delta_time`, `distance` có thể trống.
- `time` được parse với múi giờ cố định UTC+7.
- `t_timestamp` phải có dạng `MM:SS.s` và minute phải khớp với `time`.
- Dòng không hợp lệ được đếm vào `rejected` và bỏ qua; lỗi cấu trúc CSV dừng
  việc đọc request.

HTTP `202` chỉ có nghĩa các event hợp lệ đã được Kafka xác nhận. Nó không có
nghĩa map matching hoặc congestion đã hoàn tất.

Schema nội bộ chính nằm trong `internal/location/model.go`:

```text
CanonicalEvent
├── dữ liệu nguồn: driver, tọa độ, bearing, accuracy, speed, status...
└── RecordedAt: time.Time đã chuẩn hóa UTC
```

Kafka raw record dùng `driver_id` làm key để các điểm của một tài xế có thể ở
cùng partition.

### 5.2. CanonicalEvent đến MatchedObservation

```text
Kafka gps.raw.v2
→ buffer theo driver_id
→ Trace
→ GPX
→ GraphHopper /match
→ MatchedObservation
→ Kafka gps.matched.v2
```

Cấu hình Compose hiện tại:

- 8 match workers.
- 8 point cho một trace.
- 1 overlap point giữa hai trace liên tiếp.
- Khoảng cách thời gian tối đa giữa hai point là 20 giây.
- Driver không hoạt động 2 phút sẽ bị xóa buffer.
- GraphHopper timeout 5 giây.
- Retry lỗi tạm thời từ 100 ms, exponential backoff tối đa 2 giây.
- GPS accuracy gửi GraphHopper là 6 m.
- Profile GraphHopper là `traffic`.
- Graph version là `vietnam-20260730-motorcycle-v1`.

Điểm có `RecordedAt` không tăng bị bỏ qua. Nếu gap lớn hơn giới hạn, buffer cũ
bị xóa và trace bắt đầu lại.

`MatchedObservation` gồm các field quan trọng:

| Field | Ý nghĩa |
|---|---|
| `graph_version` | Version graph đã tạo ID edge |
| `driver_id` | Tài xế nguồn |
| `point_index` | Vị trí point trong trace |
| `recorded_at` | Event time của GPS |
| `speed_mps` | Tốc độ GPS; code đang giả định m/s |
| `matched` | Point có match được hay không |
| `traffic_eligible` | Road class có được dùng cho traffic không |
| `traversal_key` | GraphHopper edge key có chứa chiều |
| `max_speed_mps` | Max speed của edge đổi từ km/h sang m/s |

Kafka matched record ưu tiên dùng key
`graph_version:traversal_key`; nếu không có traversal key thì dùng `driver_id`.

Raw offset chỉ được commit sau khi record đã được xử lý và matched observation
đã publish thành công. Lỗi permanent hiện có thể làm worker trả lỗi, sau đó
`main.go` gọi `log.Fatal` và dừng toàn bộ process.

### 5.3. MatchedObservation đến Tile38

```text
Kafka gps.matched.v2
→ lọc observation hợp lệ
→ bucket theo graph_version + traversal_key
→ median speed trong window
→ ratio + score + level
→ FSET directed edge trong Tile38
→ commit Kafka offset
```

Observation chỉ được sử dụng nếu:

- `matched == true`.
- `traffic_eligible == true`.
- `status == "IN TRIP"`.
- Có `traversal_key`.
- Có `max_speed_mps`.

Cấu hình hiện tại dùng 4 congestion workers, poll size 1000 và window 3 phút.

Thuật toán đang chạy:

```text
current_speed = median(point speeds)
reference_speed = max_speed_mps
ratio = min(current_speed / reference_speed, 1)
score = 1 - ratio

ratio >= 0.8       => FREE
0.5 <= ratio < 0.8 => SLOW
ratio < 0.5        => CONGESTED
```

Các field ghi bằng `FSET`:

```text
traffic_status
current_speed
reference_speed
ratio
score
level
sample_count
driver_count
updated_at
```

Object ID được suy ra từ traversal key:

```text
edge_id = traversal_key / 2
traversal_key chẵn => hướng f
traversal_key lẻ   => hướng r

<graph_version>_e<edge_id>_<f|r>
```

Compose cấu hình hai collection tương ứng dữ liệu Hà Nội và Thành phố Hồ Chí
Minh. Worker thử cập nhật edge trong từng collection; lỗi `ERR id not found`
được bỏ qua cho tới khi tìm thấy collection chứa edge.

Matched offsets chỉ được commit sau khi toàn bộ bucket đã flush thành công vào
Tile38.

## 6. GraphHopper và dữ liệu graph

GraphHopper trong repository đã được tùy biến, không được giả định là source
upstream nguyên bản.

Các thay đổi quan trọng phục vụ pipeline:

- Profile `car`, `motorcycle` và `traffic`.
- Encoded value `osm_way_id`.
- `/match` trả danh sách `matched_points` ánh xạ về point gốc.
- Mỗi matched point có thể trả `traversal_key`, `eligible_for_traffic` và
  `max_speed_kmh`.
- Có lệnh export directed graph edge ra GeoJSON.
- Edge export và response map matching phải dùng cùng graph/version.

Graph hiện đọc:

```text
/data/osm/source/vietnam-latest.osm.pbf
```

và cache được lưu trong named volume. Thay OSM, encoded values, profile hoặc
logic import có thể yêu cầu đổi graph version và rebuild cache.

`graph_version` là một phần của ID và là invariant quan trọng. Không được cập
nhật observation từ graph version này lên collection được export từ graph
version khác.

## 7. Tile38 và graph edge importer

`cmd/graph-edge-importer` đọc GeoJSONSeq do GraphHopper export, validate feature
rồi import directed edge vào Tile38. Geometry tĩnh và trạng thái traffic động
được lưu trên cùng object edge.

Các thuộc tính quan trọng của edge export gồm:

- `graph_version`
- `edge_id`
- `traversal_key`
- `forward`
- `osm_way_id`
- `distance_m`
- `road_class`
- quyền truy cập car/motorcycle

Importer và graph export phải được xem như một pipeline có version. Khi thay
schema edge, cần truy vết đồng thời producer Java, importer Go, object ID Tile38
và congestion consumer.

## 8. Tính chất xử lý và failure semantics

- API chờ Kafka delivery callback trước khi trả response.
- Map matching và congestion chạy bất đồng bộ sau HTTP response.
- Trace và congestion bucket chỉ nằm trong RAM.
- Kafka consumer tắt auto commit ở cả match và congestion.
- Raw record được commit sau map matching/publish matched.
- Matched record được commit sau Tile38 flush.
- Retry GraphHopper chỉ áp dụng cho network error, timeout, 425, 429 và 5xx.
- Retry hiện không có giới hạn số lần; một worker retry lâu có thể giữ
  partition tương ứng.
- Lỗi permanent trong worker hiện có khả năng kết thúc location-service.
- Health endpoint mới chỉ chứng minh HTTP process trả lời, chưa chứng minh Kafka,
  GraphHopper và Tile38 đều hoạt động end-to-end.

Không mô tả pipeline là exactly-once. Thiết kế hiện có thể phát lại record khi
process dừng trước commit. Các phép cập nhật Tile38 theo object ID có tính chất
ghi đè field, nhưng toàn bộ semantics cần được kiểm tra cho từng thay đổi.

## 9. Performance baseline đã ghi nhận

Theo `docs/performance.md`, benchmark ngày 05/08/2026 đã chạy:

- 20.000 tài xế.
- Một GPS point/tài xế mỗi 5 giây.
- 72 HTTP request trong 6 phút.
- 1.440.000 GPS point, khoảng 4.000 point/giây.
- HTTP thành công 100%.
- Hai GraphHopper đạt tổng khoảng 773 trace/giây.
- Raw và matched Kafka lag về 0 sau run.
- Không có lỗi GraphHopper hoặc Tile38 trong baseline được chọn.

Baseline dùng trace 5 point và GPS accuracy 10, khác cấu hình Compose hiện tại
là trace 8 point và GPS accuracy 6. Một thử nghiệm tăng lên 4 GraphHopper replica
đã thất bại do tranh chấp CPU/RAM và làm latency tăng mạnh. Không suy luận rằng
thêm replica luôn tăng throughput.

## 10. Khoảng cách giữa thiết kế và code hiện tại

`docs/congestion.md` mô tả đích đến tốt hơn:

```text
TTI = actual travel time / free-flow travel time
```

Thiết kế này yêu cầu traversal enter/exit, median travel time, số driver tối
thiểu, confidence và free-flow có version. Code hiện tại chưa làm vậy; nó dùng
median tốc độ point chia cho max speed của edge.

Các khác biệt cần nói rõ trước khi sửa:

1. Code hiện không tính actual traversal travel time.
2. `reference_speed` hiện là OSM/GraphHopper max speed, chưa phải free-flow học
   từ lịch sử.
3. Chưa có minimum sample/driver threshold; một tài xế vẫn có thể tạo level.
4. Chưa trả `unknown` khi thiếu probe.
5. Chưa có confidence hoặc baseline status.
6. Chưa có private-stop, traffic-light hoặc outlier filtering đầy đủ.
7. Chưa có event-time window/watermark cho dữ liệu đến muộn; window hiện dựa
   trên thời gian chạy worker.
8. Chưa có TTL/stale reset cho field traffic trong Tile38.

Không được gọi thuật toán hiện tại là TTI nếu chưa thay đổi hợp đồng và cách
tính.

## 11. Rủi ro và câu hỏi chưa được xác minh

### Đơn vị speed

`MatchedObservation.Speed` được serialize thành `speed_mps`, và max speed được
đổi từ km/h sang m/s. Tuy nhiên tài liệu dữ liệu mẫu từng ghi đơn vị `speed` đầu
vào chưa được xác minh. Đây là blocker cho mọi kết luận congestion chính xác.

Trước khi đổi thuật toán, phải xác nhận producer GPS cung cấp speed theo m/s.

### Tính nhất quán graph

Graph version trong Compose, cache volume, edge export và Tile38 collection phải
khớp nhau. Sai version có thể khiến `FSET` không tìm thấy edge hoặc tệ hơn là
cập nhật sai graph nếu ID bị tái sử dụng.

### Partition và worker state

Mỗi match worker là một Kafka consumer có buffer riêng. Cần kiểm tra kỹ hành vi
rebalance: driver partition chuyển worker có thể làm trace đang gom bị mất khỏi
worker mới cho tới khi Kafka replay hoặc có đủ point mới.

### Dữ liệu cũ

Không có cơ chế tự đưa edge về `unknown`. Nếu một khu vực không còn GPS, trạng
thái Tile38 cũ có thể tồn tại vô hạn.

### Tài liệu lỗi thời

- `traffic-system/README.md` vẫn nói ba service, GraphHopper đơn và Gin; code HTTP
  hiện dùng `net/http` và Compose có Kafka cùng hai GraphHopper replica.
- `docs/flow_congestion.md` nói trace 5 point và window 10 giây; Compose hiện là
  8 point và 3 phút.
- Luôn đối chiếu lại source và Compose trước khi triển khai.

## 12. Test và kiểm chứng

Location Service có unit test cho:

- API và CSV behavior.
- Match buffer, overlap, gap reset và cleanup tài xế.
- Retry lỗi GraphHopper tạm thời/permanent.
- Chuyển broken sequence thành unmatched observations.
- Congestion calculation và trường hợp edge nằm ở collection khác.
- Performance metric snapshot.
- Công cụ sinh Vegeta target.

Khi thay đổi code, kiểm chứng theo phạm vi nhỏ nhất:

1. Chạy unit test package liên quan.
2. Kiểm tra schema JSON/Kafka nếu thay model.
3. Kiểm tra một trace mẫu qua GraphHopper nếu thay matching.
4. Kiểm tra field thực tế trong Tile38 nếu thay congestion/importer.
5. Chỉ chạy benchmark sau khi correctness test thành công.
6. Không coi HTTP `202`, container healthy hoặc exit code 0 là bằng chứng end-to-end.

Với pipeline dữ liệu, báo cáo tối thiểu:

- Số record nhận, reject và publish.
- Raw consume/commit.
- Trace tạo và match lỗi/retry.
- Matched observation publish/consume.
- Observation được dùng và lý do bị bỏ qua.
- Bucket flush, Tile38 update/missing/error.
- Kafka lag cuối lần chạy.
- Một vài output mẫu được đối chiếu với graph version và edge thật.

## 13. Quy tắc khi AI tiếp tục dự án

Trước khi sửa:

1. Xác định đúng boundary cần thay: ingestion, schema, matching, congestion,
   storage hay query API.
2. Mô tả luồng `producer → input schema → xử lý → output schema → consumer →
   storage/side effect`.
3. Truy vết mọi field mới qua nơi tạo, Kafka schema, nơi đọc và nơi lưu.
4. Xác nhận đơn vị, timezone, nullability, ID và graph version.
5. Nêu cách kiểm chứng bằng output thực tế.

Trong khi sửa:

- Ưu tiên thay đổi nhỏ nhất nhưng hoàn chỉnh.
- Không đồng thời thay schema, thuật toán và storage nếu chưa có hợp đồng rõ.
- Không tự gộp schema nội bộ với schema lưu trữ Tile38.
- Không sửa source GraphHopper như thể đó là dependency không liên quan; các
  response extension là hợp đồng với Go client.
- Không xóa named volume hoặc rebuild/import toàn bộ dữ liệu nếu chưa xác định
  chính xác target và khả năng khôi phục.
- Giữ `graph_version` trong mọi ID và message liên quan đến edge.
- Không tự thêm field dự phòng chưa có consumer thực tế.

Sau khi sửa:

- Báo file và logic đã thay đổi.
- Nêu hành vi trước/sau.
- Nêu input/output thực tế đã kiểm tra.
- Nói rõ phần nào chưa được kiểm chứng.
- Nếu output khác dự kiến, dừng lại thay vì tiếp tục sang bước tiếp theo.

## 14. Hướng phát triển hợp lý tiếp theo

Nếu mục tiêu là hoàn thiện sản phẩm traffic, nên tách thành các checkpoint:

1. Xác minh đơn vị và chất lượng GPS đầu vào.
2. Đánh giá độ chính xác matched edge/direction trên fixture GPS thật.
3. Thêm minimum driver/sample policy và trạng thái `unknown` cho thuật toán hiện
   tại.
4. Thêm TTL hoặc stale-state policy cho Tile38.
5. Thiết kế traversal schema để tính enter/exit travel time.
6. Chuyển từ point-speed ratio sang TTI với free-flow baseline có version.
7. Xây API bbox/GeoJSON đọc traffic từ Tile38.
8. Sau khi API ổn định mới xây frontend và benchmark end-to-end lại.

Không nên chuyển thẳng sang TTI bằng cách thay một công thức trong
`calculateCongestion`. TTI yêu cầu thay đổi dữ liệu trung gian từ point
observation sang traversal, cùng quy tắc event time, deduplication, sample
quality và baseline.

## 15. Tài liệu liên quan

- `docs/traffic_structure.md`: kiến trúc feature-first/strategy ban đầu.
- `docs/feature_gps.md`: ý nghĩa các field GPS mẫu.
- `docs/congestion.md`: định hướng TTI và free-flow.
- `docs/flow_congestion.md`: mô tả pipeline cũ, cần đối chiếu code.
- `docs/performance.md`: benchmark gần nhất và giới hạn tài nguyên.
- `docs/graphhopper-map-matching-notes.md`: giải thích HMM/Viterbi GraphHopper.
- `task/2026-07-21-hanoi-osm-segments-tile38.md`: lịch sử pipeline OSM/Tile38
  giai đoạn đầu; một phần đã được kiến trúc directed graph edge mới thay thế.

## 16. Tóm tắt một câu

Hệ thống hiện là pipeline GPS bất đồng bộ có version:

```text
CSV → CanonicalEvent → Kafka → trace → GraphHopper directed edge
→ MatchedObservation → Kafka → median point-speed congestion → Tile38
```

Nó đã có baseline throughput tốt, nhưng muốn gọi là hệ thống congestion hoàn
chỉnh thì còn phải xác minh đơn vị GPS, chất lượng matching, chính sách
confidence/unknown/stale và chuyển dần sang traversal-based TTI.
