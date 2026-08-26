main.go
→ đọc config
→ tạo Kafka client
→ tạo GraphHopper client
→ chạy Match Worker
→ kết nối Tile38
→ chạy Congestion Worker
→ tạo HTTP handler
→ lắng nghe port 8080


khi có request  
POST /locations
→ api.go đọc CSV
→ canonical.go parse và validate
→ tạo CanonicalEvent
→ Kafka client ghi từng CanonicalEvent vào gps.raw

Match Worker đọc gps.raw    
→ gom CanonicalEvent theo driver_id trong RAM
→ đủ 5 point thì tạo Trace
→ gửi Trace sang GraphHopper
→ GraphHopper trả kết quả map matching
→ chuyển thành []MatchedObservation
→ mỗi MatchedObservation thành một Kafka message
→ ghi vào gps.matched



Congestion Worker đọc gps.matched
→ gom theo graph_version + traversal_key trong RAM
→ hết cửa sổ 10 giây
→ lấy median speed
→ tính ratio, score và level
→ FSET cập nhật edge trong Tile38
→ commit Kafka offset
→ xóa buffer congestion cũ

