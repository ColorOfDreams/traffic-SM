"""Spark Structured Streaming: gps.matched -> trạng thái tắc nghẽn.

Đọc các quan sát đã map-match từ Kafka, gom theo cửa sổ event-time 10 giây cho từng
đoạn đường (traversal) và loại xe, so với tốc độ chuẩn rồi ghi ra:
  - ClickHouse  (traffic.congestion_states)  để truy vấn lịch sử,
  - Kafka       (traffic.congestion)         cho các consumer thời gian thực,
  - Parquet     (/lake/matched)              làm data lake cho job batch.

Tốc độ chuẩn: ưu tiên free-flow theo giờ trong tuần do job batch tính (baseline_batch.py);
chưa có thì dùng tốc độ tối đa của đường theo GraphHopper (max_speed_mps).
"""
import json
import os
import urllib.request

from pyspark.sql import SparkSession
from pyspark.sql import functions as F
from pyspark.sql.types import (
    BooleanType, DoubleType, IntegerType, LongType, StringType, StructField, StructType,
)

BROKERS = os.environ.get("KAFKA_BROKERS", "kafka:29092")
MATCHED_TOPIC = os.environ.get("KAFKA_MATCHED_TOPIC", "gps.matched")
OUTPUT_TOPIC = os.environ.get("KAFKA_CONGESTION_TOPIC", "traffic.congestion")
CLICKHOUSE_URL = os.environ.get("CLICKHOUSE_URL", "http://clickhouse:8123")
CLICKHOUSE_USER = os.environ.get("CLICKHOUSE_USER", "traffic")
CLICKHOUSE_PASSWORD = os.environ.get("CLICKHOUSE_PASSWORD", "traffic")
LAKE = os.environ.get("LAKE_PATH", "/lake")
WINDOW = os.environ.get("WINDOW_DURATION", "10 seconds")
WATERMARK = os.environ.get("WATERMARK_DELAY", "30 seconds")
TRIGGER = os.environ.get("TRIGGER_INTERVAL", "5 seconds")
STARTING_OFFSETS = os.environ.get("STARTING_OFFSETS", "latest")
BASELINE_MIN_SAMPLES = int(os.environ.get("BASELINE_MIN_SAMPLES", "20"))
LOCAL_TZ = "Asia/Ho_Chi_Minh"

OBSERVATION_SCHEMA = StructType([
    StructField("graph_version", StringType()),
    StructField("driver_id", StringType()),
    StructField("point_index", IntegerType()),
    StructField("recorded_at", StringType()),
    StructField("speed", DoubleType()),
    StructField("status", StringType()),
    StructField("vehicle_type", StringType()),
    StructField("matched", BooleanType()),
    StructField("traffic_eligible", BooleanType()),
    StructField("traversal_key", LongType()),
    StructField("max_speed_mps", DoubleType()),
    StructField("snapped_lat", DoubleType()),
    StructField("snapped_lng", DoubleType()),
    StructField("snap_distance_m", DoubleType()),
])


def latest_baseline_dir():
    """Thư mục baseline mới nhất (run=<epoch>) hoặc None."""
    base = os.path.join(LAKE, "baseline")
    try:
        runs = sorted(d for d in os.listdir(base) if d.startswith("run="))
    except FileNotFoundError:
        return None
    return os.path.join(base, runs[-1]) if runs else None


def post_partition(rows):
    """Chạy trên executor: gửi các dòng JSON vào ClickHouse theo lô."""
    # Import trong hàm: executor nhận hàm qua pickle nên không có import cấp module.
    import base64
    import urllib.request

    batch = []

    def flush():
        if not batch:
            return
        request = urllib.request.Request(
            CLICKHOUSE_URL
            + "/?database=traffic&date_time_input_format=best_effort"
            + "&query=INSERT%20INTO%20congestion_states%20FORMAT%20JSONEachRow",
            data="\n".join(batch).encode("utf-8"),
            method="POST",
        )
        credentials = ("%s:%s" % (CLICKHOUSE_USER, CLICKHOUSE_PASSWORD)).encode()
        request.add_header("Authorization", "Basic " + base64.b64encode(credentials).decode())
        with urllib.request.urlopen(request, timeout=30) as response:
            response.read()
        batch.clear()

    for row in rows:
        batch.append(row)
        if len(batch) >= 5000:
            flush()
    flush()


