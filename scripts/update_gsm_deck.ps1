param(
    [string]$InputPath = "docs/GSM_no_UTEHY.pptx",
    [string]$OutputPath = "docs/GSM_no_UTEHY_updated.pptx"
)

$ErrorActionPreference = "Stop"
$inputFull = (Resolve-Path $InputPath).Path
$outputFull = Join-Path (Resolve-Path (Split-Path $OutputPath -Parent)).Path (Split-Path $OutputPath -Leaf)
$architectureSvg = (Resolve-Path "docs/realtime-gps-congestion-map-v2.svg").Path
$mapImage = (Resolve-Path "docs/_deck_media_check/image7.png").Path

$green = 0x5CA900
$darkGreen = 0x357A00
$yellow = 0x28C9FF
$dark = 0x39291D
$gray = 0x674F47
$lightGray = 0xF7F4F2
$white = 0xFFFFFF
$free = 0x55A630
$moderate = 0x28C9FF
$slow = 0x1C91F2
$congested = 0x3B30D9
$unknown = 0xA8A29E

function Add-Text($slide, [string]$text, [float]$x, [float]$y, [float]$w, [float]$h, [float]$size = 24, [int]$color = 0x39291D, [bool]$bold = $false, [int]$align = 1) {
    $shape = $slide.Shapes.AddTextbox(1, $x, $y, $w, $h)
    $shape.TextFrame.TextRange.Text = $text
    $shape.TextFrame.TextRange.Font.Name = "Arial"
    $shape.TextFrame.TextRange.Font.Size = $size
    $shape.TextFrame.TextRange.Font.Color.RGB = $color
    $shape.TextFrame.TextRange.Font.Bold = [int]$bold * -1
    $shape.TextFrame.TextRange.ParagraphFormat.Alignment = $align
    $shape.TextFrame.WordWrap = -1
    $shape.TextFrame.AutoSize = 0
    $shape.TextFrame.MarginLeft = 5
    $shape.TextFrame.MarginRight = 5
    $shape.TextFrame.MarginTop = 3
    $shape.TextFrame.MarginBottom = 3
    return $shape
}

function Add-Card($slide, [string]$heading, [string]$body, [float]$x, [float]$y, [float]$w, [float]$h, [int]$accent = 0x5CA900) {
    $card = $slide.Shapes.AddShape(5, $x, $y, $w, $h)
    $card.Fill.ForeColor.RGB = $white
    $card.Line.ForeColor.RGB = 0xDDD7D3
    $card.Line.Weight = 1.25
    $bar = $slide.Shapes.AddShape(1, $x, $y, 7, $h)
    $bar.Fill.ForeColor.RGB = $accent
    $bar.Line.Visible = 0
    Add-Text $slide $heading ($x + 18) ($y + 10) ($w - 30) 44 18 $dark $true | Out-Null
    Add-Text $slide $body ($x + 18) ($y + 60) ($w - 32) ($h - 70) 15 $gray $false | Out-Null
}

function Add-Pill($slide, [string]$text, [float]$x, [float]$y, [float]$w, [int]$fill, [int]$textColor = 0xFFFFFF) {
    $pill = $slide.Shapes.AddShape(5, $x, $y, $w, 36)
    $pill.Fill.ForeColor.RGB = $fill
    $pill.Line.Visible = 0
    $pill.TextFrame.TextRange.Text = $text
    $pill.TextFrame.TextRange.Font.Name = "Arial"
    $pill.TextFrame.TextRange.Font.Size = 16
    $pill.TextFrame.TextRange.Font.Bold = -1
    $pill.TextFrame.TextRange.Font.Color.RGB = $textColor
    $pill.TextFrame.TextRange.ParagraphFormat.Alignment = 2
    $pill.TextFrame.VerticalAnchor = 3
}

function Add-Arrow($slide, [float]$x1, [float]$y1, [float]$x2, [float]$y2, [int]$color = 0x5CA900) {
    $line = $slide.Shapes.AddLine($x1, $y1, $x2, $y2)
    $line.Line.ForeColor.RGB = $color
    $line.Line.Weight = 2.5
    $line.Line.EndArrowheadStyle = 3
}

