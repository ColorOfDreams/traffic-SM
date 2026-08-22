param(
    [string]$OutputPath = "D:\vinsmartfuture\docs\API_docs.docx"
)

$ErrorActionPreference = "Stop"
Add-Type -AssemblyName System.IO.Compression
Add-Type -AssemblyName System.IO.Compression.FileSystem

if (-not (Test-Path -LiteralPath $OutputPath)) {
    throw "DOCX template not found: $OutputPath"
}

function XmlEscape([string]$Text) {
    if ($null -eq $Text) { return "" }
    return [System.Security.SecurityElement]::Escape($Text)
}

function Paragraph([string]$Text, [string]$Style = "", [bool]$Bold = $false, [bool]$Italic = $false) {
    $styleXml = if ($Style) { "<w:pStyle w:val=`"$Style`"/>" } else { "" }
    $runProps = ""
    if ($Bold) { $runProps += "<w:b/><w:bCs/>" }
    if ($Italic) { $runProps += "<w:i/><w:iCs/>" }
    $runPropsXml = if ($runProps) { "<w:rPr>$runProps</w:rPr>" } else { "" }
    return "<w:p><w:pPr>$styleXml<w:spacing w:after=`"120`"/></w:pPr><w:r>$runPropsXml<w:t xml:space=`"preserve`">$(XmlEscape $Text)</w:t></w:r></w:p>"
}

function Heading([int]$Level, [string]$Text) {
    return Paragraph $Text "Heading$Level"
}

function Bullet([string]$Text) {
    return "<w:p><w:pPr><w:pStyle w:val=`"ListParagraph`"/><w:numPr><w:ilvl w:val=`"0`"/><w:numId w:val=`"1`"/></w:numPr><w:spacing w:after=`"80`"/></w:pPr><w:r><w:t xml:space=`"preserve`">$(XmlEscape $Text)</w:t></w:r></w:p>"
}

function CodeBlock([string]$Text) {
    $runs = New-Object System.Text.StringBuilder
    $lines = $Text -split "`r?`n"
    for ($index = 0; $index -lt $lines.Count; $index++) {
        [void]$runs.Append("<w:r><w:rPr><w:rFonts w:ascii=`"Consolas`" w:hAnsi=`"Consolas`" w:eastAsia=`"Consolas`"/><w:sz w:val=`"18`"/><w:szCs w:val=`"18`"/><w:color w:val=`"1F2937`"/></w:rPr><w:t xml:space=`"preserve`">$(XmlEscape $lines[$index])</w:t>")
        if ($index -lt $lines.Count - 1) { [void]$runs.Append("<w:br/>") }
        [void]$runs.Append("</w:r>")
    }
    return "<w:p><w:pPr><w:pBdr><w:top w:val=`"single`" w:color=`"D1D5DB`" w:sz=`"4`"/><w:bottom w:val=`"single`" w:color=`"D1D5DB`" w:sz=`"4`"/><w:left w:val=`"single`" w:color=`"D1D5DB`" w:sz=`"4`"/><w:right w:val=`"single`" w:color=`"D1D5DB`" w:sz=`"4`"/></w:pBdr><w:shd w:fill=`"F8FAFC`" w:val=`"clear`"/><w:spacing w:before=`"100`" w:after=`"180`"/><w:ind w:left=`"120`" w:right=`"120`"/></w:pPr>$runs</w:p>"
}

function Table([string[]]$Headers, [object[]]$Rows, [int[]]$Widths = @()) {
    if ($Widths.Count -eq 0) {
        $base = [math]::Floor(9000 / $Headers.Count)
        $Widths = @(for ($i = 0; $i -lt $Headers.Count; $i++) { $base })
    }
    $builder = New-Object System.Text.StringBuilder
    [void]$builder.Append('<w:tbl><w:tblPr><w:tblW w:type="pct" w:w="100%"/><w:tblBorders><w:top w:val="single" w:color="CBD5E1" w:sz="4"/><w:left w:val="single" w:color="CBD5E1" w:sz="4"/><w:bottom w:val="single" w:color="CBD5E1" w:sz="4"/><w:right w:val="single" w:color="CBD5E1" w:sz="4"/><w:insideH w:val="single" w:color="E2E8F0" w:sz="4"/><w:insideV w:val="single" w:color="E2E8F0" w:sz="4"/></w:tblBorders><w:tblCellMar><w:top w:w="80" w:type="dxa"/><w:left w:w="100" w:type="dxa"/><w:bottom w:w="80" w:type="dxa"/><w:right w:w="100" w:type="dxa"/></w:tblCellMar></w:tblPr><w:tblGrid>')
    foreach ($width in $Widths) { [void]$builder.Append("<w:gridCol w:w=`"$width`"/>") }
    [void]$builder.Append('</w:tblGrid><w:tr><w:trPr><w:tblHeader/></w:trPr>')
    for ($i = 0; $i -lt $Headers.Count; $i++) {
        [void]$builder.Append("<w:tc><w:tcPr><w:tcW w:w=`"$($Widths[$i])`" w:type=`"dxa`"/><w:shd w:fill=`"DCE6F1`" w:val=`"clear`"/></w:tcPr><w:p><w:r><w:rPr><w:b/><w:bCs/></w:rPr><w:t xml:space=`"preserve`">$(XmlEscape $Headers[$i])</w:t></w:r></w:p></w:tc>")
    }
    [void]$builder.Append('</w:tr>')
    foreach ($row in $Rows) {
        [void]$builder.Append('<w:tr>')
        for ($i = 0; $i -lt $Headers.Count; $i++) {
            $value = if ($i -lt $row.Count) { [string]$row[$i] } else { "" }
            [void]$builder.Append("<w:tc><w:tcPr><w:tcW w:w=`"$($Widths[$i])`" w:type=`"dxa`"/></w:tcPr><w:p><w:r><w:t xml:space=`"preserve`">$(XmlEscape $value)</w:t></w:r></w:p></w:tc>")
        }
        [void]$builder.Append('</w:tr>')
    }
    [void]$builder.Append('</w:tbl>')
    return $builder.ToString()
}

$body = New-Object System.Text.StringBuilder
function Add([string]$Xml) { [void]$body.Append($Xml) }

Add (Paragraph "API DOCUMENTATION" "Title")
Add (Table @("Thông tin", "Giá trị") @(
    ,@("Tên dự án", "vinGSM – Ride-hailing Traffic Congestion System"),
    ,@("Phạm vi", "Location Service, Traffic UI API, E2E Demo, Simulator và Replay"),
    ,@("Phiên bản tài liệu", "1.0"),
    ,@("Ngày cập nhật", "21/08/2026"),
    ,@("Trạng thái", "Current – đối chiếu source code")
) @(2200, 6800))
Add '<w:p><w:r><w:br w:type="page"/></w:r></w:p>'
Add (Heading 1 "MỤC LỤC")
Add '<w:sdt><w:sdtPr><w:alias w:val="Mục lục"/></w:sdtPr><w:sdtContent><w:p><w:r><w:fldChar w:fldCharType="begin" w:dirty="true"/><w:instrText xml:space="preserve">TOC \h \o &quot;1-3&quot;</w:instrText><w:fldChar w:fldCharType="separate"/></w:r></w:p><w:p><w:r><w:fldChar w:fldCharType="end"/></w:r></w:p></w:sdtContent></w:sdt>'
Add '<w:p><w:r><w:br w:type="page"/></w:r></w:p>'

Add (Heading 1 "1. Tổng quan")
Add (Paragraph "Tài liệu mô tả hợp đồng HTTP đang được triển khai trong source code. Hệ thống nhận GPS dạng CSV, canonicalize và lọc trước Map Matching; kết quả matched được dùng để tính Congestion và xuất bản trạng thái từng traversal vào Tile38.")
Add (Heading 2 "1.1. Luồng dữ liệu")
Add (CodeBlock "Client/Simulator → POST /locations (CSV) → Canonical Filter → Kafka gps.raw.v2`n→ Map Matching → Kafka gps.matched.v2 → Congestion 5 phút → Tile38`n→ /ui/traffic/query → Map Manager")
Add (Heading 2 "1.2. Base URL")
Add (Table @("Thành phần", "Base URL local", "Proxy từ Vite UI") @(
    ,@("Location Service", "http://localhost:8080", "/api → bỏ prefix /api"),
    ,@("Simulator Service", "http://localhost:8090", "/simulator-api → bỏ prefix /simulator-api")
) @(2400, 3200, 3400))
Add (Heading 2 "1.3. Authentication và bảo mật")
Add (Paragraph "Source code hiện tại không triển khai authentication/authorization và không có rate limiter ở tầng ứng dụng. Các endpoint demo, metrics và simulator phải được giới hạn trong mạng nội bộ hoặc đặt sau API Gateway trước khi public.")
Add (Heading 2 "1.4. Quy ước chung")
Add (Bullet "JSON dùng Content-Type: application/json; CSV dùng text/csv; Prometheus metrics dùng text/plain.")
Add (Bullet "Thời gian JSON dùng RFC3339/RFC3339Nano; Unix timestamp trong traffic dùng milliseconds.")
Add (Bullet "Tọa độ JSON/CSV dùng lat, lng; GeoJSON geometry dùng thứ tự [longitude, latitude].")
Add (Bullet "Các tác vụ Simulator, Replay và E2E là bất đồng bộ: POST trả 202, client polling endpoint trạng thái.")

$endpointRows = @(
    ,@("Location", "GET", "/health", "Kiểm tra readiness"),
    ,@("Location", "GET", "/metrics/performance", "Snapshot performance dạng JSON"),
    ,@("Location", "GET", "/metrics", "Prometheus metrics"),
    ,@("Location", "POST", "/locations", "Ingest GPS CSV"),
    ,@("Location", "POST", "/demo/congestion/flush-now", "Yêu cầu worker flush cửa sổ có thể finalise"),
    ,@("UI", "GET", "/ui/graph-edges", "GeoJSON graph trong bbox"),
    ,@("UI", "POST", "/ui/traffic/query", "Trạng thái congestion theo traversal"),
    ,@("UI", "POST", "/ui/input-filter/preview", "Preview canonical filter"),
    ,@("UI", "POST", "/ui/map-match/graphhopper", "Map Matching đồng bộ"),
    ,@("E2E", "POST", "/ui/e2e-test/runs", "Tạo E2E run từ CSV"),
    ,@("E2E", "GET", "/ui/e2e-test/runs/{runID}", "Đọc tiến trình E2E"),
    ,@("Simulator", "GET", "/health", "Kiểm tra Simulator"),
    ,@("Simulator", "POST", "/runs", "Khởi động GPS Simulator"),
    ,@("Simulator", "GET", "/runs/current", "Đọc run hiện tại"),
    ,@("Simulator", "POST", "/runs/current/stop", "Dừng Simulator"),
    ,@("Replay", "POST", "/replays", "Replay CSV lịch sử 1×"),
    ,@("Replay", "GET", "/replays/current", "Đọc replay hiện tại"),
    ,@("Replay", "POST", "/replays/current/stop", "Dừng replay")
)
Add (Heading 1 "2. Danh sách endpoint")
Add (Table @("Service", "Method", "Path", "Mô tả") $endpointRows @(1500, 1000, 3100, 3400))

Add (Heading 1 "3. Location Service API")
Add (Heading 2 "3.1. GET /health")
Add (Paragraph "Trả 200 khi HTTP service hoạt động.")
Add (CodeBlock '{"status":"ok"}')

Add (Heading 2 "3.2. POST /locations")
Add (Paragraph "Nhận tối đa 10 MiB CSV. Header phải có đúng 19 cột; thứ tự có thể thay đổi nếu tên cột đầy đủ và duy nhất. Dữ liệu hợp lệ được canonicalize rồi publish bất đồng bộ vào Kafka gps.raw.v2; handler chờ callback Kafka trước khi trả response.")
Add (Heading 3 "Request")
Add (CodeBlock "Content-Type: text/csv`n`ndriver_id,t_timestamp,lat,lng,bearing,bearing_acc,horizontal_acc,speed,speed_acc,time_delta,vertical_acc,status,vehicle_type,time,timestamp,altitude,side,delta_time,distance`ndriver-001,28:05.000,21.0360,105.8075,90,2,8,4.2,0.5,5,3,IN TRIP,bike,8/21/2026 15:28,1787300885000,10,,5,21")
Add (Heading 3 "Response 202")
Add (CodeBlock @'
{
  "received": 1,
  "published": 1,
  "rejected": 0,
  "filtered": 0,
  "filtered_horizontal_accuracy": 0,
  "publish_failed": 0
}
'@)
Add (Heading 3 "Quy tắc canonical chính")
Add (Bullet "Matching candidate: status=IN TRIP; vehicle hợp lệ; horizontal_acc từ 0 đến 20 m; speed_acc ≤ 5 m/s nếu có; vertical_acc ≤ 30 m nếu có.")
Add (Bullet "Lifecycle control: status=ONLINE và vehicle hợp lệ; được chuyển Trip Gate, không đi Map Matching như điểm IN TRIP.")
Add (Bullet "Speed observation candidate dùng cho Congestion: có speed; có speed_acc ≤ 5 m/s; horizontal_acc < 20 m.")
Add (Bullet "Vehicle aliases car_sharing/partner/truck/bus → car; motorbike/motorcycle/scooter → bike.")
Add (Table @("HTTP", "Điều kiện") @(
    ,@("202", "Đã xử lý CSV và không có lỗi publish"),
    ,@("400", "CSV/header lỗi hoặc body vượt giới hạn"),
    ,@("422", "Tất cả record bị reject"),
    ,@("503", "Một hoặc nhiều CanonicalEvent publish Kafka thất bại")
) @(1400, 7600))

Add (Heading 2 "3.3. GET /metrics/performance")
Add (Paragraph "Trả snapshot JSON gồm runtime, api, match và congestion. Các nhóm chính: số GPS nhận/publish/reject/filter; matched/unmatched/traffic_eligible; congestion consumed/used/flush/tile38; histogram latency count/average/max.")
Add (CodeBlock @'
{
  "runtime": {"congestion_window_seconds":300,"congestion_update_interval_seconds":300,"demo_controls_enabled":true},
  "api": {"gps_received":6000,"gps_published":6000,"gps_rejected":0},
  "match": {"matched":5900,"unmatched":100,"traffic_eligible":5700},
  "congestion": {"used":5700,"flushes":1,"tile38_updates":240}
}
'@)

Add (Heading 2 "3.4. GET /metrics")
Add (Paragraph "Cùng nguồn dữ liệu với /metrics/performance nhưng serialize theo Prometheus exposition format. Dùng cho Prometheus scrape; không phải JSON.")

Add (Heading 2 "3.5. POST /demo/congestion/flush-now")
Add (Paragraph "Chỉ tồn tại khi ENABLE_DEMO_CONTROLS=true. Gửi yêu cầu đến tất cả congestion workers. Flush không làm thay đổi luật production và không finalise bucket thuộc cửa sổ 5 phút đang mở.")
Add (CodeBlock '{"flushed_at":"2026-08-21T08:42:02.980698419Z","status":"flushed","workers":4}')

Add (Heading 1 "4. Traffic/UI API")
Add (Heading 2 "4.1. GET /ui/graph-edges")
Add (Table @("Query", "Kiểu", "Bắt buộc", "Mô tả") @(
    ,@("city", "string", "Không", "hanoi hoặc hochiminh; mặc định hanoi"),
    ,@("bbox", "string", "Có", "west,south,east,north"),
    ,@("limit", "integer", "Không", "Mặc định 1000; tối đa 5000")
) @(1800, 1300, 1400, 4500))
Add (CodeBlock "GET /ui/graph-edges?city=hochiminh&bbox=106.68,10.76,106.72,10.80&limit=1000")
Add (Paragraph "Response là GeoJSON FeatureCollection. Mỗi feature có id, geometry và properties từ fields của edge trong Tile38.")

Add (Heading 2 "4.2. POST /ui/traffic/query")
Add (Paragraph "Query trạng thái traffic theo danh sách traversal key của một loại xe. City quyết định Tile38 collection; vehicle_type quyết định prefix car_ hoặc bike_.")
Add (CodeBlock @'
{
  "city": "hochiminh",
  "vehicle_type": "bike",
  "traversal_keys": [42, 43]
}
'@)
Add (CodeBlock @'
{
  "items": [{
    "traversal_key": 42,
    "vehicle_type": "bike",
    "traffic_status": "MODERATE",
    "current_speed": 6.4,
    "reference_speed": 11.1,
    "ratio": 0.576,
    "score": 0.424,
    "driver_count": 12,
    "data_sufficient": true,
    "minimum_driver_count": 5,
    "window_seconds": 300
  }]
}
'@)
Add (Table @("HTTP/code", "Ý nghĩa") @(
    ,@("400 invalid_request", "JSON không hợp lệ, traversal key âm hoặc thiếu vehicle_type"),
    ,@("400 invalid_city", "city không phải hanoi/hochiminh"),
    ,@("502 tile38_error", "Không đọc được Tile38 hoặc batch response thiếu")
) @(2200, 6800))

Add (Heading 2 "4.3. POST /ui/input-filter/preview")
Add (Paragraph "Body là CSV cùng schema /locations, tối đa 1 MiB. Endpoint không publish Kafka; nó trả quyết định canonical theo từng dòng để debug trước Map Matching.")
Add (CodeBlock @'
{
  "stats": {
    "received": 80,
    "accepted": 68,
    "matching_candidates": 60,
    "lifecycle_controls": 8,
    "filtered": 12,
    "rejected": 0,
    "filtered_horizontal_accuracy": 6
  },
  "decisions": [{"row":2,"decision":"accepted","reason":"matching_candidate","event":{}}]
}
'@)
Add (Paragraph "decision ∈ accepted|filtered|rejected. reason thường gặp: matching_candidate, lifecycle_control, status_not_in_trip, unknown_vehicle_type, horizontal_accuracy_above_20m, speed_accuracy_above_5mps, vertical_accuracy_above_30m, malformed_csv_row.")

Add (Heading 2 "4.4. POST /ui/map-match/graphhopper")
Add (Table @("Field", "Kiểu", "Bắt buộc", "Validation") @(
    ,@("driver_id", "string", "Có", "Không rỗng"),
    ,@("vehicle_type", "string", "Có", "car hoặc bike"),
    ,@("points", "array", "Có", "Ít nhất 2 điểm"),
    ,@("points[].lat/lng", "number", "Có", "Lat [-90,90], lng [-180,180]"),
    ,@("points[].recorded_at", "RFC3339", "Có", "Tăng nghiêm ngặt"),
    ,@("points[].speed_mps", "number", "Có", "≥ 0")
) @(2200, 1500, 1300, 4000))
Add (CodeBlock @'
{
  "driver_id":"demo-01",
  "vehicle_type":"bike",
  "points":[
    {"lat":21.0360,"lng":105.8075,"recorded_at":"2026-08-21T08:00:00Z","speed_mps":4.0},
    {"lat":21.0362,"lng":105.8078,"recorded_at":"2026-08-21T08:00:05Z","speed_mps":3.5}
  ]
}
'@)
Add (Paragraph "Response gồm raw LineString, matched LineString (nullable), từng point với snapped [lng,lat], snap_distance_m, traversal_key, traffic_eligible và stats distance/duration.")
Add (Table @("HTTP/code", "Ý nghĩa") @(
    ,@("400 invalid_request", "JSON không hợp lệ hoặc có field lạ"),
    ,@("400 invalid_trace", "Trace vi phạm validation"),
    ,@("503 graphhopper_unavailable", "Preview matcher chưa cấu hình"),
    ,@("502 graphhopper_match_failed", "GraphHopper request lỗi"),
    ,@("502 graphhopper_response_invalid", "Response GraphHopper không hợp lệ")
) @(2600, 6400))

Add (Heading 1 "5. E2E Demo API")
Add (Heading 2 "5.1. POST /ui/e2e-test/runs")
Add (Paragraph "Body là CSV /locations, tối đa 10 MiB. Endpoint rebase thời gian GPS về hiện tại, publish vào pipeline production và trả run để polling.")
Add (Table @("Query", "Mặc định", "Validation / ý nghĩa") @(
    ,@("driver_count", "5", "1..20; nhân bản source driver nếu preserve=false"),
    ,@("preserve_source_drivers", "false", "true giữ driver_id gốc; tối đa 20 driver"),
    ,@("city", "hanoi", "hanoi hoặc hochiminh"),
    ,@("expected_traversal_key", "null", "Số nguyên dương; traversal mong đợi")
) @(2600, 1600, 4800))
Add (CodeBlock "POST /ui/e2e-test/runs?city=hanoi&driver_count=10&preserve_source_drivers=true")
Add (Heading 2 "5.2. GET /ui/e2e-test/runs/{runID}")
Add (Paragraph "Run tồn tại 30 phút. status thường là running, completed hoặc failed. stages chứa kafka_raw, map matching/matched và congestion/Tile38 với count, expected, details. next_poll_ms hướng dẫn nhịp polling.")
Add (CodeBlock @'
{
  "run_id":"e2e-20260821-150405-001",
  "status":"running",
  "started_at":"2026-08-21T08:04:05Z",
  "driver_ids":["driver-01"],
  "stages":[{"key":"kafka_raw","status":"complete","count":8,"expected":8}],
  "next_poll_ms":2000
}
'@)

Add (Heading 1 "6. Simulator Service API")
Add (Heading 2 "6.1. GET /health")
Add (CodeBlock '{"status":"ok"}')

Add (Heading 2 "6.2. POST /runs")
Add (Paragraph "Khởi động tối đa một Simulator/Replay tại một thời điểm. Với city=all, driver_count là số tài xế mỗi thành phố; backend tạo tổng gấp đôi và chia chính xác 50/50 theo thành phố trước khi chia bike/car.")
Add (Table @("Field", "Kiểu", "Bắt buộc", "Validation / mặc định") @(
    ,@("city", "string", "Không", "hanoi|hochiminh|all; mặc định hanoi"),
    ,@("driver_count", "integer", "Có", "1000|5000|10000|20000|40000; với all là mỗi thành phố"),
    ,@("duration_seconds", "integer", "Có", "15..300"),
    ,@("requests_per_minute", "integer", "Có", "12|30|60"),
    ,@("bike_percent", "integer", "Không", "0..100; mặc định 70; Manager gửi 50"),
    ,@("scenario", "string", "Không", "normal|rush_hour|stop_go|realistic; mặc định normal"),
    ,@("seed", "integer", "Không", "Mặc định 42; giúp tái lập kịch bản")
) @(2200, 1400, 1300, 4100))
Add (CodeBlock @'
{
  "city":"all",
  "driver_count":1000,
  "duration_seconds":300,
  "requests_per_minute":30,
  "bike_percent":50,
  "scenario":"rush_hour",
  "seed":42
}
'@)
Add (CodeBlock @'
{
  "id":"gps-1000-20260821-090036.917334810",
  "status":"running",
  "phase":"preparing_routes",
  "input":{"city":"all","driver_count":1000,"duration_seconds":300,"requests_per_minute":30,"bike_percent":50,"scenario":"rush_hour","seed":42},
  "expected_points":300000,
  "started_at":"2026-08-21T09:00:36.917334810Z"
}
'@)
Add (Paragraph "Công thức: actual_driver_count = driver_count × 2 khi city=all, ngược lại bằng driver_count. expected_points = actual_driver_count × requests_per_minute × duration_seconds / 60.")

Add (Heading 2 "6.3. GET /runs/current")
Add (Paragraph "Trả snapshot gần nhất. status ∈ running|completed|failed|stopped; phase ∈ preparing_routes|running_load|completed|failed|stopped. Run completed có finished_at và vegeta_report.")
Add (Heading 2 "6.4. POST /runs/current/stop")
Add (Paragraph "Gửi cancel và trả snapshot trước khi goroutine chuyển hẳn sang stopped. Client nên polling GET /runs/current cho đến khi status=stopped. Trả 409 nếu không có run đang chạy.")

Add (Heading 1 "7. Replay API")
Add (Heading 2 "7.1. POST /replays")
Add (Paragraph "Replay các source CSV đã cấu hình theo tốc độ thời gian thật 1×. Driver ID được prefix theo replay run; timestamp được dịch về thời điểm chạy.")
Add (Table @("Field", "Kiểu", "Bắt buộc", "Validation") @(
    ,@("source_start", "RFC3339", "Có", "Phải có timezone"),
    ,@("duration_seconds", "integer", "Có", "15..300")
) @(2300, 1800, 1500, 3400))
Add (CodeBlock '{"source_start":"2026-07-23T08:28:00+07:00","duration_seconds":60}')
Add (Heading 2 "7.2. GET /replays/current")
Add (Paragraph "Response gồm id, status, phase, source_start, duration_seconds, started_at, finished_at, error và progress.")
Add (Table @("Progress field", "Ý nghĩa") @(
    ,@("source_rows / selected_rows", "Tổng source đọc và số dòng thuộc khoảng thời gian"),
    ,@("duplicate_rows / malformed_rows", "Dòng trùng và sai schema/time"),
    ,@("sent_rows / accepted_requests", "Số dòng gửi và request 2xx"),
    ,@("published_rows / filtered_rows", "Kết quả trả về từ /locations"),
    ,@("canonical_rejected_rows / publish_failed_rows", "Reject canonical và lỗi Kafka"),
    ,@("current_source_time / max_schedule_lag_ms", "Tiến độ thời gian source và độ trễ lịch phát")
) @(3600, 5400))
Add (Heading 2 "7.3. POST /replays/current/stop")
Add (Paragraph "Dừng replay đang chạy. Trả 202 với snapshot; 409 nếu không có replay active.")

Add (Heading 1 "8. Error handling")
Add (Table @("HTTP", "Ý nghĩa chung", "Ví dụ") @(
    ,@("200", "Đọc/preview thành công", "health, traffic, map match"),
    ,@("202", "Đã nhận tác vụ bất đồng bộ", "locations, E2E, simulator, replay"),
    ,@("400", "Input/schema/query không hợp lệ", "invalid_request, invalid_city"),
    ,@("404", "Không có run/resource", "run_not_found, no run started"),
    ,@("409", "Xung đột trạng thái", "Run khác đang active; không có run để stop"),
    ,@("413", "Body vượt MaxBytesReader", "CSV/JSON quá lớn"),
    ,@("422", "CSV đọc được nhưng không có record hợp lệ", "all_records_rejected"),
    ,@("502", "Dependency trả lỗi/response sai", "GraphHopper, Tile38"),
    ,@("503", "Dependency/config chưa sẵn sàng", "Kafka publish, E2E/replay unavailable")
) @(1200, 3900, 3900))
Add (Paragraph "Location/UI error thường có {code,message,row?}. Simulator/Replay error có {error}. Client không nên parse message để điều khiển nghiệp vụ khi đã có code.")

Add (Heading 1 "9. Appendix A – CSV GPS schema")
$csvRows = @(
    ,@("driver_id", "string", "Có", "ID duy nhất của tài xế"),
    ,@("t_timestamp", "string", "Có", "MM:SS.s; kết hợp với time"),
    ,@("lat", "number", "Có", "[-90,90], độ"),
    ,@("lng", "number", "Có", "[-180,180], độ"),
    ,@("bearing", "number", "Không", "[0,360), độ"),
    ,@("bearing_acc", "number", "Không", "≥0, độ"),
    ,@("horizontal_acc", "number", "Có", "Mét; matching ≤20"),
    ,@("speed", "number", "Không", "m/s; tốc độ hợp lý tối đa 33.33 m/s"),
    ,@("speed_acc", "number", "Không", "m/s; matching ≤5"),
    ,@("time_delta", "number", "Không", "≥0, giây"),
    ,@("vertical_acc", "number", "Không", "Mét; matching ≤30"),
    ,@("status", "string", "Có", "IN TRIP hoặc ONLINE cho pipeline chính"),
    ,@("vehicle_type", "string", "Có", "car/bike hoặc alias được chuẩn hóa"),
    ,@("time", "string", "Có", "M/D/YYYY HH:mm, Asia/Ho_Chi_Minh"),
    ,@("timestamp", "string", "Không", "Unix milliseconds từ source"),
    ,@("altitude", "number", "Không", "Mét"),
    ,@("side", "string", "Không", "Thông tin phía đường nếu có"),
    ,@("delta_time", "number", "Không", "≥0, giây"),
    ,@("distance", "number", "Không", "≥0, mét")
)
Add (Table @("Cột", "Kiểu", "Bắt buộc", "Đơn vị / quy tắc") $csvRows @(2100, 1300, 1400, 4200))

Add (Heading 1 "10. Appendix B – Congestion và versioning")
Add (Bullet "Production window và update interval hiện là 300 giây; minimum_driver_count=5.")
Add (Bullet "Status theo ratio tốc độ: FREE ≥0.7; MODERATE ≥0.5; SLOW ≥0.2; CONGESTED <0.2.")
Add (Bullet "Vehicle traffic được lưu riêng car_* và bike_*; traversal_key gắn graph_version.")
Add (Bullet "API hiện chưa có prefix /v1. Thay đổi breaking nên bổ sung version path hoặc content negotiation trước khi public.")
Add (Bullet "Tài liệu này được sinh từ source ngày 21/08/2026. Chạy scripts/generate_api_docs.ps1 sau khi thay đổi route/schema.")

$section = '<w:sectPr><w:pgSz w:w="11906" w:h="16838" w:orient="portrait"/><w:pgMar w:top="1134" w:right="1134" w:bottom="1134" w:left="1134" w:header="708" w:footer="708" w:gutter="0"/><w:pgNumType/><w:docGrid w:linePitch="360"/></w:sectPr>'
$documentXml = '<?xml version="1.0" encoding="UTF-8" standalone="yes"?>' +
    '<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006" mc:Ignorable=""><w:body>' +
    $body.ToString() + $section + '</w:body></w:document>'

$coreXml = '<?xml version="1.0" encoding="UTF-8" standalone="yes"?>' +
    '<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:dcterms="http://purl.org/dc/terms/" xmlns:dcmitype="http://purl.org/dc/dcmitype/" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">' +
    '<dc:title>API Documentation – Traffic Congestion System</dc:title><dc:subject>Location, Traffic, E2E, Simulator and Replay APIs</dc:subject><dc:creator>Vinsmartfuture</dc:creator><cp:lastModifiedBy>Codex</cp:lastModifiedBy><cp:revision>1</cp:revision><dcterms:created xsi:type="dcterms:W3CDTF">2026-08-21T00:00:00Z</dcterms:created><dcterms:modified xsi:type="dcterms:W3CDTF">2026-08-21T00:00:00Z</dcterms:modified></cp:coreProperties>'

$temporaryPath = "$OutputPath.tmp"
if (Test-Path -LiteralPath $temporaryPath) { Remove-Item -LiteralPath $temporaryPath -Force }
$sourceArchive = [System.IO.Compression.ZipFile]::OpenRead($OutputPath)
$targetArchive = [System.IO.Compression.ZipFile]::Open($temporaryPath, [System.IO.Compression.ZipArchiveMode]::Create)
try {
    foreach ($entry in $sourceArchive.Entries) {
        $newEntry = $targetArchive.CreateEntry($entry.FullName, [System.IO.Compression.CompressionLevel]::Optimal)
        $targetStream = $newEntry.Open()
        try {
            if ($entry.FullName -eq "word/document.xml") {
                $bytes = [System.Text.Encoding]::UTF8.GetBytes($documentXml)
                $targetStream.Write($bytes, 0, $bytes.Length)
            } elseif ($entry.FullName -eq "docProps/core.xml") {
                $bytes = [System.Text.Encoding]::UTF8.GetBytes($coreXml)
                $targetStream.Write($bytes, 0, $bytes.Length)
            } else {
                $sourceStream = $entry.Open()
                try { $sourceStream.CopyTo($targetStream) } finally { $sourceStream.Dispose() }
            }
        } finally {
            $targetStream.Dispose()
        }
    }
} finally {
    $targetArchive.Dispose()
    $sourceArchive.Dispose()
}

Move-Item -LiteralPath $temporaryPath -Destination $OutputPath -Force
Write-Output $OutputPath
