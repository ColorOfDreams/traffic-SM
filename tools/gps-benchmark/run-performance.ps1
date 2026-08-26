[CmdletBinding()]
param(
    [ValidateRange(1, 100000)]
    [int]$Drivers = 1000,

    [ValidateRange(5, 10000)]
    [int]$EventsPerDriver = 72,

    [ValidateRange(1, 1440)]
    [int]$DurationMinutes = 6,

    [string]$Rate = "12/m",

    [string]$RunId = "",

    [string]$InputFile = "",

    [ValidateRange(1, 60)]
    [int]$ResourceIntervalSeconds = 5,

    [ValidateRange(0, 600)]
    [int]$PostRunWaitSeconds = 185,

    [ValidateRange(30, 600)]
    [int]$BenchmarkGraceSeconds = 120
)

$ErrorActionPreference = "Stop"

$repositoryRoot = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot "..\.."))
if ([string]::IsNullOrWhiteSpace($RunId)) {
    $RunId = "gps-$Drivers-" + [DateTimeOffset]::UtcNow.ToString("yyyyMMdd-HHmmss")
}
if ($RunId -notmatch '^[A-Za-z0-9._-]+$') {
    throw "RunId may only contain letters, numbers, dot, underscore, and hyphen"
}

$allResultsPath = Join-Path $repositoryRoot "data\benchmark-results"
$runPath = Join-Path $allResultsPath $RunId
if ([string]::IsNullOrWhiteSpace($InputFile)) {
    $InputFile = Join-Path $repositoryRoot "data\gps-fake\fake_gps.csv"
}
$gpsInputPath = [System.IO.Path]::GetFullPath($InputFile)
if (-not (Test-Path -LiteralPath $gpsInputPath -PathType Leaf)) {
    throw "GPS input file does not exist: $gpsInputPath"
}
$collectorPath = Join-Path $PSScriptRoot "collect-cadvisor.ps1"
$cadvisorOutput = Join-Path $runPath "cadvisor.jsonl"
$cadvisorErrorOutput = Join-Path $runPath "cadvisor-errors.jsonl"
$runErrorPath = Join-Path $runPath "run-error.json"
$beforeMetricsPath = Join-Path $runPath "performance-before.json"
$afterMetricsPath = Join-Path $runPath "performance-after.json"
$vegetaResultName = "$RunId/vegeta.bin"
$vegetaResultContainerPath = "/results/$vegetaResultName"
$durationSeconds = $DurationMinutes * 60

New-Item -ItemType Directory -Force $runPath | Out-Null

function Save-PerformanceSnapshot {
    param([string]$Path)

    $snapshot = Invoke-RestMethod `
        "http://localhost:8080/metrics/performance" `
        -TimeoutSec 10
    $snapshot | ConvertTo-Json -Depth 10 | Set-Content -Encoding UTF8 $Path
}

Invoke-RestMethod "http://localhost:8080/health" -TimeoutSec 10 | Out-Null
Invoke-RestMethod `
    "http://localhost:8081/api/v1.3/docker/?num_stats=1" `
    -TimeoutSec 10 | Out-Null

$manifest = [ordered]@{
    run_id                    = $RunId
    started_at                = [DateTimeOffset]::UtcNow.ToString("o")
    drivers                   = $Drivers
    events_per_driver         = $EventsPerDriver
    expected_gps_points       = $Drivers * $EventsPerDriver
    duration_minutes          = $DurationMinutes
    rate                      = $Rate
    resource_interval_seconds = $ResourceIntervalSeconds
    post_run_wait_seconds      = $PostRunWaitSeconds
    benchmark_grace_seconds    = $BenchmarkGraceSeconds
    gps_input                  = $gpsInputPath
    raw_topic                 = "gps.raw.v2"
    matched_topic             = "gps.matched.v2"
    graph_version             = "vietnam-20260730-motorcycle-v1"
    congestion_window         = "5m"
}
$manifest | ConvertTo-Json -Depth 5 | Set-Content -Encoding UTF8 (Join-Path $runPath "manifest.json")

Save-PerformanceSnapshot $beforeMetricsPath

$collectorDurationSeconds = `
    $durationSeconds + $PostRunWaitSeconds + $ResourceIntervalSeconds
$collectorDeadline = [DateTimeOffset]::UtcNow.AddSeconds(
    $collectorDurationSeconds + 30
)
$collectorJob = Start-Job -ScriptBlock {
    param(
        $ScriptPath,
        $OutputPath,
        $ErrorOutputPath,
        $IntervalSeconds,
        $DurationSeconds
    )
    & $ScriptPath `
        -OutputPath $OutputPath `
        -ErrorOutputPath $ErrorOutputPath `
        -IntervalSeconds $IntervalSeconds `
        -DurationSeconds $DurationSeconds `
        -RequestTimeoutSeconds 10
} -ArgumentList @(
        $collectorPath,
        $cadvisorOutput,
        $cadvisorErrorOutput,
        $ResourceIntervalSeconds,
        $collectorDurationSeconds
)

