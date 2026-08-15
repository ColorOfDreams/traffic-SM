[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [string]$CsvPath,

    [ValidateRange(1, 100)]
    [int]$DriverCount = 3,

    [long]$ExpectedTraversalKey = 0,

    [ValidateRange(30, 600)]
    [int]$TimeoutSeconds = 220,

    [string]$RunId = "",

    [string]$RawTopic = "gps.raw.v2",

    [string]$MatchedTopic = "gps.matched.v2",

    [string]$Tile38Collection = "hanoi_graph_edges_vietnam_20260730_motorcycle_v1",

    [string]$GraphVersion = "vietnam-20260730-motorcycle-v1"
)

$ErrorActionPreference = "Stop"
$repositoryRoot = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot ".."))

if ([string]::IsNullOrWhiteSpace($RunId)) {
    $RunId = "e2e-" + [DateTimeOffset]::UtcNow.ToString("yyyyMMdd-HHmmss")
}
if ($RunId -notmatch '^[A-Za-z0-9._-]+$') {
    throw "RunId may only contain letters, numbers, dot, underscore, and hyphen"
}

if (![System.IO.Path]::IsPathRooted($CsvPath)) {
    $CsvPath = Join-Path $repositoryRoot $CsvPath
}
$CsvPath = [System.IO.Path]::GetFullPath($CsvPath)
if (!(Test-Path -LiteralPath $CsvPath -PathType Leaf)) {
    throw "CSV file does not exist: $CsvPath"
}

function Write-Stage {
    param([string]$Name)
    Write-Host ""
    Write-Host "[$Name]" -ForegroundColor Cyan
}

function Get-KafkaOffsets {
    param([string]$Topic)

    $output = & docker compose exec -T kafka `
        /opt/kafka/bin/kafka-get-offsets.sh `
        --bootstrap-server kafka:29092 `
        --topic $Topic 2>&1
    if ($LASTEXITCODE -ne 0) {
        throw "Could not read Kafka offsets for ${Topic}: $($output -join [Environment]::NewLine)"
    }

    $offsets = @{}
    foreach ($line in $output) {
        if ([string]$line -match '^[^:]+:(\d+):(\d+)$') {
            $offsets[[int]$Matches[1]] = [long]$Matches[2]
        }
    }
    if ($offsets.Count -eq 0) {
        throw "Kafka returned no partition offsets for topic $Topic"
    }
    return $offsets
}

function Read-KafkaRange {
    param(
        [string]$Topic,
        [hashtable]$StartOffsets,
        [hashtable]$DriverLookup
    )

    $endOffsets = Get-KafkaOffsets $Topic
    $records = @()
    foreach ($partition in ($endOffsets.Keys | Sort-Object)) {
        $startOffset = 0L
        if ($StartOffsets.ContainsKey($partition)) {
            $startOffset = [long]$StartOffsets[$partition]
        }
        $messageCount = [long]$endOffsets[$partition] - $startOffset
        if ($messageCount -le 0) {
            continue
        }

        $previousErrorActionPreference = $ErrorActionPreference
        $ErrorActionPreference = "Continue"
        try {
            $output = & docker compose exec -T kafka `
                /opt/kafka/bin/kafka-console-consumer.sh `
                --bootstrap-server kafka:29092 `
                --topic $Topic `
                --partition $partition `
                --offset $startOffset `
                --max-messages $messageCount 2>&1
            $consumerExitCode = $LASTEXITCODE
        }
        finally {
            $ErrorActionPreference = $previousErrorActionPreference
        }
        if ($consumerExitCode -ne 0) {
            throw "Could not consume $Topic partition $partition"
        }

        foreach ($line in $output) {
            try {
                $record = [string]$line | ConvertFrom-Json
                if ($null -ne $record.driver_id -and $DriverLookup.ContainsKey([string]$record.driver_id)) {
                    $records += $record
                }
            }
            catch {
            }
        }
    }
    return @($records)
}

function Get-Tile38Object {
    param([string]$ObjectId)

    $output = & docker compose exec -T tile38 tile38-cli --raw `
        GET $Tile38Collection $ObjectId WITHFIELDS 2>&1
    if ($LASTEXITCODE -ne 0) {
        return $null
    }
    $jsonLine = $output | Where-Object { [string]$_ -match '^\{' } | Select-Object -Last 1
    if ($null -eq $jsonLine) {
        return $null
    }
    try {
        return ([string]$jsonLine | ConvertFrom-Json)
    }
    catch {
        return $null
    }
}

