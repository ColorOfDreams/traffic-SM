"""Spark batch: tính tốc độ chuẩn (free-flow) theo đoạn đường × giờ trong tuần.

Đọc data lake (/lake/matched) do job streaming ghi, lấy phân vị 85 của tốc độ các điểm
đã khớp đường theo từng (graph, traversal, loại xe, giờ trong tuần, giờ địa phương UTC+7),
ghi ra:
  - /lake/baseline/run=<epoch>  (Parquet; job streaming đọc bản mới nhất)
  - ClickHouse traffic.baseline_speed

Chạy:  docker compose --profile batch run --rm spark-baseline
"""
import base64
import os
import shutil
import time
import urllib.request

from pyspark.sql import SparkSession
from pyspark.sql import functions as F

CLICKHOUSE_URL = os.environ.get("CLICKHOUSE_URL", "http://clickhouse:8123")
CLICKHOUSE_USER = os.environ.get("CLICKHOUSE_USER", "traffic")
CLICKHOUSE_PASSWORD = os.environ.get("CLICKHOUSE_PASSWORD", "traffic")
LAKE = os.environ.get("LAKE_PATH", "/lake")
PERCENTILE = float(os.environ.get("BASELINE_PERCENTILE", "0.85"))
MIN_SAMPLES = int(os.environ.get("BASELINE_MIN_SAMPLES", "20"))
KEEP_RUNS = int(os.environ.get("BASELINE_KEEP_RUNS", "3"))
LOCAL_TZ = "Asia/Ho_Chi_Minh"


def post_partition(rows):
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
            + "&query=INSERT%20INTO%20baseline_speed%20FORMAT%20JSONEachRow",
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


def main():
    spark = (
        SparkSession.builder.appName("baseline-batch")
        .config("spark.sql.session.timeZone", "UTC")
        .getOrCreate()
    )
    spark.sparkContext.setLogLevel("WARN")

    observations = spark.read.parquet(os.path.join(LAKE, "matched"))
    local = F.from_utc_timestamp("event_time", LOCAL_TZ)
    baseline = (
        observations
        .where(
            F.col("matched") & F.col("traffic_eligible") & (F.col("status") == "IN TRIP")
            & F.col("traversal_key").isNotNull() & (F.col("speed") >= 0)
        )
        .withColumn("hour_of_week", ((F.dayofweek(local) - 2 + 7) % 7) * 24 + F.hour(local))
        .groupBy("graph_version", "traversal_key", "vehicle_type", "hour_of_week")
        .agg(
            F.percentile_approx("speed", PERCENTILE).alias("free_flow_speed_mps"),
            F.count("*").alias("sample_count"),
            F.approx_count_distinct("driver_id").alias("driver_count"),
        )
        .where(F.col("sample_count") >= MIN_SAMPLES)
        .withColumn("computed_at", F.current_timestamp())
        .cache()
    )

    total = baseline.count()
    print("baseline rows: %d (min samples %d, percentile %.2f)" % (total, MIN_SAMPLES, PERCENTILE))
    if total == 0:
        print("không đủ dữ liệu để tính baseline; hãy chạy simulator lâu hơn")
        return

    # Ghi vào thư mục tạm rồi đổi tên để job streaming không bao giờ đọc bản dở dang.
    base = os.path.join(LAKE, "baseline")
    os.makedirs(base, exist_ok=True)
    stamp = int(time.time())
    temporary = os.path.join(base, "_tmp-%d" % stamp)
    baseline.write.mode("overwrite").parquet(temporary)
    os.rename(temporary, os.path.join(base, "run=%d" % stamp))

    runs = sorted(d for d in os.listdir(base) if d.startswith("run="))
    for old in runs[:-KEEP_RUNS]:
        shutil.rmtree(os.path.join(base, old), ignore_errors=True)

    (
        baseline
        .withColumn("computed_at", F.date_format("computed_at", "yyyy-MM-dd HH:mm:ss.SSS"))
        .toJSON()
        .foreachPartition(post_partition)
    )
    print("baseline run=%d written" % stamp)


if __name__ == "__main__":
    main()