$benchmarkSucceeded = $false
$benchmarkJob = $null
try {
    Start-Sleep -Seconds 1
    $dockerArguments = @(
        "run", "--rm",
        "--network", "traffic-system_traffic-network",
        "-v", "${gpsInputPath}:/data/input.csv:ro",
        "-v", "${allResultsPath}:/results",
        "-e", "GPS_INPUT=/data/input.csv",
        "-e", "MAX_DRIVERS=$Drivers",
        "-e", "EVENTS_PER_DRIVER=$EventsPerDriver",
        "-e", "RATE=$Rate",
        "-e", "DURATION=${DurationMinutes}m",
        "-e", "RUN_ID=$RunId",
        "-e", "RESULT_FILE=$vegetaResultContainerPath",
        "--entrypoint", "run-gps-benchmark",
        "traffic-simulator-service:dev"
    )
    $benchmarkJob = Start-Job -ScriptBlock {
        param([string[]]$Arguments)
        & docker @Arguments
        if ($LASTEXITCODE -ne 0) {
            throw "benchmark container exited with code $LASTEXITCODE"
        }
    } -ArgumentList (,$dockerArguments)

    $benchmarkDeadline = [DateTimeOffset]::UtcNow.AddSeconds(
        $durationSeconds + $BenchmarkGraceSeconds
    )
    while ($benchmarkJob.State -eq "Running") {
        Receive-Job $benchmarkJob -ErrorAction Continue
        $remaining = $benchmarkDeadline - [DateTimeOffset]::UtcNow
        if ($remaining.TotalSeconds -le 0) {
            Stop-Job $benchmarkJob
            throw "benchmark exceeded its ${durationSeconds}s duration plus ${BenchmarkGraceSeconds}s grace period"
        }
        Wait-Job `
            $benchmarkJob `
            -Timeout ([int][Math]::Min(5, [Math]::Ceiling($remaining.TotalSeconds))) |
            Out-Null
    }
    Receive-Job $benchmarkJob -ErrorAction Continue
    if ($benchmarkJob.State -eq "Failed") {
        $benchmarkFailure = $benchmarkJob.ChildJobs[0].JobStateInfo.Reason
        throw "benchmark job failed: $benchmarkFailure"
    }
    Remove-Job $benchmarkJob -Force
    $benchmarkJob = $null
    if ($PostRunWaitSeconds -gt 0) {
        Write-Host "Waiting ${PostRunWaitSeconds}s for the final congestion window to flush..."
        Start-Sleep -Seconds $PostRunWaitSeconds
    }
    $benchmarkSucceeded = $true
}
catch {
    $runError = [ordered]@{
        failed_at = [DateTimeOffset]::UtcNow.ToString("o")
        error     = $_.Exception.Message
    }
    $runError | ConvertTo-Json | Set-Content -Encoding UTF8 $runErrorPath
    throw
}
finally {
    if ($null -ne $benchmarkJob) {
        if ($benchmarkJob.State -eq "Running") {
            Stop-Job $benchmarkJob
        }
        Receive-Job $benchmarkJob -ErrorAction Continue
        Remove-Job $benchmarkJob -Force
    }
    if ($benchmarkSucceeded) {
        $collectorRemaining = $collectorDeadline - [DateTimeOffset]::UtcNow
        if ($collectorJob.State -eq "Running" -and $collectorRemaining.TotalSeconds -gt 0) {
            Wait-Job `
                $collectorJob `
                -Timeout ([int][Math]::Ceiling($collectorRemaining.TotalSeconds)) |
                Out-Null
        }
        if ($collectorJob.State -eq "Running") {
            Write-Warning "cAdvisor collector exceeded its deadline and was stopped"
            Stop-Job $collectorJob
        }
    }
    elseif ($collectorJob.State -eq "Running") {
        Stop-Job $collectorJob
    }
    Receive-Job $collectorJob -ErrorAction Continue
    Remove-Job $collectorJob -Force
    try {
        Save-PerformanceSnapshot $afterMetricsPath
    }
    catch {
        $_.Exception.Message | Set-Content `
            -Encoding UTF8 `
            (Join-Path $runPath "performance-after-error.txt")
        Write-Warning "could not save final performance snapshot: $($_.Exception.Message)"
    }
}

$reportMount = "${allResultsPath}:/results:ro"
$vegetaJSON = & docker run --rm `
    -v $reportMount `
    --entrypoint vegeta `
    traffic-simulator-service:dev `
    report -type=json $vegetaResultContainerPath
if ($LASTEXITCODE -ne 0) {
    throw "could not generate Vegeta JSON report"
}
$vegetaJSON | Set-Content -Encoding UTF8 (Join-Path $runPath "vegeta.json")

$vegetaText = & docker run --rm `
    -v $reportMount `
    --entrypoint vegeta `
    traffic-simulator-service:dev `
    report $vegetaResultContainerPath
if ($LASTEXITCODE -ne 0) {
    throw "could not generate Vegeta text report"
}
$vegetaText | Set-Content -Encoding UTF8 (Join-Path $runPath "vegeta.txt")
$vegetaText | Write-Host

Write-Host "Performance run completed: $runPath"
