param(
    [string]$InputPath = "docs/GSM_no_UTEHY_updated.pptx",
    [string]$OutputPath = "docs/GSM_no_UTEHY_updated_congestion_formula.pptx"
)

$ErrorActionPreference = "Stop"

$inputFull = (Resolve-Path $InputPath).Path
$outputDir = (Resolve-Path (Split-Path $OutputPath -Parent)).Path
$outputFull = Join-Path $outputDir (Split-Path $OutputPath -Leaf)

$green = 0x55A630
$yellow = 0x28C9FF
$orange = 0x1C91F2
$red = 0x3B30D9
$dark = 0x39291D
$gray = 0x674F47
$slate = 0xA8A29E
$white = 0xFFFFFF
$border = 0xDDD7D3

function Add-Text($slide, [string]$text, [float]$x, [float]$y, [float]$w, [float]$h, [float]$size = 18, [int]$color = 0x39291D, [bool]$bold = $false, [int]$align = 1) {
    $shape = $slide.Shapes.AddTextbox(1, $x, $y, $w, $h)
    $shape.TextFrame.TextRange.Text = $text
    $shape.TextFrame.TextRange.Font.Name = "Arial"
    $shape.TextFrame.TextRange.Font.Size = $size
    $shape.TextFrame.TextRange.Font.Color.RGB = $color
    $shape.TextFrame.TextRange.Font.Bold = [int]$bold * -1
    $shape.TextFrame.TextRange.ParagraphFormat.Alignment = $align
    $shape.TextFrame.WordWrap = -1
    $shape.TextFrame.AutoSize = 0
    $shape.TextFrame.MarginLeft = 6
    $shape.TextFrame.MarginRight = 6
    $shape.TextFrame.MarginTop = 3
    $shape.TextFrame.MarginBottom = 3
    return $shape
}

function Add-Card($slide, [string]$heading, [string]$body, [float]$x, [float]$y, [float]$w, [float]$h, [int]$accent = 0x55A630, [float]$bodySize = 14) {
    $card = $slide.Shapes.AddShape(5, $x, $y, $w, $h)
    $card.Fill.ForeColor.RGB = $white
    $card.Line.ForeColor.RGB = $border
    $card.Line.Weight = 1.1
    $bar = $slide.Shapes.AddShape(1, $x, $y, 7, $h)
    $bar.Fill.ForeColor.RGB = $accent
    $bar.Line.Visible = 0
    Add-Text $slide $heading ($x + 15) ($y + 8) ($w - 25) 28 15 $dark $true | Out-Null
    Add-Text $slide $body ($x + 15) ($y + 38) ($w - 25) ($h - 44) $bodySize $gray $false | Out-Null
}

function Add-Pill($slide, [string]$text, [float]$x, [float]$y, [float]$w, [int]$fill, [int]$textColor = 0xFFFFFF) {
    $pill = $slide.Shapes.AddShape(5, $x, $y, $w, 32)
    $pill.Fill.ForeColor.RGB = $fill
    $pill.Line.Visible = 0
    $pill.TextFrame.TextRange.Text = $text
    $pill.TextFrame.TextRange.Font.Name = "Arial"
    $pill.TextFrame.TextRange.Font.Size = 13
    $pill.TextFrame.TextRange.Font.Bold = -1
    $pill.TextFrame.TextRange.Font.Color.RGB = $textColor
    $pill.TextFrame.TextRange.ParagraphFormat.Alignment = 2
    $pill.TextFrame.VerticalAnchor = 3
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
        $titleShape = Add-Text $slide $title 65 6 735 54 24 $white $true
    } else {
        $titleShape.TextFrame.TextRange.Text = $title
        $titleShape.TextFrame.TextRange.Font.Name = "Arial"
        $titleShape.TextFrame.TextRange.Font.Size = 24
        $titleShape.TextFrame.TextRange.Font.Bold = -1
        $titleShape.TextFrame.TextRange.Font.Color.RGB = $white
    }
}

function Clear-Body($slide) {
    for ($i = $slide.Shapes.Count; $i -ge 1; $i--) {
        $shape = $slide.Shapes.Item($i)
        $isTitle = $shape.HasTextFrame -eq -1 -and $shape.Top -lt 70 -and $shape.Name -notlike "*Slide Number*"
        $isNumber = $shape.Name -like "*Slide Number*"
        if (-not $isTitle -and -not $isNumber) {
            $shape.Delete()
        }
    }
}

