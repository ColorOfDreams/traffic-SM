Đúng, cấu trúc này chính xác là một **taxonomy của bộ dữ liệu traffic edge cases**.

Ta có:

* Layer 1: Tình trạng giao thông.
* Layer 2: Kịch bản quan sát/phân bố xe.
* Layer 3: Số xe Xanh SM quan sát được.
* Sau cùng mới sinh hành trình và GPS point 1 Hz.

```mermaid
flowchart TD
    A["Traffic Edge-case Taxonomy"] --> B["4 trạng thái ổn định"]
    A --> C["Ùn tắc hình thành"]
    A --> D["Ùn tắc kết thúc"]
    A --> E["Đèn xanh–đỏ"]

    B --> B1["FREE"]
    B --> B2["MODERATE"]
    B --> B3["SLOW"]
    B --> B4["CONGESTED"]
    B1 --> BN["8 / 20 / 40 xe"]
    B2 --> BN
    B3 --> BN
    B4 --> BN

    C --> C1["5 phân bố thời gian"]
    C1 --> CN["8 / 20 / 40 xe"]

    D --> D1["5 phân bố thời gian"]
    D1 --> DN["8 / 20 / 40 xe"]

    E --> E1["8 kịch bản đèn"]
    E1 --> EN["8 / 20 / 40 xe"]
```

## Taxonomy đầy đủ

### I. Tình trạng giao thông ổn định

Không có sự chuyển trạng thái đáng kể trong cửa sổ 5 phút.

```text
1. FREE ổn định
   ├── 8 xe
   ├── 20 xe
   └── 40 xe

2. MODERATE ổn định
   ├── 8 xe
   ├── 20 xe
   └── 40 xe

3. SLOW ổn định
   ├── 8 xe
   ├── 20 xe
   └── 40 xe

4. CONGESTED ổn định
   ├── 8 xe
   ├── 20 xe
   └── 40 xe
```

Tổng:

[
4 \times 3 = 12\text{ kịch bản}
]

Ở đây `8/20/40` là số xe Xanh SM quan sát được, không phải tổng số phương tiện thật trên đường.

---

### II. Ùn tắc đang hình thành

Ground truth tuần tự:

```text
XANH → VÀNG → VÀNG → ĐỎ → ĐỎ ĐẬM
```

```text
5. Ùn tắc hình thành
   ├── F1. Xe phân bố đều trong 5 phút
   │   ├── 8 xe
   │   ├── 20 xe
   │   └── 40 xe
   │
   ├── F2. Xe tập trung đầu cửa sổ
   │   ├── 8 xe
   │   ├── 20 xe
   │   └── 40 xe
   │
   ├── F3. Xe tập trung giữa cửa sổ
   │   ├── 8 xe
   │   ├── 20 xe
   │   └── 40 xe
   │
   ├── F4. Xe tập trung cuối cửa sổ
   │   ├── 8 xe
   │   ├── 20 xe
   │   └── 40 xe
   │
   └── F5. Xe xuất hiện ngắt quãng
       ├── 8 xe
       ├── 20 xe
       └── 40 xe
```

Tổng:

[
5 \times 3 = 15\text{ kịch bản}
]

GPS point không cần tạo thành nhánh riêng:

* Xe đầu cửa sổ đi nhanh → ít point.
* Xe cuối cửa sổ bị tắc → nhiều point.
* Xe đi qua nhiều trạng thái → point tự phân bố theo thời gian thực tế.

---

### III. Ùn tắc đang kết thúc

Ground truth tuần tự:

```text
ĐỎ → ĐỎ → VÀNG → VÀNG → XANH
```

```text
6. Ùn tắc kết thúc
   ├── R1. Xe phân bố đều trong 5 phút
   │   ├── 8 xe
   │   ├── 20 xe
   │   └── 40 xe
   │
   ├── R2. Xe tập trung đầu cửa sổ
   │   ├── 8 xe
   │   ├── 20 xe
   │   └── 40 xe
   │
   ├── R3. Xe tập trung giữa cửa sổ
   │   ├── 8 xe
   │   ├── 20 xe
   │   └── 40 xe
   │
   ├── R4. Xe tập trung cuối cửa sổ
   │   ├── 8 xe
   │   ├── 20 xe
   │   └── 40 xe
   │
   └── R5. Xe xuất hiện ngắt quãng
       ├── 8 xe
       ├── 20 xe
       └── 40 xe
```