def enrich(spark, windows):
    """Thêm tốc độ chuẩn, tỉ lệ, điểm và mức tắc nghẽn cho các cửa sổ vừa cập nhật."""
    frame = (
        windows
        .withColumn("window_start", F.col("window.start"))
        .drop("window")
        .withColumn("local_ts", F.from_utc_timestamp("window_start", LOCAL_TZ))
        .withColumn("hour_of_week", ((F.dayofweek("local_ts") - 2 + 7) % 7) * 24 + F.hour("local_ts"))
    )

    baseline_dir = latest_baseline_dir()
    if baseline_dir:
        baseline = (
            spark.read.parquet(baseline_dir)
            .where(F.col("sample_count") >= BASELINE_MIN_SAMPLES)
            .select(
                "graph_version", "traversal_key", "vehicle_type",
                F.col("hour_of_week").cast("int").alias("hour_of_week"),
                F.col("free_flow_speed_mps").alias("baseline_speed"),
            )
        )
        frame = frame.join(
            baseline, ["graph_version", "traversal_key", "vehicle_type", "hour_of_week"], "left"
        )
    else:
        frame = frame.withColumn("baseline_speed", F.lit(None).cast("double"))

    reference = F.coalesce(F.col("baseline_speed"), F.col("max_speed"))
    ratio = F.least(F.lit(1.0), F.col("median_speed") / reference)
    return (
        frame
        .withColumn("reference_speed_mps", reference)
        .withColumn(
            "reference_source",
            F.when(F.col("baseline_speed").isNotNull(), "batch_baseline")
            .when(F.col("max_speed").isNotNull(), "graphhopper_max_speed")
            .otherwise("none"),
        )
        .withColumn("speed_ratio", F.when(reference > 0, ratio))
        .withColumn("congestion_score", 1 - F.col("speed_ratio"))
        .withColumn(
            "level",
            F.when(F.col("speed_ratio").isNull(), "UNKNOWN")
            .when(F.col("speed_ratio") >= 0.8, "FREE")
            .when(F.col("speed_ratio") >= 0.5, "SLOW")
            .otherwise("CONGESTED"),
        )
        .withColumn(
            "confidence",
            F.when(F.col("speed_ratio").isNull(), 0.0).otherwise(
                F.least(F.col("sample_count") / 2.0, F.col("driver_count") / 2.0, F.lit(1.0))
            ),
        )
        .withColumn("updated_at", F.current_timestamp())
        .select(
            "graph_version", "traversal_key", "vehicle_type",
            F.date_format("window_start", "yyyy-MM-dd HH:mm:ss.SSS").alias("window_start"),
            F.col("median_speed").alias("median_speed_mps"),
            "reference_speed_mps", "reference_source", "speed_ratio", "congestion_score",
            F.col("sample_count").cast("int").alias("sample_count"),
            F.col("driver_count").cast("int").alias("driver_count"),
            "confidence", "level",
            F.date_format("updated_at", "yyyy-MM-dd HH:mm:ss.SSS").alias("updated_at"),
        )
    )


def process_batch(batch_df, epoch_id):
    if batch_df.isEmpty():
        return
    spark = batch_df.sparkSession
    result = enrich(spark, batch_df).cache()
    try:
        result.toJSON().foreachPartition(post_partition)
        (
            result
            .select(
                F.col("traversal_key").cast("string").alias("key"),
                F.to_json(F.struct(*result.columns)).alias("value"),
            )
            .write.format("kafka")
            .option("kafka.bootstrap.servers", BROKERS)
            .option("topic", OUTPUT_TOPIC)
            .save()
        )
    finally:
        result.unpersist()


def main():
    spark = (
        SparkSession.builder.appName("congestion-stream")
        .config("spark.sql.session.timeZone", "UTC")
        .config("spark.sql.shuffle.partitions", os.environ.get("SHUFFLE_PARTITIONS", "8"))
        .getOrCreate()
    )
    spark.sparkContext.setLogLevel("WARN")

    raw = (
        spark.readStream.format("kafka")
        .option("kafka.bootstrap.servers", BROKERS)
        .option("subscribe", MATCHED_TOPIC)
        .option("startingOffsets", STARTING_OFFSETS)
        .option("failOnDataLoss", "false")
        .load()
    )
    observations = (
        raw.select(F.from_json(F.col("value").cast("string"), OBSERVATION_SCHEMA).alias("o"))
        .select("o.*")
        .where(F.col("driver_id").isNotNull() & F.col("recorded_at").isNotNull())
        .withColumn("event_time", F.to_timestamp("recorded_at"))
        .withColumn(
            "vehicle_type",
            F.when(F.col("vehicle_type") == "bike", "motorcycle").otherwise(F.col("vehicle_type")),
        )
    )

    # Data lake: mọi quan sát, chia thư mục theo ngày/giờ (UTC).
    lake_query = (
        observations
        .withColumn("date", F.date_format("event_time", "yyyy-MM-dd"))
        .withColumn("hour", F.hour("event_time"))
        .writeStream.format("parquet")
        .option("path", os.path.join(LAKE, "matched"))
        .option("checkpointLocation", os.path.join(LAKE, "_checkpoints", "matched"))
        .partitionBy("date", "hour")
        .trigger(processingTime="30 seconds")
        .start()
    )

    # Tắc nghẽn: chỉ tính các điểm đã khớp đường, đủ điều kiện và đang trong chuyến.
    windows = (
        observations
        .where(
            F.col("matched") & F.col("traffic_eligible") & (F.col("status") == "IN TRIP")
            & F.col("traversal_key").isNotNull() & (F.col("speed") >= 0)
        )
        .withWatermark("event_time", WATERMARK)
        .groupBy(F.window("event_time", WINDOW), "graph_version", "traversal_key", "vehicle_type")
        .agg(
            F.percentile_approx("speed", 0.5).alias("median_speed"),
            F.count("*").alias("sample_count"),
            F.approx_count_distinct("driver_id").alias("driver_count"),
            F.max("max_speed_mps").alias("max_speed"),
        )
    )
    congestion_query = (
        windows.writeStream.outputMode("update")
        .foreachBatch(process_batch)
        .option("checkpointLocation", os.path.join(LAKE, "_checkpoints", "congestion"))
        .trigger(processingTime=TRIGGER)
        .start()
    )

    print(json.dumps({"lake_query": lake_query.id, "congestion_query": congestion_query.id}))
    spark.streams.awaitAnyTermination()


if __name__ == "__main__":
    main()