function Set-Title($slide, [string]$title) {
    $titleShape = $null
    foreach ($shape in $slide.Shapes) {
        if ($shape.HasTextFrame -eq -1 -and $shape.Top -lt 70 -and $shape.Name -notlike "*Slide Number*") {
            $titleShape = $shape
            break
        }
    }
    if ($null -eq $titleShape) {
        $titleShape = Add-Text $slide $title 65 6 735 54 31 $white $true
    } else {
        $titleShape.TextFrame.TextRange.Text = $title
        $titleShape.TextFrame.TextRange.Font.Name = "Arial"
        $titleShape.TextFrame.TextRange.Font.Size = 24
        $titleShape.TextFrame.TextRange.Font.Bold = -1
        $titleShape.TextFrame.TextRange.Font.Color.RGB = $white
    }
}

function Clear-Body($slide, [bool]$keepPictures = $false) {
    for ($i = $slide.Shapes.Count; $i -ge 1; $i--) {
        $shape = $slide.Shapes.Item($i)
        $isTitle = $shape.HasTextFrame -eq -1 -and $shape.Top -lt 70 -and $shape.Name -notlike "*Slide Number*"
        $isNumber = $shape.Name -like "*Slide Number*"
        $isPicture = $shape.Type -eq 13
        if (-not $isTitle -and -not $isNumber -and -not ($keepPictures -and $isPicture)) {
            $shape.Delete()
        }
    }
}

function Add-PageLabel($slide, [string]$section) {
    Add-Text $slide $section 700 505 170 22 11 $gray $true 3 | Out-Null
}

