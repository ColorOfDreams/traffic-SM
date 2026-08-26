# Báo cáo Kiểm thử Công thức Tính Congestion (v2)

## 1. Công thức cuối cùng (đã sửa)

**Thay đổi so với bản gốc:** trọng số thời gian đổi từ `1 + position_k` thành **`1 + 2 × position_k`** (alpha=2) để sửa lỗi nhãn bị hoán đổi ở case transition — xem mục 4.2.

| Bước | Công thức | Ghi chú |
|---|---|---|
| 1. Group | Theo `traversal_key` + loại xe + bucket 30s (10 bucket/cửa sổ 5 phút) | |
| 2. Ratio từng điểm | `ratio_i = min(speed_i / reference_speed, 1)` | reference_speed: OSM maxspeed (chưa có lịch sử) hoặc tốc độ thông thoáng 22h–5h (đã có lịch sử) |
| 3. Median theo xe | `ratio_vehicle_{v,k} = median(ratio_i của xe v trong bucket k)` | giảm nhiễu do speed dao động tức thời |
| 4. Median theo bucket | `ratio_bucket_k = median(ratio_vehicle_{v,k} mọi xe v trong bucket k)` | tránh 1-2 xe cá biệt chi phối — đúng nguyên tắc congestion phải là hiện tượng tập thể |
| 5. Trọng số thời gian **(đã sửa)** | `position_k = (k×30+15)/300`; **`time_weight_k = 1 + 2×position_k`** (dao động 1–3) | bucket gần cuối cửa sổ được ưu tiên gấp tối đa 3 lần bucket đầu (trước là 2 lần) |
| 6. Tổng hợp | `ratio = Σ(ratio_bucket_k × time_weight_k) / Σ(time_weight_k)` | bucket rỗng bị bỏ qua |

**Nhãn phân loại (không đổi):** FREE ≥ 0.7, MODERATE 0.5–0.7, SLOW 0.2–0.5, CONGESTED < 0.2

## 2. Taxonomy kiểm thử đầy đủ

```
Root: Road class
├── motorway   (ref 80 km/h, ~30 xe/5min, không đèn)
├── trunk      (ref 60 km/h, ~22 xe/5min, không đèn)
├── primary    (ref 50 km/h, ~15 xe/5min, có đèn)
├── secondary  (ref 40 km/h, ~8  xe/5min, có đèn)
└── tertiary   (ref 30 km/h, ~3  xe/5min, có đèn)
     │  (mật độ phân bổ để trung bình hệ thống ~15 xe/segment/5min, đường lớn đông hơn)
     │
     ├── Nhánh 1 — State ổn định: FREE / MODERATE / SLOW / CONGESTED
     │
     ├── Nhánh 2 — Transition: FREE→CONGESTED (3ph/2ph), CONGESTED→FREE (3ph/2ph)
     │
     ├── Nhánh 3 — Traffic-light chuẩn (chỉ class có đèn): chu kỳ 30s xanh/30s đỏ
     │
     ├── Nhánh 4 — Individual outlier: 1 xe bất thường giữa các xe FREE khác
     │     → kiểm tra nguyên tắc "congestion là hiện tượng tập thể"
     │
     ├── Nhánh 5 — Tai nạn bất thường (mới): block hoàn toàn 60s cuối, 240s đầu FREE
     │     → kiểm tra độ nhạy với sự kiện đột ngột, ngắn hạn
     │
     ├── Nhánh 6 — Chu kỳ đèn thay đổi giữa window (mới, chỉ class có đèn):
     │     30s/30s ở nửa đầu → 15s xanh/45s đỏ ở nửa sau
     │     → kiểm tra phản ứng khi mức độ đèn đỏ tăng giữa chừng
     │
     ├── Nhánh 7 — Đường nhiều làn, 1 làn bị chặn (mới, primary/secondary):
     │     2/3 xe tốc độ bình thường, 1/3 xe kẹt cứng, suốt cả window
     │     → kiểm tra business rule "congestion phải là đa số xe"
     │
     └── Nhánh 8 — Đèn đỏ: rẽ phải đi tiếp vs đi thẳng dừng (mới, class có đèn):
           trong pha đỏ, 30% xe (rẽ phải) tiếp tục di chuyển, 70% xe (đi thẳng) dừng
           → kiểm tra công thức có bị lệch bởi hành vi rẽ phải hợp lệ không
```

