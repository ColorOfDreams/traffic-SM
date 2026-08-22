# Congestion runtime — event-time window 5 phút

Tài liệu chuẩn của thuật toán nằm tại [congestion.md](../congestion.md).

## Runtime contract

Worker consume `gps.matched.v2` theo key `graph_version:traversal_key`, validate observation và tách state theo `vehicle_type`. Mỗi segment/type/window giữ một accumulator, bộ đếm driver cố định (exact đến 20 rồi HLL) và Bloom filter chống trùng, không giữ speed slice theo từng tài xế.

```text
ratio       = clamp(speed/reference_speed, 0, 1)
time_weight = 1 + (recorded_at-window_start)/300s
ratio_5m    = Σ(ratio × time_weight) / Σ(time_weight)
score       = 1 - ratio_5m
```

Measurement cần ít nhất 5 distinct driver ước lượng. Driver count chỉ quyết định sufficiency, không nhân vào score. Status được phân loại theo score: `<=0.30 FREE`, `<=0.50 MODERATE`, `<=0.80 SLOW`, còn lại `CONGESTED`.

Window chờ grace 90 giây rồi publish final-only. Tile38 contract và fallback car/bike độc lập được giữ nguyên. `aggregation_method` là `5m_event_time_weighted_ratio_average`. Kafka chỉ commit tới safe frontier trước accumulator chưa final.
