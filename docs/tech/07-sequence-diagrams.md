# Sequence diagrams

## 1. GPS ingestion và map matching

```mermaid
sequenceDiagram
    participant Src as GPS source
    participant API as location-service /locations
    participant Raw as Kafka gps.raw.v2
    participant Match as match worker
    participant GH as GraphHopper
    participant Matched as Kafka gps.matched.v2

    Src->>API: POST CSV batch
    API->>API: validate and normalize
    API->>Raw: produce key=driver_id
    API-->>Src: 202 counters
    Raw->>Match: consume by driver partition
    Match->>Match: buffer; flush 30s or gap >20s
    Match->>GH: match car/motorcycle trace
    GH-->>Match: matched path
    Match->>Matched: produce key=graph_version:traversal_key
```

## 2. Congestion event-time window 5 phút

```mermaid
sequenceDiagram
    participant K as Kafka gps.matched.v2
    participant C as congestion worker
    participant B as In-memory buckets
    participant T as Tile38
    participant R as UI / routing consumer

    loop continuously
        K->>C: MatchedObservation
        C->>C: validate and deduplicate
        C->>B: group segment/type/driver
        B->>B: update weighted_ratio_sum, total_weight + distinct-driver HLL
        C->>C: retain latest offset per Kafka partition
    end
    Note over C,B: window_end + grace 90s
    C->>B: select accumulator của window vừa đủ điều kiện final
    C->>C: time-weighted average ratio
    loop independently for car and bike
        alt selected type has >= 5 drivers
            C->>C: score=1-ratio và classify
            C->>T: FSET type-prefixed status, sufficient=1
            T-->>R: latest status for that vehicle type
        else selected type is below 5
            C->>T: type-prefixed sufficient=0; retain/fallback
        end
    end
    C->>K: commit safe offset trước accumulator chưa final sớm nhất
```

Ghi chú: offset hiện chỉ commit trong flush. Consume counter có thể đã tăng nhưng Kafka group lag vẫn phản ánh phần chưa commit giữa hai boundary; không được diễn giải trực tiếp thành processing backlog.

## 3. Fallback 6 phút rồi 3 phút/bậc

```mermaid
sequenceDiagram
    participant Clock as 1-minute fallback scheduler
    participant C as congestion display state
    participant T as Tile38

    Note over C: each vehicle type owns its last sufficient state
    Clock->>C: elapsed < 6m
    C-->>T: keep CONGESTED
    Clock->>C: elapsed = 6m
    C->>T: SLOW, fallback_step=1
    Clock->>C: elapsed = 9m
    C->>T: MODERATE, fallback_step=2
    Clock->>C: elapsed = 12m
    C->>T: FREE, fallback_step=3
```

## 4. UI đọc trạng thái

```mermaid
sequenceDiagram
    participant UI as MapLibre UI
    participant API as /ui/traffic/query
    participant T as Tile38

    UI->>UI: collect visible traversal_key values
    UI->>API: vehicle_type=car|bike + keys in chunks
    API->>T: GET WITHFIELDS
    T-->>API: prefixed fields for both types
    API-->>UI: only requested vehicle state per traversal_key
    UI->>UI: update feature state and color
```