function Add-PageLabel($slide, [string]$section) {
    Add-Text $slide $section 700 505 170 22 11 $gray $true 3 | Out-Null
}

$presentation = $null
$app = New-Object -ComObject PowerPoint.Application
try {
    $presentation = $app.Presentations.Open($inputFull, $false, $false, $false)
    if ($presentation.Slides.Count -lt 9) {
        throw "Deck must have at least 9 slides."
    }

    $s = $presentation.Slides.Item(8)
    Clear-Body $s
    Set-Title $s "Công thức congestion mới: 1 driver = 1 phiếu"
    Add-Card $s "Tham số theo class" "motorway 80 · 4×75s · n_min 15`rtrunk 60 · 4×75s · n_min 15`rprimary 50 · 4×75s · n_min 15`rsecondary 40 · 2×150s · n_min 8`rtertiary 35 · 1×300s · n_min 5`r*_link = 0.5×ref cha · n_min 5" 55 105 310 255 $green 12.5
    Add-Card $s "0–3. Từ ping đến block" "0. Nhận ping nếu driver ACTIVE, 0 < v ≤ 1.3×ref và timestamp trong window 5 phút.`r1. ratio_ping = min(v / ref(class), 1).`r2. Gom theo driver_id: ratio_xe = mean(ratio_ping). Gán xe vào block theo timestamp trung vị.`r3. ratio_khối = mean(ratio_xe); n_khối = số xe. Bỏ block rỗng." 395 105 490 255 0x4386F5 13
    Add-Card $s "Vì sao sửa?" "Một cá nhân không được quyết định trạng thái tập thể. Nếu không đủ driver thì hệ thống nói 'chưa biết', không tự tô FREE." 55 385 405 78 $orange 14
    Add-Card $s "State cần giữ" "Trong window: map[driver_id] → sum_ratio, count_ping, timestamp trung tâm.`rQua window: chỉ giữ ratio_trước của từng segment." 495 385 390 78 $slate 13
    Add-PageLabel $s "CONGESTION · WINDOW 5 PHÚT"

    $s = $presentation.Slides.Item(9)
    Clear-Body $s
    Set-Title $s "Tính trạng thái hiện tại và xử lý khi thiếu dữ liệu"
    Add-Card $s "4. Phát hiện điểm gãy" "Tìm k lớn nhất với |ratio[k] − ratio[k−1]| > 0.25 và n[k] ≥ 3.`rCó điểm gãy: ratio_window = mean(k..cuối), transition = true.`rKhông có: ratio_window = mean(tất cả block)." 55 105 405 142 $orange 12.8
    Add-Card $s "5. Làm mượt bất đối xứng" "Nếu tắc dần: α = 0.7, tin nhanh.`rNếu thông ra: α = 0.3, đợi xác nhận.`rratio_cuối = α×ratio_window + (1−α)×ratio_trước." 495 105 390 142 $green 13
    Add-Card $s "6. Xuất kết quả" "Nếu tổng xe < n_min(class): trả UNKNOWN/xám, không cập nhật ratio_trước.`rCI = 1 − ratio_cuối.`rCI < 0.3 FREE · < 0.5 MODERATE · < 0.8 SLOW · còn lại CONGESTED.`rconfidence = low nếu n < 2×n_min hoặc transition = true." 55 270 505 155 0x4386F5 12.7
    Add-Card $s "Fallback demo" "Mất dữ liệu ≤ 5 phút: có thể giữ snapshot gần nhất nhưng phải ghi rõ thiếu dữ liệu.`rSau 5 phút không có dữ liệu: UNKNOWN / no data.`rKhông còn fallback hạ bậc dần về FREE." 595 270 290 155 $red 12.7
    Add-Pill $s "UNKNOWN = xám / chưa đủ dữ liệu" 80 455 250 $slate
    Add-Pill $s "FREE không được xuất hiện khi 0 driver" 355 455 270 $green
    Add-Pill $s "Ngưỡng 0.25, α, ref đưa vào config" 650 455 235 $orange
    Add-PageLabel $s "PUBLISH & FALLBACK"

    $presentation.SaveAs($outputFull)
    $presentation.Close()
    $presentation = $null
    Write-Host "Updated deck: $outputFull"
} finally {
    if ($presentation) {
        try { $presentation.Close() } catch {}
    }
    $app.Quit()
}
