# Traffic system / Hệ thống xác định giao thông thời gian thực  — Technical Design

> Trạng thái: Draft  
> Người viết: [Trần GIa Huy]  
> Cập nhật lần cuối: [2026-08-17]

---

## 1. Tổng quan

### 1.1 Hệ thống này là gì?

- Hệ thống này hệ thống xác định trạng thái giao thông theo thời gian thực

### 1.2 Hệ thống giải quyết vấn đề gì?

- Hiện trạng và vấn đề: Hệ thống ETA, routing không có tình trạng giao thông khó xác định tuyến đường, khó xác nhận thời gian ETA, người dùng không thấy trạng thái giao thông khi nhận được ETA không rõ tại sao hôm nay mình đi mất 15 phút hôm sau đi mất 30 phút, khách hàng đặt đồ ăn hoặc đặt xe không rõ tại sao phải đứng ở điểm đó để đón xe, không rõ tại sao mất 30 phút đồ ăn mới giao đến. 
- Ảnh hưởng: Người dùng thấy khó hiểu, tài xế khó hiểu, giảm tốc độ giao hàng, giảm độ tin cậy khách hàng, hệ thống không liền mạch
- Vì sao cần xây dựng hệ thống này: Hệ thống này sẽ giải quyết vấn đề trên bằng cách hiển thị rõ ràng hiện trạng giao thông giúp khách hàng và tài xế hiểu được lí do vì sao thời gian đi hay di chuyển lại như vậy tạo cảm giác hiển nhiên cho khách hàng lẫn tài xế nếu đi đúng thời gian và nếu đi nhanh hơn tạo cảm giác tốt, cũng như cung cấp trạng thái giao thông và mức độ tắc nghẽn hỗ trợ ETA và routing thực hiện tốt nhiệm vụ của mình

### 1.3 Đối tượng đọc tài liệu

- Developer:
- Tester:
- Người vận hành:
- Thành viên mới:

---

## 2. Mục tiêu và phạm vi

### 2.1 Mục tiêu

- Mục tiêu chức năng : cung cấp chức năng xem trạng thái giao thông theo bản đồ cho tài xế và khách hàng, cung cấp api truy cập để lấy các thông tin như bản đồ tắc nghẽn, hoặc mức độ tắc nghẽn ở các con đường cho hệ thống khác cần sử dụng, có dash board để theo dõi performance và có một bản đồ nữa để test
- Mục tiêu hiệu năng : Xử lí được lượng dữ liệu lớn, độ ổn định cao, không quá outdate so với bản đồ thực 
- [Kết quả cần tạo ra]

### 2.2 Tiêu chí thành công

| Tiêu chí | Mục tiêu | Cách đo |
|---|---:|---|
| Throughput | [TODO] | Benchmark |
| Latency | [TODO] | Monitoring |
| Độ chính xác | [TODO] | Test dataset |

### 2.3 Ngoài phạm vi

- Không xử lý: 
- Chưa hỗ trợ: 
- Dành cho phiên bản sau:

---

## 3. Yêu cầu hệ thống

### 3.1 Yêu cầu chức năng

- Hệ thống phải: nhận được gps, map matching đúng bản đồ, tính congestion, và hiển thị bản đồ trạng thái giao thông
- Người dùng/service có thể: truy cập vào ổn định để xem bản đồ, hệ thống khác có thể lấy dữ liệu qua api 1 cách đơn giản thỏa mái 
- Kết quả cần trả về:

### 3.2 Yêu cầu phi chức năng

- Hiệu năng: ổn định là trên hết, tốc độ xử lí không cần quá nhanh nhưng tránh timeout 
- Khả năng mở rộng: có thể mở rộng lên khi bổ sung thêm dữ liệu lịch sử và thêm lượng tài xế
- Độ ổn định: cao
- Bảo mật: tuyệt đối
- Khả năng quan sát:
- Khả năng bảo trì: tốt, giúp người chưa tham gia vào hệ thống cũng có thể hiểu nhanh luồng dữ liệu

### 3.3 Các ràng buộc

- Công nghệ bắt buộc: Kafka, OSM, graphhopper, docker, go lang     
- Hạ tầng: Cấu hình sử dụng nhẹ, cấu hình duy trì ít cần 16g ram và CPU 16 core tốc độ xử lí 2.6 ghz 
- Chi phí: 20-30Tr
- Thời gian: 6 tuần
- Dữ liệu: GSM

---

## 4. Input và output

### 4.1 Input

