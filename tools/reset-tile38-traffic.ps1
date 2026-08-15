param(
    [string]$Tile38Host = "localhost",
    [int]$Tile38Port = 9851,
    [string[]]$Collections = @(
        "hanoi_graph_edges_vietnam_20260730_motorcycle_v1",
        "hochiminh_graph_edges_vietnam_20260730_motorcycle_v1"
    ),
    [int]$ScanLimit = 1000,
    [switch]$Execute
)

$ErrorActionPreference = "Stop"

function Read-LineBytes {
    param([System.IO.Stream]$Stream)

    $bytes = [System.Collections.Generic.List[byte]]::new()
    while ($true) {
        $value = $Stream.ReadByte()
        if ($value -lt 0) {
            throw "Tile38 closed the connection"
        }
        if ($value -eq 13) {
            if ($Stream.ReadByte() -ne 10) {
                throw "Invalid Tile38 line terminator"
            }
            return [Text.Encoding]::UTF8.GetString($bytes.ToArray())
        }
        $bytes.Add([byte]$value)
    }
}

function Read-ExactBytes {
    param(
        [System.IO.Stream]$Stream,
        [int]$Length
    )

    $buffer = [byte[]]::new($Length)
    $offset = 0
    while ($offset -lt $Length) {
        $read = $Stream.Read($buffer, $offset, $Length - $offset)
        if ($read -le 0) {
            throw "Tile38 closed the connection"
        }
        $offset += $read
    }
    return $buffer
}

function Read-Response {
    param([System.IO.Stream]$Stream)

    $prefix = $Stream.ReadByte()
    if ($prefix -lt 0) {
        throw "Tile38 closed the connection"
    }

    switch ([char]$prefix) {
        '+' { return Read-LineBytes $Stream }
        ':' { return Read-LineBytes $Stream }
        '-' { throw (Read-LineBytes $Stream) }
        '$' {
            $length = [int](Read-LineBytes $Stream)
            if ($length -lt 0) {
                return $null
            }
            $payload = Read-ExactBytes $Stream $length
            $terminator = Read-ExactBytes $Stream 2
            if ($terminator[0] -ne 13 -or $terminator[1] -ne 10) {
                throw "Invalid Tile38 bulk terminator"
            }
            return [Text.Encoding]::UTF8.GetString($payload)
        }
        default { throw "Unsupported Tile38 response prefix: $([char]$prefix)" }
    }
}

function Write-Commands {
    param(
        [System.IO.Stream]$Stream,
        [object[]]$Commands
    )

    $builder = [System.IO.MemoryStream]::new()
    foreach ($command in $Commands) {
        $header = [Text.Encoding]::UTF8.GetBytes("*$($command.Count)`r`n")
        $builder.Write($header, 0, $header.Length)
        foreach ($argument in $command) {
            $encoded = [Text.Encoding]::UTF8.GetBytes([string]$argument)
            $length = [Text.Encoding]::UTF8.GetBytes("`$$($encoded.Length)`r`n")
            $builder.Write($length, 0, $length.Length)
            $builder.Write($encoded, 0, $encoded.Length)
            $builder.WriteByte(13)
            $builder.WriteByte(10)
        }
    }
    $payload = $builder.ToArray()
    $Stream.Write($payload, 0, $payload.Length)
    $Stream.Flush()
}

$resetFields = [ordered]@{
    traffic_status = "FREE"
    raw_traffic_status = "0"
    candidate_traffic_status = "0"
    candidate_count = "0"
    status_confirmation_count = "0"
    data_sufficient = "0"
    last_sufficient_at = "0"
    fallback_step = "0"
    fallback_interval_seconds = "0"
    current_speed = "0"
    reference_speed = "0"
    ratio = "0"
    score = "0"
    sample_count = "0"
    driver_count = "0"
    minimum_driver_count = "0"
    window_seconds = "0"
    update_interval_seconds = "0"
    window_started_at = "0"
    window_ended_at = "0"
    aggregation_method = "0"
    critical_vehicle_type = "0"
    updated_at = "0"
    status_updated_at = "0"
    level = "0"
}

foreach ($vehicleType in @("car", "bike")) {
    foreach ($field in @(
        "traffic_status", "raw_traffic_status", "candidate_traffic_status", "candidate_count",
        "current_speed", "reference_speed", "ratio", "score", "sample_count", "driver_count",
        "updated_at", "data_sufficient", "fallback_step", "last_sufficient_at"
    )) {
        $resetFields["${vehicleType}_${field}"] = "0"
    }
}

$client = [Net.Sockets.TcpClient]::new()
$client.Connect($Tile38Host, $Tile38Port)
$stream = $client.GetStream()
$stream.ReadTimeout = 30000
$stream.WriteTimeout = 30000

try {
    Write-Commands $stream @(, @("OUTPUT", "JSON"))
    $outputResponse = (Read-Response $stream) | ConvertFrom-Json
    if (-not $outputResponse.ok) {
        throw "Tile38 refused OUTPUT JSON"
    }

    $totalScanned = 0L
    $totalReset = 0L

    foreach ($collection in $Collections) {
        $cursor = 0L
        $collectionScanned = 0L
        do {
            $scan = @("SCAN", $collection, "CURSOR", [string]$cursor, "LIMIT", [string]$ScanLimit, "IDS")
            Write-Commands $stream @(, $scan)
            $page = (Read-Response $stream) | ConvertFrom-Json
            if (-not $page.ok) {
                throw "Tile38 SCAN failed for $collection"
            }

            $ids = @($page.ids)
            $collectionScanned += $ids.Count
            $totalScanned += $ids.Count

            if ($Execute -and $ids.Count -gt 0) {
                $commands = foreach ($id in $ids) {
                    $command = [System.Collections.Generic.List[string]]::new()
                    $command.Add("FSET")
                    $command.Add($collection)
                    $command.Add([string]$id)
                    foreach ($entry in $resetFields.GetEnumerator()) {
                        $command.Add([string]$entry.Key)
                        $command.Add([string]$entry.Value)
                    }
                    , $command.ToArray()
                }
                Write-Commands $stream $commands
                foreach ($id in $ids) {
                    [void](Read-Response $stream)
                    $totalReset++
                }
            }

            $cursor = [long]$page.cursor
        } while ($cursor -ne 0)

        [pscustomobject]@{
            collection = $collection
            scanned = $collectionScanned
            reset = $(if ($Execute) { $collectionScanned } else { 0 })
            mode = $(if ($Execute) { "execute" } else { "dry-run" })
        } | ConvertTo-Json -Compress
    }

    [pscustomobject]@{
        total_scanned = $totalScanned
        total_reset = $totalReset
        mode = $(if ($Execute) { "execute" } else { "dry-run" })
    } | ConvertTo-Json -Compress
}
finally {
    $stream.Dispose()
    $client.Dispose()
}
