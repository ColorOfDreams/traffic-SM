# Map matching

## Mục tiêu

Gán mỗi GPS hợp lệ vào một directed edge (`traversal_key`) đúng với loại phương tiện, đồng thời không làm mất tín hiệu tốc độ thấp hoặc đứng yên cần cho congestion.

## Access theo phương tiện

- `car` dùng GraphHopper profile `car` và `car_access`.
- `bike` dùng profile `motorcycle` và `motorcycle_access`.
- Motorway không có motorcycle access không thể trở thành kết quả của bike.
- `car_sharing` và `partner` được chuẩn hóa thành `car` trước map matching.

Access quyết định edge có thể đi; `traffic_eligible` quyết định edge có được dùng để tính congestion. Hai khái niệm không thay thế nhau.

## Ba trạng thái

| `match_status` | `matched` | Ý nghĩa |
|---|---:|---|
| `MATCHED` | `true` | Observation tham gia HMM và được gắn edge trực tiếp |
| `FILTERED` | `true` | Bị GraphHopper lọc khỏi chuỗi HMM nhưng được chiếu lại lên transition path đã chọn |
| `FILTERED` | `false` | Bị lọc và không khôi phục được edge |
| `UNMATCHED` | `false` | Không tìm được kết quả hợp lệ |

`match_status` mô tả cách xử lý; `matched` mô tả cuối cùng có được gắn edge hay không. Vì vậy `FILTERED + matched=true` là hợp lệ, không phải dữ liệu mâu thuẫn.

## Khôi phục điểm FILTERED

GraphHopper không nearest toàn bản đồ và không copy mù edge trước đó. Với điểm bị lọc nằm giữa hai observation HMM:

1. Lấy transition path mà HMM đã chọn.
2. Lấy các edge của điểm đầu, transition và điểm cuối.
3. Chiếu GPS bị lọc lên edge gần nhất chỉ trong tập edge đó.
4. Giữ `match_status=FILTERED`, đặt `matched=true` và trả traversal/road/snapped fields.

Điều này giữ đủ mẫu GPS cho congestion nhưng không thể sửa một transition đã bị HMM chọn sai từ đầu.

## Stationary và overlap

GPS tốc độ `0` không bị loại. Location Service giữ một anchor gần nhất của driver và có thể carry-forward traversal cho trace đứng yên/gần anchor theo bán kính cấu hình. Cơ chế này nhằm giữ đèn đỏ và ùn tắc thật, đồng thời trace vẫn dùng overlap để giảm đứt đoạn giữa các batch.

Trước buffer trace có TripGate riêng theo driver. `ONLINE` không vào GraphHopper. `IN TRIP` đầu tiên mở `PENDING_START`; gate thành `ACTIVE` sau hai tick từ `2m/s`, dịch chuyển `10m`, hoặc chờ đủ `30s`. Khi ACTIVE bắt đầu đứng, point được giữ tối đa `60s`: chạy tiếp trong `IN TRIP` thì trả lại trace để giữ đèn đỏ/ùn tắc; chuyển `ONLINE` thì bỏ phần đứng trả khách, terminal flush phần trước và xóa overlap/anchor. State transition được lưu trong compacted topic `driver.trip-gate.v1`.

Buffer flush theo mốc 30 giây của từng driver, cần tối thiểu 5 điểm mới, và defer 2 điểm cuối làm ngữ cảnh tương lai. Ví dụ, match `[1 2 3 4 5 | 6 7]` chỉ publish `1–5`; `6–7` được rematch cùng dữ liệu mới ở lượt sau rồi mới publish. Nếu trip kết thúc hoặc gap vượt 20 giây trước khi có đủ dữ liệu mới, kết quả đã cache của `6–7` vẫn được publish đúng một lần. Nếu chưa đủ 5 điểm mới tại mốc 30 giây thì giữ nguyên buffer tới mốc kế tiếp.

Raw Kafka offset dùng safe commit frontier theo từng partition. GPS còn nằm trong `PENDING_START`, `pendingStop`, trace hoặc lookahead vẫn khóa offset; matcher chỉ commit đến ngay trước GPS chưa hoàn tất sớm nhất. Offset chỉ được mở sau khi observation đã publish hoặc GPS bị loại có chủ đích. Khi restart chồng lên source offset của TripGate state đã restore, gate bỏ state RAM đó và dựng lại từ raw replay để không bỏ mất buffer.

Thiết kế "buffer mục tiêu 8 điểm, gửi ngay khi đủ" trước đây đã bị loại bỏ: so sánh match thật giữa trace 5 điểm và 8 điểm trên cùng case (kể cả case khó dưới cầu vượt có nhiễu) cho kết quả route giống nhau — 8 điểm không chính xác hơn 5 điểm. Vấn đề thật chỉ xảy ra khi điểm cuối cùng của trace rơi đúng vị trí nhạy cảm (gần rẽ/giao lộ chồng lấn), và lỗi này xảy ra như nhau ở cả 5 và 8 điểm. Overlap 2 (thay vì 1 trước đây) là cơ chế thực sự sửa được lỗi này, xem bảng case bên dưới.

## Road class đủ điều kiện traffic

Chỉ các class sau có `traffic_eligible=true`:

```text
motorway, motorway_link,
trunk, trunk_link,
primary, primary_link,
secondary, secondary_link,
tertiary, tertiary_link
```

Residential, service và các đường nhỏ hơn vẫn có thể map matching cho hành trình, nhưng hiện không được đưa vào congestion.

## Case đã kiểm tra

- Đường dễ, hai chiều/nhiều làn, ngược chiều, quay đầu.
- Cầu vượt và đường dưới, giao lộ phức tạp.
- GPS gần một đường khác, trace 5/8 điểm.
- Đứng yên đèn đỏ/tắc và overlap giữa trace.
- Đường nhỏ đi ra đường lớn.
- Point `FILTERED` được khôi phục đúng traversal trên transition HMM.

Fixture Cửa Nam đã cho ba driver cùng chuỗi 8 điểm, bao gồm `MATCHED`, `FILTERED + true` và tốc độ `0`, không có traversal ngoài dự kiến.

### Bộ case `data/map-matching-cases/` — overlap 0/1/2/3

Chạy thật qua GraphHopper match, so kết quả edge trả về (không chỉ nhìn geometry đầu vào):

| Case | Không có tương lai | Overlap 1 | Overlap 2 | Overlap 3 |
|---|---|---|---|---|
| Đường song song | Đúng | Đúng | Đúng | Đúng |
| Dừng gần cầu vượt | Sai | Vẫn sai | Đúng | Đúng |
| Đường dưới cầu dài | Đúng | Đúng | Đúng | Đúng |
| Điểm cắt nhạy cảm | Sai | Vẫn sai | Đúng | Đúng |

Overlap=1 (giá trị cũ) không cải thiện gì so với không có ngữ cảnh tương lai ở 2 case khó nhất. Overlap=2 là điểm đủ tối thiểu; overlap=3 không cho thêm cải thiện nào. Cỡ mẫu hiện tại chỉ 4 case, cần mở rộng thêm trước khi coi đây là kết luận cuối cùng.