$app = New-Object -ComObject PowerPoint.Application
try {
    $presentation = $app.Presentations.Open($inputFull, $false, $false, $false)
    $presentation.SaveAs($outputFull)

    $cover = $presentation.Slides.Item(1)
    $mapSlide = $presentation.Slides.Item(2)
    $problem = $presentation.Slides.Item(3)
    $business = $presentation.Slides.Item(4)
    $architecture = $presentation.Slides.Item(5)
    $limits = $presentation.Slides.Item(6)
    $thanks = $presentation.Slides.Item(7)

    $problem.MoveTo(2)
    $architecture.MoveTo(3)
    $business.MoveTo(4)
    $mapSlide.MoveTo(5)
    $limits.MoveTo(6)
    $thanks.MoveTo(7)

    $generic = $problem
    while ($presentation.Slides.Count -lt 17) {
        $dup = $generic.Duplicate()
        $dup.Item(1).MoveTo($presentation.Slides.Count)
    }

    # Reuse original visual slides at their final positions.
    $architecture.MoveTo(4)
    $mapSlide.MoveTo(10)
    $business.MoveTo(9)
    $limits.MoveTo(16)
    $thanks.MoveTo(17)

    # Slide 1: cover.
    $cover.MoveTo(1)
    foreach ($shape in $cover.Shapes) {
        if ($shape.HasTextFrame -eq -1 -and $shape.Name -notlike "*Slide Number*") {
            if ($shape.TextFrame.TextRange.Text -like "Phân tích GPS*") {
                $shape.TextFrame.TextRange.Text = "Hệ thống xác định tình trạng giao thông`rtừ dữ liệu GPS tài xế"
                $shape.TextFrame.TextRange.Font.Name = "Arial"
                $shape.TextFrame.TextRange.Font.Size = 34
                $shape.TextFrame.TextRange.Font.Bold = -1
            }
        }
    }

    # Slide 2: problem.
    $s = $presentation.Slides.Item(2); Clear-Body $s; Set-Title $s "GPS thô chưa thể trở thành trạng thái giao thông"
    Add-Card $s "GPS bị nhiễu" "Điểm GPS không nằm chính xác trên đường và có thể lệch ở giao lộ, cầu vượt." 60 120 255 230 $green
    Add-Card $s "Cần biết đúng chiều đường" "Mỗi observation phải được gắn vào directed edge thay vì chỉ tìm con đường gần nhất." 352 120 255 230 0xF2A51C
    Add-Card $s "Đầu ra phải dùng được" "Traffic snapshot cần tách car/bike và đủ rõ để phục vụ bản đồ, ETA, routing." 644 120 255 230 0xD9303B
    Add-Text $s "GPS thô  →  đoạn đường có hướng  →  trạng thái giao thông" 160 405 640 55 27 $dark $true 2 | Out-Null
    Add-PageLabel $s "BÀI TOÁN"

    # Slide 3: scope.
    $s = $presentation.Slides.Item(3); Clear-Body $s; Set-Title $s "Phạm vi: hai thành phố, hai loại phương tiện"
    Add-Card $s "Khu vực" "Hà Nội`rTP.HCM" 70 125 245 210 $green
    Add-Card $s "Phương tiện" "car`rbike" 355 125 245 210 0x4386F5
    Add-Card $s "Đầu ra" "Traffic snapshot gần thời gian thực cho directed edge." 640 125 245 210 0x13BDA7
    Add-Text $s "Chưa tập trung: traffic history dài hạn · triển khai toàn quốc" 130 390 700 50 22 $gray $true 2 | Out-Null
    Add-PageLabel $s "MỤC TIÊU & PHẠM VI"

    # Slide 4: architecture, preserve old image as thumbnail and use readable vector.
    $s = $presentation.Slides.Item(4); Set-Title $s "Pipeline từ GPS đến traffic snapshot"
    $oldPicture = $null
    foreach ($shape in $s.Shapes) { if ($shape.Type -eq 13) { $oldPicture = $shape; break } }
    if ($null -ne $oldPicture) { $oldPicture.Left = 815; $oldPicture.Top = 455; $oldPicture.Width = 110; $oldPicture.Height = 53 }
    $newPicture = $s.Shapes.AddPicture($architectureSvg, 0, -1, 35, 82, 890, 445)
    Add-PageLabel $s "KIẾN TRÚC"

    # Slide 5: ingestion.
    $s = $presentation.Slides.Item(5); Clear-Body $s; Set-Title $s "Chỉ GPS hợp lệ mới đi tiếp vào pipeline"
    $steps = @(
        @("1", "POST /locations", "CSV GPS, tối đa 10 MiB"),
        @("2", "Validate", "tọa độ · thời gian · tốc độ"),
        @("3", "Canonicalize", "m/s · UTC · car/bike"),
        @("4", "Publish", "Kafka gps.raw.v2")
    )
    for ($i=0; $i -lt $steps.Count; $i++) {
        $x = 45 + $i * 225
        Add-Pill $s $steps[$i][0] ($x + 78) 112 54 $green
        Add-Card $s $steps[$i][1] $steps[$i][2] $x 165 195 150 $green
        if ($i -lt 3) { Add-Arrow $s ($x + 195) 240 ($x + 225) 240 $green }
    }
    Add-Text $s "ONLINE = lifecycle control     ·     IN TRIP hợp lệ = traffic candidate     ·     HTTP 202 ≠ đã tính xong congestion" 60 370 840 72 19 $dark $true 2 | Out-Null
    Add-PageLabel $s "GPS INGESTION"

    # Slide 6: TripGate.
    $s = $presentation.Slides.Item(6); Clear-Body $s; Set-Title $s "TripGate phân biệt dừng chuyến và dừng giao thông"
    Add-Pill $s "ONLINE" 95 155 180 $unknown $white
    Add-Pill $s "PENDING_START" 390 155 180 $moderate $dark
    Add-Pill $s "ACTIVE" 685 155 180 $green $white
    Add-Arrow $s 275 173 390 173 $green; Add-Arrow $s 570 173 685 173 $green
    Add-Text $s "2 điểm ≥ 2 m/s   ·   dịch chuyển ≥ 10 m   ·   hoặc chờ 30 giây" 210 225 540 45 20 $dark $true 2 | Out-Null
    Add-Card $s "Dừng rồi chạy lại ≤ 60 giây" "Giữ dữ liệu: có thể là đèn đỏ hoặc congestion." 105 310 345 135 $green
    Add-Card $s "Chuyển sang ONLINE" "Kết thúc chuyến; phần dừng cuối có thể bị loại." 510 310 345 135 $moderate
    Add-PageLabel $s "TRIPGATE"

    # Slide 7: map matching.
    $s = $presentation.Slides.Item(7); Clear-Body $s; Set-Title $s "GraphHopper gắn GPS vào directed edge"
    Add-Card $s "HMM / Viterbi" "Tìm chuỗi edge hợp lý theo toàn trace, không chỉ chọn đường gần nhất." 60 125 260 245 $green
    Add-Card $s "Profile theo phương tiện" "car và bike có access rule riêng trên cùng graph version." 350 125 260 245 0x4386F5
    Add-Card $s "traversal_key" "Mỗi chiều đường có định danh riêng; tốc độ 0 vẫn được giữ." 640 125 260 245 0x7667F5
    Add-Text $s "Buffer 30 giây · tối thiểu 5 điểm mới · lookahead 2 điểm" 150 405 660 42 22 $dark $true 2 | Out-Null
    Add-PageLabel $s "MAP MATCHING"

    # Slide 8: congestion formula.
    $s = $presentation.Slides.Item(8); Clear-Body $s; Set-Title $s "Chuẩn hóa tốc độ theo từng đoạn đường"
    Add-Text $s "ratio = clamp(speed / reference_speed, 0, 1)" 120 125 720 54 29 $dark $true 2 | Out-Null
    Add-Text $s "ratio₅ₘ = Σ(ratio × time_weight) / Σ(time_weight)" 120 205 720 54 29 $dark $true 2 | Out-Null
    Add-Text $s "congestion_score = 1 − ratio₅ₘ" 120 285 720 54 29 $green $true 2 | Out-Null
    Add-Text $s "Observation mới hơn có trọng số cao hơn, tối đa gấp 2 lần điểm đầu cửa sổ." 120 365 720 42 18 $gray $false 2 | Out-Null
    Add-Pill $s "≥ 0.70  FREE" 105 430 165 $free
    Add-Pill $s "0.50–0.70  MODERATE" 290 430 190 $moderate $dark
    Add-Pill $s "0.20–0.50  SLOW" 500 430 165 $slow
    Add-Pill $s "< 0.20  CONGESTED" 685 430 180 $congested
    Add-PageLabel $s "CONGESTION"

    # Slide 9: publish and fallback, overwrite old business-rule slide.
    $s = $presentation.Slides.Item(9); Clear-Body $s; Set-Title $s "Chỉ công bố khi đủ bằng chứng trên cùng edge"
    Add-Pill $s "≥ 5 tài xế" 75 120 180 $green
    Add-Pill $s "car / bike độc lập" 285 120 210 0x4386F5
    Add-Pill $s "window 5 phút" 525 120 170 0x7667F5
    Add-Pill $s "grace 90 giây" 725 120 170 $moderate $dark
    Add-Text $s "FALLBACK KHI THIẾU DỮ LIỆU" 100 225 760 36 20 $dark $true 2 | Out-Null
    Add-Pill $s "Giữ trạng thái" 80 300 180 $unknown
    Add-Pill $s "6 phút: hạ 1 bậc" 300 300 190 $slow
    Add-Pill $s "Mỗi 3 phút: hạ tiếp" 530 300 210 $moderate $dark
    Add-Pill $s "FREE" 780 300 110 $free
    Add-Arrow $s 260 318 300 318 $gray; Add-Arrow $s 490 318 530 318 $gray; Add-Arrow $s 740 318 780 318 $gray
    Add-Text $s "Tile38 là nguồn snapshot chính thức; UI không tự tính fallback." 150 410 660 40 21 $dark $true 2 | Out-Null
    Add-PageLabel $s "PUBLISH & FALLBACK"

    # Slide 10: traffic map, preserve original screenshot.
    $s = $presentation.Slides.Item(10); Clear-Body $s; Set-Title $s "Bản đồ traffic tách riêng ô tô và xe máy"
    $s.Shapes.AddPicture($mapImage, 0, -1, 225, 105, 510, 315) | Out-Null
    Add-Pill $s "FREE" 95 130 110 $free
    Add-Pill $s "MODERATE" 95 185 110 $moderate $dark
    Add-Pill $s "SLOW" 95 240 110 $slow
    Add-Pill $s "CONGESTED" 85 295 130 $congested
    Add-Text $s "Chọn car hoặc bike`rTraffic theo directed edge" 755 170 155 120 17 $dark $true 2 | Out-Null
    Add-PageLabel $s "ỨNG DỤNG 1 · MAP"

    # Slide 11: ETA.
    $s = $presentation.Slides.Item(11); Clear-Body $s; Set-Title $s "Traffic snapshot giúp ETA phản ánh tốc độ thực tế"
    Add-Card $s "Traffic API" "Cung cấp current_speed và reference_speed theo traversal_key." 75 145 250 220 $green
    Add-Card $s "ETA consumer" "Có thể điều chỉnh thời gian di chuyển theo trạng thái đường." 355 145 250 220 0x4386F5
    Add-Card $s "Giải thích độ trễ" "Cho biết chuyến xe hoặc đơn hàng chậm do traffic ở đâu." 635 145 250 220 $moderate
    Add-Text $s "Repository hiện cung cấp dữ liệu; chưa khẳng định ETA đã tích hợp production." 120 410 720 42 19 $gray $true 2 | Out-Null
    Add-PageLabel $s "ỨNG DỤNG 2 · ETA"

    # Slide 12: routing.
    $s = $presentation.Slides.Item(12); Clear-Body $s; Set-Title $s "Routing có thể tránh edge đang tắc"
    Add-Pill $s "Traffic snapshot" 90 165 190 $green
    Add-Pill $s "Routing consumer" 385 165 190 0x4386F5
    Add-Pill $s "Tuyến phù hợp" 680 165 190 $moderate $dark
    Add-Arrow $s 280 183 385 183 $green; Add-Arrow $s 575 183 680 183 $green
    Add-Card $s "Ô tô" "Dùng traffic car_* và profile car." 175 285 260 130 0x4386F5
    Add-Card $s "Xe máy" "Dùng traffic bike_* và profile motorcycle." 525 285 260 130 $green
    Add-Text $s "Traffic system là data producer; routing nằm ngoài phạm vi triển khai hiện tại." 120 445 720 38 18 $gray $true 2 | Out-Null
    Add-PageLabel $s "ỨNG DỤNG 3 · ROUTING"

    # Slide 13: tools.
    $s = $presentation.Slides.Item(13); Clear-Body $s; Set-Title $s "Công cụ hỗ trợ vận hành, kiểm thử và demo"
    Add-Card $s "Manager UI" "Graph · traffic · map matching" 60 110 255 125 $green
    Add-Card $s "E2E debugger" "Theo dõi từng stage pipeline" 352 110 255 125 0x4386F5
    Add-Card $s "Simulator & replay" "GPS synthetic hoặc dữ liệu thật 1×" 644 110 255 125 0x7667F5
    Add-Card $s "Performance page" "Run control · FPS · API latency" 60 275 255 125 $moderate
    Add-Card $s "Prometheus" "Pipeline metrics" 352 275 255 125 $congested
    Add-Card $s "Grafana" "Dashboard vận hành" 644 275 255 125 $green
    Add-PageLabel $s "TOOLS & MONITORING"

    # Slide 14: deterministic demo.
    $s = $presentation.Slides.Item(14); Clear-Body $s; Set-Title $s "Demo theo dõi một GPS batch qua toàn pipeline"
    $labels = @("GPS input","Validation","Kafka raw","TripGate","Map match","Kafka matched","Congestion","Tile38","Map đổi màu")
    for ($i=0; $i -lt $labels.Count; $i++) {
        $row = [math]::Floor($i / 5)
        $col = $i % 5
        $x = 45 + $col * 180
        $y = 135 + $row * 155
        Add-Pill $s $labels[$i] $x $y 145 $(if($i -eq 8){$green}else{0x4386F5})
        if ($col -lt 4 -and $i -lt 8) { Add-Arrow $s ($x+145) ($y+18) ($x+175) ($y+18) $gray }
    }
    Add-Text $s "Fixture deterministic · ít nhất 5 tài xế · cùng edge · cùng vehicle type" 120 430 720 45 21 $dark $true 2 | Out-Null
    Add-PageLabel $s "KỊCH BẢN DEMO"

    # Slide 15: current results.
    $s = $presentation.Slides.Item(15); Clear-Body $s; Set-Title $s "Full pipeline đã chạy từ GPS đến giao diện"
    $items = @(
        "GPS → Kafka → UI",
        "Map matching theo car/bike",
        "TripGate lifecycle",
        "Event-time congestion",
        "Traffic car/bike độc lập",
        "Simulator · replay · monitoring"
    )
    for ($i=0; $i -lt $items.Count; $i++) {
        $x = 80 + ($i % 2) * 430
        $y = 115 + [math]::Floor($i / 2) * 105
        $circle = $s.Shapes.AddShape(9, $x, $y, 44, 44)
        $circle.Fill.ForeColor.RGB = $green; $circle.Line.Visible = 0
        $circle.TextFrame.TextRange.Text = "✓"; $circle.TextFrame.TextRange.Font.Name="Arial"; $circle.TextFrame.TextRange.Font.Size=24; $circle.TextFrame.TextRange.Font.Bold=-1; $circle.TextFrame.TextRange.Font.Color.RGB=$white; $circle.TextFrame.TextRange.ParagraphFormat.Alignment=2; $circle.TextFrame.VerticalAnchor=3
        Add-Text $s $items[$i] ($x+58) ($y+4) 340 40 20 $dark $true | Out-Null
    }
    Add-Text $s "Có bộ unit/integration-style tests; capacity production vẫn cần benchmark riêng." 120 440 720 42 19 $gray $true 2 | Out-Null
    Add-PageLabel $s "KẾT QUẢ HIỆN TẠI"

    # Slide 16: limitations.
    $s = $presentation.Slides.Item(16); Clear-Body $s; Set-Title $s "Phần còn lại: dữ liệu thật và vận hành production"
    Add-Card $s "Accuracy & coverage" "Cần GPS production, ground truth và đo coverage ngưỡng 5 tài xế." 55 110 270 145 $congested
    Add-Card $s "Capacity" "Chưa chứng minh full-pipeline throughput ở quy mô mục tiêu." 345 110 270 145 $moderate
    Add-Card $s "Reference speed" "Cần historical baseline theo edge và khung giờ." 635 110 270 145 0x4386F5
    Add-Card $s "Trip ambiguity" "Khó phân biệt dừng cá nhân và đèn đỏ nếu thiếu ONLINE." 55 290 270 145 0x7667F5
    Add-Card $s "Production readiness" "Chưa có auth, rate limit và traffic history." 345 290 270 145 $congested
    Add-Card $s "Bước tiếp theo" "Replay thực tế · benchmark · tích hợp ETA/routing." 635 290 270 145 $green
    Add-PageLabel $s "GIỚI HẠN & HƯỚNG PHÁT TRIỂN"

    # Slide 17: preserve thank-you image and add the central conclusion.
    $s = $presentation.Slides.Item(17)
    Add-Text $s "Từ GPS nhiễu đến traffic snapshot có hướng" 75 12 700 48 30 $white $true | Out-Null
    $box = $s.Shapes.AddShape(5, 115, 385, 730, 105)
    $box.Fill.ForeColor.RGB = $white; $box.Fill.Transparency = 0.08; $box.Line.Visible = 0
    $box.TextFrame.TextRange.Text = "Tách theo loại phương tiện · cập nhật theo event-time`rcung cấp dữ liệu cho bản đồ, ETA và routing nội bộ"
    $box.TextFrame.TextRange.Font.Name="Arial"; $box.TextFrame.TextRange.Font.Size=23; $box.TextFrame.TextRange.Font.Bold=-1; $box.TextFrame.TextRange.Font.Color.RGB=$dark; $box.TextFrame.TextRange.ParagraphFormat.Alignment=2; $box.TextFrame.VerticalAnchor=3

    # Normalize page numbers and save.
    foreach ($slide in $presentation.Slides) {
        foreach ($shape in $slide.Shapes) {
            if ($shape.Name -like "*Slide Number*") { $shape.TextFrame.TextRange.Text = [string]$slide.SlideIndex }
        }
    }

    $presentation.Save()
    $presentation.Close()
    Write-Output $outputFull
} finally {
    $app.Quit()
    [Runtime.InteropServices.Marshal]::ReleaseComObject($app) | Out-Null
}
