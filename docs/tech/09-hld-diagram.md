# HLD diagrams

Ngày cập nhật: 17/08/2026.

## 1. System context

```mermaid
flowchart LR
    GPS[GPS devices / simulator] --> LS[location-service]
    LS <--> K[(Kafka)]
    LS <--> GH[GraphHopper x2]
    LS --> T[(Tile38)]
    UI[Map / performance UI] --> LS
    T -. traffic snapshot .-> RT[External routing / ETA]

    subgraph Scope[Traffic-system]
        LS
        K
        GH
        T
        UI
    end

    RT:::external
    classDef external stroke-dasharray: 5 5
```

Routing/ETA chỉ là consumer ngoài phạm vi; hệ thống này tạo traffic snapshot nhưng không quyết định reroute.

## 2. Container/component view

```mermaid
flowchart TB
    API[POST /locations]
    CAN[Canonicalize + quality filter]
    RAW[(gps.raw.v2 / 8 partitions)]
    RESTORE[Restore TripGate state]
    GATE[TripGate per driver]
    GST[(driver.trip-gate.v1 compacted)]
    MATCH[Trace matcher x8 / 30s]
    GH[GraphHopper x2]
    MAT[(gps.matched.v2 / 8 partitions)]
    CONG[Congestion workers x4]
    MICRO[5m event-time accumulator + exact/HLL + Bloom]
    WINDOW[Rolling 5m / publish 5m]
    FB[Fallback scheduler 1m]
    TILE[(Tile38 edge collections)]
    TRAFFIC[Traffic API]
    UI[MapLibre UI]

    API --> CAN --> RAW
    GST --> RESTORE --> GATE
    RAW --> GATE
    GATE --> GST
    GATE --> MATCH
    MATCH <--> GH
    MATCH --> MAT --> CONG --> MICRO --> WINDOW
    WINDOW -->|sufficient snapshot| TILE
    CONG --> FB -->|6m then 3m/step| TILE
    TILE --> TRAFFIC --> UI
```

## 3. TripGate view

```mermaid
stateDiagram-v2
    [*] --> ONLINE
    ONLINE --> PENDING_START: first IN TRIP
    PENDING_START --> ACTIVE: 2 speeds >=2m/s
    PENDING_START --> ACTIVE: displacement >=10m
    PENDING_START --> ACTIVE: timeout 30s
    PENDING_START --> ONLINE: ONLINE / drop start dwell
    ACTIVE --> ACTIVE: movement / emit
    ACTIVE --> ACTIVE: stop <=60s / buffer
    ACTIVE --> ACTIVE: movement resumes / release buffer
    ACTIVE --> ONLINE: ONLINE / drop end dwell, close trace
```

State bền vững nằm trong Kafka compacted topic; pending GPS buffer vẫn nằm trong RAM.

## 4. Congestion aggregation view

```mermaid
flowchart TD
    OBS[MatchedObservation] --> VALID{Eligible and valid?}
    VALID -- no --> DROP[Drop + metric]
    VALID -- yes --> RATIO[ratio = clamp speed/reference]
    RATIO --> DEDUP{Bloom seen driver+time?}
    DEDUP -- yes --> DUP[Skip probable duplicate]
    DEDUP -- no --> ACC[Update ratio sum, driver exact/HLL, sample count]
    TICK[Window end + 90s] --> PRUNE[Select final accumulator]
    ACC --> PRUNE --> MERGE[Merge accumulators with time weight 1..2]
    MERGE --> COUNT{Distinct drivers >=5?}
    COUNT -- no --> FALLBACK[Independent car/bike fallback]
    COUNT -- yes --> SCORE[Time-weighted average ratio; score = 1-ratio]
    SCORE --> CLASSIFY[FREE / MODERATE / SLOW / CONGESTED]
    CLASSIFY --> WRITE[Write Tile38 snapshot]
    FALLBACK --> WRITE
    WRITE --> OK{Flush successful?}
    OK -- yes --> COMMIT[Commit highest Kafka offsets]
    OK -- no --> RETRY[Keep offsets uncommitted]
```

## 5. Data ownership

```mermaid
flowchart LR
    RAW[Raw events: Kafka] --> EPHEMERAL[Trace and congestion aggregates: RAM]
    STATE[Trip lifecycle state: compacted Kafka] --> EPHEMERAL
    EPHEMERAL --> LATEST[Latest traffic snapshot: Tile38]
    LATEST --> API[Query API / UI]
```

Kafka là event/state log, RAM là working state và Tile38 là latest spatial snapshot. Không thành phần nào hiện lưu traffic history dài hạn.
