[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [string]$OutputPath,

    [ValidateRange(1, 3600)]
    [int]$IntervalSeconds = 5,

    [ValidateRange(1, 86400)]
    [int]$DurationSeconds = 360,

    [string]$CadvisorUrl = "http://localhost:8081",

    [ValidateRange(1, 60)]
    [int]$RequestTimeoutSeconds = 10,

    [string]$ErrorOutputPath = ""
)

$ErrorActionPreference = "Stop"

$serviceNames = @(
    "location-service",
    "graphhopper-1",
    "graphhopper-2",
    "kafka",
    "tile38"
)

$resolvedOutput = [System.IO.Path]::GetFullPath($OutputPath)
$outputDirectory = [System.IO.Path]::GetDirectoryName($resolvedOutput)
if (-not [string]::IsNullOrWhiteSpace($outputDirectory)) {
    New-Item -ItemType Directory -Force $outputDirectory | Out-Null
}
[System.IO.File]::WriteAllText($resolvedOutput, "")

$resolvedErrorOutput = ""
if (-not [string]::IsNullOrWhiteSpace($ErrorOutputPath)) {
    $resolvedErrorOutput = [System.IO.Path]::GetFullPath($ErrorOutputPath)
    $errorOutputDirectory = [System.IO.Path]::GetDirectoryName($resolvedErrorOutput)
    if (-not [string]::IsNullOrWhiteSpace($errorOutputDirectory)) {
        New-Item -ItemType Directory -Force $errorOutputDirectory | Out-Null
    }
    [System.IO.File]::WriteAllText($resolvedErrorOutput, "")
}

function Get-DiskBytes {
    param(
        [object[]]$Devices,
        [string]$Operation
    )

    [uint64]$total = 0
    foreach ($device in @($Devices)) {
        if ($null -eq $device.stats) {
            continue
        }
        $property = $device.stats.PSObject.Properties[$Operation]
        if ($null -ne $property) {
            $total += [uint64]$property.Value
        }
    }
    return $total
}

$startedAt = [DateTimeOffset]::UtcNow
$deadline = $startedAt.AddSeconds($DurationSeconds)
$sampleIndex = 0

do {
    $requestStartedAt = [DateTimeOffset]::UtcNow
    try {
        $containers = Invoke-RestMethod `
            "$CadvisorUrl/api/v1.3/docker/?num_stats=1" `
            -TimeoutSec $RequestTimeoutSeconds
    }
    catch {
        $errorRecord = [ordered]@{
            sample_index = $sampleIndex
            collected_at = $requestStartedAt.ToString("o")
            error        = $_.Exception.Message
        }
        if (-not [string]::IsNullOrWhiteSpace($resolvedErrorOutput)) {
            $errorLine = $errorRecord | ConvertTo-Json -Compress
            [System.IO.File]::AppendAllText(
                $resolvedErrorOutput,
                $errorLine + [Environment]::NewLine
            )
        }
        Write-Warning "cAdvisor sample $sampleIndex failed: $($_.Exception.Message)"
        $containers = $null
    }

    foreach ($property in @($containers.PSObject.Properties)) {
        $container = $property.Value
        $service = [string]$container.spec.labels.'com.docker.compose.service'
        if ($serviceNames -notcontains $service -or $container.stats.Count -eq 0) {
            continue
        }

        $stat = $container.stats[-1]
        $sample = [ordered]@{
            sample_index             = $sampleIndex
            collected_at             = $requestStartedAt.ToString("o")
            cadvisor_timestamp       = [string]$stat.timestamp
            service                  = $service
            container_name           = [string]$container.aliases[0]
            health                   = [string]$stat.health.status
            cpu_total_nanoseconds    = [uint64]$stat.cpu.usage.total
            cpu_user_nanoseconds     = [uint64]$stat.cpu.usage.user
            cpu_system_nanoseconds   = [uint64]$stat.cpu.usage.system
            memory_usage_bytes       = [uint64]$stat.memory.usage
            memory_working_set_bytes = [uint64]$stat.memory.working_set
            memory_rss_bytes         = [uint64]$stat.memory.rss
            network_rx_bytes         = [uint64]$stat.network.rx_bytes
            network_tx_bytes         = [uint64]$stat.network.tx_bytes
            disk_read_bytes          = Get-DiskBytes $stat.diskio.io_service_bytes "Read"
            disk_write_bytes         = Get-DiskBytes $stat.diskio.io_service_bytes "Write"
        }

        $line = $sample | ConvertTo-Json -Compress
        [System.IO.File]::AppendAllText($resolvedOutput, $line + [Environment]::NewLine)
    }

    $sampleIndex++
    $remaining = $deadline - [DateTimeOffset]::UtcNow
    if ($remaining.TotalSeconds -le 0) {
        break
    }
    Start-Sleep -Milliseconds ([int]([Math]::Min($IntervalSeconds, $remaining.TotalSeconds) * 1000))
} while ([DateTimeOffset]::UtcNow -lt $deadline)

Write-Host "cAdvisor collection completed: samples=$sampleIndex output=$resolvedOutput"
