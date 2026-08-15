# HLD diagrams

## 1. System context

```mermaid
flowchart LR
    GPS[GPS devices / simulator] --> LS[location-service]
    LS --> GH[GraphHopper replicas]
    LS <--> K[(Kafka)]
    LS --> T[(Tile38)]
    UI[Map UI] --> LS
    LS -. congestion signal .-> RT[External routing / ETA]

    subgraph Scope[Traffic-system responsibility]
        LS
        GH
        K
        T
        UI
    end

    RT:::external
    classDef external stroke-dasharray: 5 5
```

## 2. Container/component view

```mermaid
flowchart TB
    API[HTTP ingestion /locations]
    CAN[Canonical normalization]
    RAW[(gps.raw.v2)]
    MATCH[Match workers x8]
    GH[GraphHopper x2]
    MAT[(gps.matched.v2)]
    CONG[Congestion workers x4]
    WIN[Rolling 5-minute lookback]
    FB[1-minute fallback scheduler]
    TILE[(Tile38 edge collections)]
    TRAFFIC[Traffic API]
    UI[MapLibre UI]
    ROUTING[External routing / ETA]

    API --> CAN --> RAW --> MATCH
    MATCH <--> GH
    MATCH --> MAT --> CONG --> WIN
    WIN -->|5m sufficient measurement| TILE
    CONG --> FB -->|6m then 3m/step| TILE
    TILE --> TRAFFIC --> UI
    TILE --> ROUTING
```

## 3. Congestion aggregation view

```mermaid
flowchart TD
    OBS[MatchedObservation] --> VALID{Valid and eligible?}
    VALID -- no --> DROP[Drop + metric]
    VALID -- yes --> DEDUP[Deduplicate segment/type/driver/time]
    DEDUP --> BUCKET[Accumulate in RAM]
    TICK[Every 5 minutes] --> PRUNE[Remove recorded_at older than now-5m]
    BUCKET --> PRUNE --> DRIVER[Median speed per driver]
    DRIVER --> RATIO[Normalize by vehicle reference speed]
    RATIO --> SPLIT[Independent car / bike branches]
    SPLIT --> COUNT{This type has >= 5 drivers?}
    COUNT -- no --> INSUFF[data_sufficient=0]
    INSUFF --> FALLBACK[Fallback from last sufficient time]
    COUNT -- yes --> MEDIAN[Median same-type driver ratios]
    MEDIAN --> CLASSIFY[Direct classification]
    CLASSIFY --> WRITE[Tile38 snapshot update]
    FALLBACK --> WRITE
```

Các diagram trên mô tả runtime đã triển khai. Routing/ETA chỉ là consumer; dự án này không thay đổi logic reroute của hệ thống bên ngoài.
