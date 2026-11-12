$ErrorActionPreference = "Stop"
$src = "D:\work\bigdata_btl\traffic-SM\docs\_build\report_raw.docx"
$dst = "D:\work\bigdata_btl\traffic-SM\docs\_build\report_final.docx"
$pdf = "D:\work\bigdata_btl\traffic-SM\docs\_build\report_final.pdf"
$word = New-Object -ComObject Word.Application
$word.Visible = $false
$word.DisplayAlerts = 0
try {
    $doc = $word.Documents.Open($src)
    $doc.Repaginate()
    foreach ($i in 1..2) {
        $doc.Fields.Update() | Out-Null
        foreach ($t in $doc.TablesOfContents) { $t.Update() }
        foreach ($t in $doc.TablesOfFigures) { $t.Update() }
        $doc.Repaginate()
    }
    $doc.SaveAs2($dst, 16)
    $doc.ExportAsFixedFormat($pdf, 17)
    Write-Output ("pages: " + $doc.ComputeStatistics(2))
    $doc.Close($false)
} finally {
    $word.Quit()
}