| Dữ liệu | Nguồn | Định dạng | Tần suất | Bắt buộc |
|---|---|---|---:|---|
| [Tên dữ liệu] | [Nguồn] | [JSON/CSV/...] | [TODO] | Có/Không |

Ví dụ:

```json
{
  driver_id,
  t_timestamp,
  lat,
  lng,
  bearing,
  bearing_acc,
  horizontal_acc,
  speed,
  speed_acc,
  time_delta,
  vertical_acc,
  status,
  vehicle_type,
  time,
  timestamp,
  altitude,
  side,
  delta_time,
  distance
}
````

### 4.2 Validation

* Field bắt buộc: lat, lon, driver id, horizontal_acc, status, vehicle_type 
* Khoảng giá trị hợp lệ:
* Dữ liệu trùng:
* Dữ liệu đến muộn:
* Dữ liệu sai định dạng:

### 4.3 Output

| Kết quả   | Nơi lưu/trả về | Người sử dụng | Chu kỳ cập nhật |
| --------- | -------------- | ------------- | --------------- |
| [Kết quả] | [Database/API] | [Service/UI]  | [TODO]          |

---

## 5. Kiến trúc tổng thể

### 5.1 Các thành phần

| Thành phần    | Trách nhiệm | Nhận từ | Gửi đến | Công nghệ |
| ------------- | ----------- | ------- | ------- | --------- |
| [Component A] | [...]       | [...]   | [...]   | [...]     |
| [Component B] | [...]       | [...]   | [...]   | [...]     |

### 5.2 Sơ đồ kiến trúc

[DIAGRAM: Cần vẽ sơ đồ các component và hướng truyền dữ liệu.]

### 5.3 Luồng xử lý chính

1. Hệ thống nhận gps từ tài xế
2. Kiểm tra dữ liệu nhận vào
3. Nhóm theo driver id và cho và kafka.raw
4. 30s chỉ những đủ điều kiện mới đưa qua tile38 map matching 
5. lấy về kafka.matched nhóm theo thời gian
6. Tính toán congestion
7. Cập nhật tile38

---

## 6. Thiết kế chi tiết từng thành phần

### 6.1 [Tên component]

#### Trách nhiệm

* Làm:
* Không làm:

#### Input

* Nhận dữ liệu từ:
* Định dạng:
* Điều kiện hợp lệ:

#### Cách xử lý

1. ...
2. ...
3. ...

#### Output

* Gửi đến:
* Định dạng:
* Khi nào gửi:

#### State hoặc dữ liệu cần lưu

* Dữ liệu:
* Key:
* Thời gian lưu:
* Điều kiện xóa:

#### Xử lý lỗi

* Khi input sai:
* Khi service phụ thuộc bị lỗi:
* Khi timeout:
* Khi xử lý thất bại:
* Retry:
* Dead-letter/fallback:

> Sao chép mục 6.1 cho từng component khác.

---

## 7. Thuật toán và business logic

### 7.1 Bài toán cần xử lý

[Mô tả logic bằng ngôn ngữ tự nhiên.]

### 7.2 Các bước xử lý

1. ...
2. ...
3. ...

### 7.3 Công thức

```text
result = ...
```

Trong đó:

* `result`:
* Tham số A:
* Tham số B:

### 7.4 Tham số cấu hình

| Tham số       | Giá trị hiện tại | Ý nghĩa | Trạng thái         |
| ------------- | ---------------: | ------- | ------------------ |
| `[parameter]` |        `[value]` | [...]   | Đã chốt/Thử nghiệm |

### 7.5 Ví dụ

**Input:**

```json
{}
```

**Các bước tính:**

1. ...
2. ...

**Output:**

```json
{}
```

### 7.6 Trường hợp đặc biệt

| Trường hợp         | Cách phát hiện | Cách xử lý | Đã triển khai |
| ------------------ | -------------- | ---------- | ------------- |
| Thiếu dữ liệu      | [...]          | [...]      | Có/Không      |
| Dữ liệu bất thường | [...]          | [...]      | Có/Không      |
| Không đủ sample    | [...]          | [...]      | Có/Không      |

---

## 8. API contract

### 8.1 `[METHOD] /api/path`

**Mục đích:**
[Mô tả endpoint.]

**Request:**

```json
{}
```

**Response thành công:**

```json
{}
```

**Response lỗi:**

```json
{
  "error": {
    "code": "ERROR_CODE",
    "message": "Error description"
  }
}
```

| HTTP status | Error code       | Nguyên nhân        |
| ----------: | ---------------- | ------------------ |
|         400 | `INVALID_INPUT`  | Input không hợp lệ |
|         500 | `INTERNAL_ERROR` | Lỗi xử lý nội bộ   |

---

## 9. Data model và lưu trữ

### 9.1 Các entity chính

| Entity   | Ý nghĩa | Key   | Nơi lưu |
| -------- | ------- | ----- | ------- |
| [Entity] | [...]   | [...] | [...]   |

### 9.2 Schema

```text
Entity:
- id:
- field_1:
- field_2:
- created_at:
- updated_at:
```

### 9.3 Vòng đời dữ liệu

* Dữ liệu được tạo khi:
* Cập nhật khi:
* Lưu trong:
* Xóa khi:
* Có cần backup không:

---

## 10. Quyết định kỹ thuật

### 10.1 [Tên quyết định]

**Trạng thái:** Đề xuất / Đã chốt / Đã thay thế

**Vấn đề**

[Chúng ta cần quyết định điều gì?]

**Các phương án**

| Phương án | Ưu điểm | Nhược điểm |
| --------- | ------- | ---------- |
| A         | [...]   | [...]      |
| B         | [...]   | [...]      |

**Quyết định**

[Chọn phương án nào.]

**Lý do**

* ...
* ...

**Đánh đổi**

* Hệ thống nhận được:
* Hệ thống phải đánh đổi:

**Điều kiện xem xét lại**

* Khi...
* Nếu...

---

## 11. Xử lý lỗi và khả năng phục hồi

| Lỗi                    | Ảnh hưởng | Cách xử lý | Retry/Fallback |
| ---------------------- | --------- | ---------- | -------------- |
| Service không phản hồi | [...]     | [...]      | [...]          |
| Dữ liệu không hợp lệ   | [...]     | [...]      | [...]          |
| Queue/database lỗi     | [...]     | [...]      | [...]          |

* Timeout:
* Retry policy:
* Idempotency:
* Data loss:
* Graceful shutdown:

---

## 12. Testing và benchmark

### 12.1 Unit test

* [ ] Logic chính
* [ ] Validation
* [ ] Edge cases
* [ ] Error handling

### 12.2 Integration test

* [ ] Component A → Component B
* [ ] API → Database
* [ ] Queue → Consumer

### 12.3 End-to-end test

1. Gửi...
2. Hệ thống xử lý...
3. Kiểm tra kết quả tại...

### 12.4 Benchmark

| Test       | Dữ liệu | Kết quả mong đợi | Kết quả thực tế |
| ---------- | ------- | ---------------: | --------------: |
| Throughput | [TODO]  |           [TODO] |       Chưa test |
| Latency    | [TODO]  |           [TODO] |       Chưa test |
| Accuracy   | [TODO]  |           [TODO] |       Chưa test |

---

## 13. Monitoring và vận hành

### Metrics

* Request/giây:
* Latency:
* Error rate:
* Queue lag:
* CPU/RAM:
* Tỷ lệ xử lý thành công:

### Logging

* Log những sự kiện nào:
* Có correlation/request ID không:
* Không được log dữ liệu nào:

### Alert

| Điều kiện      | Ngưỡng | Mức độ           |
| -------------- | -----: | ---------------- |
| Error rate cao | [TODO] | Warning/Critical |
| Queue lag cao  | [TODO] | Warning/Critical |

---

## 14. Bảo mật

* Authentication:
* Authorization:
* Dữ liệu nhạy cảm:
* Rate limiting:
* Input sanitization:
* Secret management:

---

## 15. Rủi ro

| Rủi ro     | Khả năng     | Ảnh hưởng    | Hướng xử lý |
| ---------- | ------------ | ------------ | ----------- |
| [RISK] ... | Thấp/Vừa/Cao | Thấp/Vừa/Cao | [...]       |

---

## 16. Giả định

* [ASSUMPTION] ...
* [ASSUMPTION] ...

---

## 17. Câu hỏi mở

* [QUESTION] ...
* [QUESTION] ...

---

## 18. Công việc tiếp theo

* [ ] [TODO] ...
* [ ] [TODO] ...
* [ ] [TODO] ...

---

## 19. Tài liệu tham khảo

* [Tên tài liệu](link)
* [Tên nghiên cứu](link)
* [Tài liệu công nghệ](link)

---

## 20. Lịch sử thay đổi

| Ngày       | Người sửa | Thay đổi          |
| ---------- | --------- | ----------------- |
| YYYY-MM-DD | [Tên]     | Khởi tạo tài liệu |

```

