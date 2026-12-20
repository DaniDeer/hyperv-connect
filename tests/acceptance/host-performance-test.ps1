$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

. "$PSScriptRoot\watch-host-performance.ps1"

$directory = Join-Path (
    [System.IO.Path]::GetTempPath()
) ("hyperv-connect-performance-" + [Guid]::NewGuid().ToString("N"))

New-Item -ItemType Directory -Path $directory | Out-Null

$process = [System.Diagnostics.Process]::GetCurrentProcess()

try {
    $sample = Get-HostPerformanceSample `
        -Process $process `
        -ElapsedSeconds 1.0

    if (
        $sample.working_set_bytes -le 0 -or
        $sample.private_bytes -lt 0 -or
        $sample.cpu_seconds -lt 0 -or
        $sample.threads -le 0 -or
        $sample.logical_processors -le 0
    ) {
        throw "Invalid host resource sample."
    }

    $null = [DateTime]::Parse($sample.timestamp_utc)

    Write-Host "[PASS] Process resource sample"

    $path = Join-Path $directory "resources.jsonl"

    $timedOut = $false

    try {
        Measure-HostResources `
            -Process $process `
            -Path $path `
            -TimeoutSeconds 1
    } catch {
        if ($_.Exception.Message -ne "host_resource_observation_timeout") {
            throw
        }

        $timedOut = $true
    }

    if (-not $timedOut) {
        throw "Expected resource observation timeout."
    }

    $records = @(Get-Content -LiteralPath $path)

    if ($records.Count -lt 1) {
        throw "Resource samples missing."
    }

    foreach ($record in $records) {
        $null = $record | ConvertFrom-Json
    }

    Write-Host "[PASS] Bounded resource observation"

    $before = (Get-FileHash -LiteralPath $path).Hash
    $rejected = $false

    try {
        Measure-HostResources `
            -Process $process `
            -Path $path `
            -TimeoutSeconds 1
    } catch {
        $rejected = $true
    }

    if (
        -not $rejected -or
        (Get-FileHash -LiteralPath $path).Hash -ne $before
    ) {
        throw "Existing resource evidence was not preserved."
    }

    Write-Host "[PASS] Existing resource evidence preserved"

    $stream = [System.IO.File]::Open(
        $path,
        [System.IO.FileMode]::Open,
        [System.IO.FileAccess]::ReadWrite,
        [System.IO.FileShare]::None
    )

    $stream.Dispose()

    Write-Host "[PASS] Resource evidence file released"


    $processDirectory = Join-Path $directory "process-working-directory"

    New-Item -ItemType Directory -Path $processDirectory | Out-Null

    $originalProcessDirectory = [Environment]::CurrentDirectory

    Push-Location $directory

    try {
        [Environment]::CurrentDirectory = $processDirectory

        $relativePath = "relative-resources.jsonl"
        $expectedPath = Join-Path $directory $relativePath
        $incorrectPath = Join-Path $processDirectory $relativePath

        $timedOut = $false

        try {
            Measure-HostResources `
                -Process $process `
                -Path $relativePath `
                -TimeoutSeconds 1
        } catch {
            if ($_.Exception.Message -ne "host_resource_observation_timeout") {
                throw
            }

            $timedOut = $true
        }

        if (-not $timedOut) {
            throw "Expected relative resource observation timeout."
        }

        if (
            -not (Test-Path -LiteralPath $expectedPath -PathType Leaf) -or
            (Test-Path -LiteralPath $incorrectPath)
        ) {
            throw "Incorrect relative resource evidence location."
        }

        $relativeRecords = @(Get-Content -LiteralPath $expectedPath)

        if ($relativeRecords.Count -lt 1) {
            throw "Relative resource samples missing."
        }

        foreach ($record in $relativeRecords) {
            $null = $record | ConvertFrom-Json
        }

        Write-Host "[PASS] Relative resource evidence uses PowerShell location"
    } finally {
        [Environment]::CurrentDirectory = $originalProcessDirectory

        Pop-Location
    }

    Write-Host "PASS: Host performance observer regression completed."
} finally {
    $process.Dispose()

    Remove-Item -LiteralPath $directory -Recurse -Force
}