Tổng:

[
5 \times 3 = 15\text{ kịch bản}
]

Trong case này:

* Xe đầu cửa sổ đứng lâu → nhiều GPS đỏ.
* Xe cuối cửa sổ đi nhanh → ít GPS xanh.
* Chênh lệch point được sinh tự nhiên, không cần thêm nhánh.

---

### IV. Đèn xanh–đỏ

Ở đây cần phân biệt:

* `XANH/ĐỎ`: pha của đèn tín hiệu.
* `FREE/MODERATE/SLOW/CONGESTED`: trạng thái giao thông thật.

Đèn xanh vẫn có thể `CONGESTED` nếu hàng chờ chưa được giải phóng.

```text
7. Đèn xanh–đỏ
   ├── D1. 3 xanh – 2 đỏ
   │       Xe phân bố đều
   │       Hàng chờ được giải phóng
   │       GPS đỏ chiếm ưu thế
   │
   ├── D2. 3 xanh – 2 đỏ
   │       Xe phân bố đều
   │       Nhiều xe đi qua kịp
   │       GPS xanh và đỏ gần ngang nhau
   │
   ├── D3. 3 xanh – 2 đỏ
   │       Xe tập trung vào pha xanh
   │       GPS xanh có thể chiếm ưu thế
   │
   ├── D4. 2 xanh – 3 đỏ
   │       Xe phân bố đều
   │       GPS đỏ chiếm ưu thế
   │
   ├── D5. 2 xanh – 3 đỏ
   │       Xe chủ yếu đến gần cuối pha đỏ
   │       Thời gian chờ ngắn
   │       GPS xanh và đỏ có thể gần ngang
   │
   ├── D6. Xe đến theo cụm/ngắt quãng
   │       Cụm có thể gặp xanh hoặc đỏ
   │       GPS phụ thuộc pha mà cụm gặp
   │
   ├── D7. Đèn xanh chỉ giải phóng một phần
   │       Một số xe đi qua
   │       Một số xe chờ chu kỳ tiếp theo
   │       GPS đứng/chậm chiếm ưu thế
   │
   └── D8. Đèn xanh nhưng hàng chờ không được giải phóng
           Xe vẫn đứng hoặc chỉ nhích
           Traffic vẫn CONGESTED cả cửa sổ
```

Mỗi D1–D8 tiếp tục chia:

```text
├── 8 xe
├── 20 xe
└── 40 xe
```

Tổng:

[
8 \times 3 = 24\text{ kịch bản đèn}
]

D1–D5 kiểm tra mối quan hệ giữa thời lượng pha và GPS point. D6 kiểm tra tính may rủi do xe Xanh SM xuất hiện theo cụm. D7–D8 kiểm tra hiện tượng đèn đã xanh nhưng dòng xe vẫn không thoát được. Thời lượng pha cũng có thể thay đổi theo lưu lượng tại các nút có điều khiển thích ứng ở Hà Nội. [Thông tin Trung tâm điều khiển giao thông Hà Nội](https://thanglong.baochinhphu.vn/cong-an-tp-ha-noi-kich-hoat-bo-nao-giao-thong-so-va-van-hanh-1837-camera-ai-103251213165320194.htm)

## Tổng số leaf case

| Nhóm                 | Số kịch bản |
| -------------------- | ----------: |
| 4 trạng thái ổn định |          12 |
| Ùn tắc hình thành    |          15 |
| Ùn tắc kết thúc      |          15 |
| Đèn xanh–đỏ          |          24 |
| **Tổng cộng**        |      **66** |

Công thức tổng quát:

[
(4 + 5 + 5 + 8)\times3 = 66
]

## Quy tắc chung áp dụng sau taxonomy

Mỗi leaf case sẽ chứa:

```text
Case
├── Ground truth của segment trong 5 phút
├── 8 / 20 / 40 xe Xanh SM
├── Thời điểm từng xe đi vào segment
├── Hành trình và tốc độ của từng xe
├── GPS phát liên tục 1 Hz
├── Số point tự sinh theo thời gian nằm trên segment
└── Expected traffic output
```

Không nhân thêm một layer “GPS đỏ nhiều/GPS xanh nhiều” cho hai case tuần tự. Riêng ở đèn tín hiệu, sự chênh lệch GPS đã nằm trong định nghĩa D1–D8 vì nó phụ thuộc chu kỳ và khả năng giải phóng hàng chờ.
