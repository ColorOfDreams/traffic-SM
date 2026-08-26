$ErrorActionPreference = "Stop"

$outDir = Join-Path (Resolve-Path ".").Path "data\kichban"
$header = "driver_id,t_timestamp,lat,lng,bearing,bearing_acc,horizontal_acc,speed,speed_acc,time_delta,vertical_acc,status,vehicle_type,time,timestamp,altitude,side,delta_time,distance"
$baseEpoch = 1787245200
$baseDate = Get-Date "2026-08-21T00:00:00"

$points = @(
  @{sec=0;   lat=21.001486; lng=105.818074; bearing=52.6; distance=0},
  @{sec=5;   lat=21.001957; lng=105.818734; bearing=51.8; distance=86},
  @{sec=10;  lat=21.001985; lng=105.818772; bearing=51.5; distance=5},
  @{sec=15;  lat=21.002013; lng=105.818810; bearing=51.5; distance=5},
  @{sec=20;  lat=21.002041; lng=105.818848; bearing=51.5; distance=5},
  @{sec=25;  lat=21.002069; lng=105.818886; bearing=51.5; distance=5},
  @{sec=30;  lat=21.002097; lng=105.818924; bearing=51.5; distance=5},
  @{sec=35;  lat=21.002153; lng=105.819000; bearing=51.5; distance=10}
)

function Format-TraceTimestamp([int]$sec) {
  $minute = [Math]::Floor($sec / 60)
  $second = $sec % 60
  return "{0:00}:{1:00}.0" -f $minute, $second
}

function Format-WallTime([int]$sec) {
  return $baseDate.AddSeconds($sec).ToString("M/d/yyyy H:mm", [Globalization.CultureInfo]::InvariantCulture)
}

function Write-Fixture([string]$name, [scriptblock]$SpeedForPoint) {
  $rows = New-Object System.Collections.Generic.List[string]
  $rows.Add($header)
  for ($driver = 1; $driver -le 20; $driver++) {
    $driverID = "{0}-{1:00}" -f $name.Replace(".csv", ""), $driver
    foreach ($point in $points) {
      $speed = & $SpeedForPoint $point
      $timestamp = $baseEpoch + [int]$point.sec
      $line = "{0},{1},{2:F7},{3:F7},{4},5,5,{5},0.5,{6},3,IN TRIP,bike,{7},{8},10,,{9},{10}" -f `
        $driverID,
        (Format-TraceTimestamp ([int]$point.sec)),
        [double]$point.lat,
        [double]$point.lng,
        $point.bearing,
        $speed,
        $point.sec,
        (Format-WallTime ([int]$point.sec)),
        $timestamp,
        $point.sec,
        $point.distance
      $rows.Add($line)
    }
  }
  $path = Join-Path $outDir $name
  [IO.File]::WriteAllLines($path, $rows, [Text.UTF8Encoding]::new($false))
}

Write-Fixture "06_congestion_primary_20_driver_congested.csv" { param($point) "0.6" }
Write-Fixture "07_congestion_primary_20_driver_free.csv" { param($point) "11.5" }
Write-Fixture "08_congestion_primary_20_driver_transition.csv" {
  param($point)
  if ([int]$point.sec -lt 20) { "11.5" } else { "0.6" }
}

Write-Host "Generated congestion fixtures in $outDir"