## 3. Phương pháp

Không có GPS thật → dùng **mô phỏng**: sinh GPS point theo profile tốc độ từng kịch bản (ping ~5s/xe, nhiễu ngẫu nhiên ±0.05), chạy qua đúng 6 bước công thức, lặp 20 lần/kịch bản lấy trung bình để giảm nhiễu do random.

## 4. Kết quả

### 4.1. Taxonomy gốc (Nhánh 1–4), công thức đã sửa (alpha=2)

**38/38 (100%) đạt kỳ vọng** trên cả 5 road class — bao gồm cả 10 case transition trước đây fail với alpha=1.

| Loại case | Kết quả (mọi road class) |
|---|---|
| 4 state ổn định | Đúng band 100% |
| Transition FREE→CONGESTED | ratio ~0.49–0.50 → SLOW ✅ (trước: MODERATE ❌) |
| Transition CONGESTED→FREE | ratio ~0.53 → MODERATE ✅ (trước: SLOW ❌) |
| Traffic-light chuẩn | ratio ~0.46 → SLOW ✅ |
| Individual outlier | ratio ~0.95 → FREE ✅ (không bị 1 xe kéo lệch) |

### 4.2. Vì sao cần sửa alpha (transition trước đây fail)

Với alpha gốc = 1 (`time_weight_k = 1 + position_k`, dao động 1–2): cửa sổ chia đúng 50/50 khiến cả 2 chiều transition hội tụ về sát ngưỡng 0.5 và **bị hoán đổi nhãn** (0.532→MODERATE thay vì SLOW; 0.497→SLOW thay vì MODERATE). Quét alpha từ 1–10 cho thấy **alpha=2 là điểm tối thiểu đạt 100% pass**, không cần tăng cao hơn (alpha cao hơn tăng độ nhạy nhiễu với bucket cuối).

**Đã loại trừ các nguyên nhân khác:** đổi vehicle-agg median↔mean không ảnh hưởng; thêm trọng số theo số xe/bucket không ảnh hưởng (vì mật độ xe gần như cố định suốt 1 window với ping đều 5s); giảm mật độ xe (30→3 xe/5min) không ảnh hưởng. Gốc rễ duy nhất nằm ở độ dốc trọng số thời gian.

### 4.3. Case mới (Nhánh 5–8) — kết quả và phát hiện

| Case | Ratio | Nhãn | Đánh giá |
|---|---|---|---|
| Tai nạn bất thường (60s cuối) | ~0.693 | MODERATE | ⚠️ **Hạn chế**: phản ứng chưa đủ mạnh với sự kiện đột ngột — 60s tai nạn bị pha loãng bởi 240s FREE trước đó |
| Chu kỳ đèn tăng đỏ giữa window | ~0.26 | SLOW | ✅ Đúng kỳ vọng, nặng hơn traffic-light chuẩn (0.457) |
| Đường nhiều làn, 1/3 làn chặn | 0.70–0.89 | FREE | ✅ Đúng business rule (đa số không bị ảnh hưởng) — nhưng ⚠️ đồng nghĩa **không phát hiện được tắc cục bộ theo làn** |
| Đèn đỏ: rẽ phải vs đi thẳng | 0.465–0.548 | SLOW/MODERATE | ✅ Đúng, nằm vùng giữa hợp lý, cao hơn nhẹ so với traffic-light chuẩn |

## 5. Giới hạn đã xác định (đưa vào "Hướng phát triển")

1. **Phản ứng chậm với sự kiện đột ngột/ngắn hạn** (tai nạn) — cửa sổ 5 phút cố định pha loãng tín hiệu bất thường. Hướng xử lý: cơ chế rút ngắn cửa sổ khi phát hiện thay đổi đột ngột, hoặc module phát hiện tai nạn riêng.
2. **Không phát hiện tắc nghẽn cục bộ theo làn** trên đường nhiều làn — hệ quả trực tiếp của nguyên tắc "congestion phải là đa số xe" (đúng theo thiết kế, nhưng là trade-off cần nêu rõ).
3. Các giới hạn đã biết từ trước: chưa có GPS thật để validate, `n_min` theo class chưa kiểm chứng ở mật độ cực thấp (ngoại thành/giờ đêm).
