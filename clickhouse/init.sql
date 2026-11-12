CREATE DATABASE IF NOT EXISTS traffic;

-- Trạng thái tắc nghẽn theo cửa sổ 10s của từng đoạn đường (job Spark streaming ghi).
-- ReplacingMergeTree(updated_at): cùng khóa thì giữ bản cập nhật mới nhất, vì chế độ
-- update của Spark có thể phát lại cùng một cửa sổ nhiều lần khi có dữ liệu đến muộn.
CREATE TABLE IF NOT EXISTS traffic.congestion_states
(
    graph_version       LowCardinality(String),
    traversal_key       Int64,
    vehicle_type        LowCardinality(String),
    window_start        DateTime64(3, 'UTC'),
    median_speed_mps    Float64,
    reference_speed_mps Nullable(Float64),
    reference_source    LowCardinality(String),
    speed_ratio         Nullable(Float64),
    congestion_score    Nullable(Float64),
    sample_count        UInt32,
    driver_count        UInt32,
    confidence          Float64,
    level               LowCardinality(String),
    updated_at          DateTime64(3, 'UTC')
)
ENGINE = ReplacingMergeTree(updated_at)
PARTITION BY toDate(window_start)
ORDER BY (graph_version, vehicle_type, traversal_key, window_start);

-- Tốc độ chuẩn (free-flow) theo đoạn đường × giờ trong tuần (job Spark batch ghi).
CREATE TABLE IF NOT EXISTS traffic.baseline_speed
(
    graph_version       LowCardinality(String),
    traversal_key       Int64,
    vehicle_type        LowCardinality(String),
    hour_of_week        UInt8,
    free_flow_speed_mps Float64,
    sample_count        UInt64,
    driver_count        UInt32,
    computed_at         DateTime64(3, 'UTC')
)
ENGINE = ReplacingMergeTree(computed_at)
ORDER BY (graph_version, vehicle_type, traversal_key, hour_of_week);

-- Trạng thái mới nhất của mỗi đoạn đường trong 2 phút gần đây.
CREATE VIEW IF NOT EXISTS traffic.latest_congestion AS
SELECT
    graph_version,
    traversal_key,
    vehicle_type,
    argMax(level, window_start)            AS level,
    argMax(congestion_score, window_start) AS congestion_score,
    argMax(median_speed_mps, window_start) AS median_speed_mps,
    max(window_start)                      AS window_start
FROM traffic.congestion_states FINAL
WHERE window_start > now() - INTERVAL 2 MINUTE
GROUP BY graph_version, traversal_key, vehicle_type;