function Get-EdgeObjectId {
    param([long]$TraversalKey)

    $direction = if ($TraversalKey % 2 -eq 0) { "f" } else { "r" }
    $edgeId = [long][Math]::Floor($TraversalKey / 2)
    return "${GraphVersion}_e${edgeId}_${direction}"
}

Push-Location $repositoryRoot
$temporaryCsvPath = Join-Path ([System.IO.Path]::GetTempPath()) "${RunId}.csv"
try {
    Write-Stage "INPUT"
    $sourceRows = @(Import-Csv -LiteralPath $CsvPath)
    if ($sourceRows.Count -eq 0) {
        throw "CSV has no data rows"
    }
    if ($sourceRows[0].PSObject.Properties.Name -notcontains "driver_id") {
        throw "CSV must contain driver_id"
    }

    $expandedRows = @()
    $driverLookup = @{}
    for ($driverIndex = 1; $driverIndex -le $DriverCount; $driverIndex++) {
        $driverId = "${RunId}-d$($driverIndex.ToString('D2'))"
        $driverLookup[$driverId] = $true
        foreach ($sourceRow in $sourceRows) {
            $copy = [ordered]@{}
            foreach ($property in $sourceRow.PSObject.Properties) {
                $copy[$property.Name] = $property.Value
            }
            $copy["driver_id"] = $driverId
            $expandedRows += [PSCustomObject]$copy
        }
    }

    $csvLines = $expandedRows | ConvertTo-Csv -NoTypeInformation
    [System.IO.File]::WriteAllLines(
        $temporaryCsvPath,
        [string[]]$csvLines,
        (New-Object System.Text.UTF8Encoding($false))
    )
    Write-Host "run_id=$RunId"
    Write-Host "source_rows=$($sourceRows.Count) drivers=$DriverCount uploaded_rows=$($expandedRows.Count)"

    Invoke-RestMethod "http://localhost:8080/health" -TimeoutSec 10 | Out-Null
    $rawOffsetsBefore = Get-KafkaOffsets $RawTopic
    $matchedOffsetsBefore = Get-KafkaOffsets $MatchedTopic
    $runStartedAtMs = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds()

    Write-Stage "API"
    $apiResponse = Invoke-RestMethod `
        -Uri "http://localhost:8080/locations" `
        -Method Post `
        -ContentType "text/csv" `
        -InFile $temporaryCsvPath `
        -TimeoutSec 30
    $apiResponse | Format-List received, published, rejected, publish_failed
    if ($apiResponse.publish_failed -ne 0 -or $apiResponse.rejected -ne 0) {
        throw "API did not accept and publish every row"
    }

    Write-Stage "KAFKA RAW"
    $rawRecords = @(Read-KafkaRange $RawTopic $rawOffsetsBefore $driverLookup)
    Write-Host "topic=$RawTopic messages=$($rawRecords.Count) expected=$($expandedRows.Count)"
    if ($rawRecords.Count -ne $expandedRows.Count) {
        throw "Kafka raw message count does not match the API input"
    }

    Write-Stage "KAFKA MATCHED"
    $deadline = [DateTimeOffset]::UtcNow.AddSeconds($TimeoutSeconds)
    $matchedRecords = @()
    do {
        $matchedRecords = @(Read-KafkaRange $MatchedTopic $matchedOffsetsBefore $driverLookup)
        Write-Host "`rmatched=$($matchedRecords.Count)/$($expandedRows.Count)" -NoNewline
        if ($matchedRecords.Count -ge $expandedRows.Count) {
            break
        }
        Start-Sleep -Seconds 2
    } while ([DateTimeOffset]::UtcNow -lt $deadline)
    Write-Host ""
    if ($matchedRecords.Count -lt $expandedRows.Count) {
        throw "Timed out waiting for matched messages"
    }

    Write-Stage "MAP MATCHING"
    $driverSummary = foreach ($driverId in ($driverLookup.Keys | Sort-Object)) {
        $driverRecords = @($matchedRecords | Where-Object { $_.driver_id -eq $driverId })
        $stationaryRecords = @($driverRecords | Where-Object { [double]$_.speed_mps -eq 0 })
        $keys = @($stationaryRecords | Where-Object { $null -ne $_.traversal_key } |
            Group-Object traversal_key | Sort-Object Count -Descending)
        [PSCustomObject]@{
            driver              = $driverId
            matched_messages    = $driverRecords.Count
            stationary_messages = $stationaryRecords.Count
            stationary_keys     = (($keys | ForEach-Object { "$($_.Name):$($_.Count)" }) -join ",")
        }
    }
    $driverSummary | Format-Table -AutoSize

    $allStationary = @($matchedRecords | Where-Object { [double]$_.speed_mps -eq 0 })
    $stationaryKeyGroups = @($allStationary |
        Where-Object { $null -ne $_.traversal_key } |
        Group-Object traversal_key |
        Sort-Object Count -Descending)
    if ($ExpectedTraversalKey -eq 0) {
        if ($stationaryKeyGroups.Count -eq 0) {
            throw "Could not infer a traversal key from stationary observations"
        }
        $ExpectedTraversalKey = [long]$stationaryKeyGroups[0].Name
        Write-Host "inferred_traversal_key=$ExpectedTraversalKey"
    }
    $unexpectedStationary = @($allStationary | Where-Object {
        $null -eq $_.traversal_key -or [long]$_.traversal_key -ne $ExpectedTraversalKey
    })
    Write-Host "stationary_points=$($allStationary.Count) expected_traversal=$ExpectedTraversalKey unexpected=$($unexpectedStationary.Count)"
    if ($unexpectedStationary.Count -gt 0) {
        throw "One or more stationary observations used an unexpected traversal key"
    }

    Write-Stage "TILE38"
    $objectId = Get-EdgeObjectId $ExpectedTraversalKey
    Write-Host "waiting_for=$objectId congestion_window=3m timeout=${TimeoutSeconds}s"
    $tileResult = $null
    do {
        $candidate = Get-Tile38Object $objectId
        if ($null -ne $candidate -and $candidate.ok -eq $true -and
            $null -ne $candidate.fields.updated_at -and
            [long]$candidate.fields.updated_at -ge $runStartedAtMs -and
            [int]$candidate.fields.driver_count -ge $DriverCount) {
            $tileResult = $candidate
            break
        }
        Start-Sleep -Seconds 5
    } while ([DateTimeOffset]::UtcNow -lt $deadline)

    if ($null -eq $tileResult) {
        throw "Timed out waiting for Tile38 congestion update"
    }
    [PSCustomObject]@{
        object_id       = $objectId
        name            = $tileResult.fields.name
        osm_way_id      = $tileResult.fields.osm_way_id
        traversal_key   = $tileResult.fields.traversal_key
        traffic_status  = $tileResult.fields.traffic_status
        current_speed   = $tileResult.fields.current_speed
        reference_speed = $tileResult.fields.reference_speed
        ratio           = $tileResult.fields.ratio
        score           = $tileResult.fields.score
        driver_count    = $tileResult.fields.driver_count
        updated_at      = $tileResult.fields.updated_at
    } | Format-List

    Write-Stage "RESULT"
    Write-Host "PASS: GPS reached API, both Kafka topics, map matching, congestion, and Tile38." -ForegroundColor Green
    Write-Host "Kafka UI: http://localhost:8082"
}
finally {
    Pop-Location
    if (Test-Path -LiteralPath $temporaryCsvPath) {
        Remove-Item -LiteralPath $temporaryCsvPath -Force
    }
}
