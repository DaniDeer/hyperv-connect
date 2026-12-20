param(
    [ValidateRange(1, 3600)]
    [int]$TimeoutSeconds = 600
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

function Get-HostPerformanceSample {
    param(
        [System.Diagnostics.Process]$Process,
        [double]$ElapsedSeconds
    )

    $Process.Refresh()

    [ordered]@{
        timestamp_utc = [DateTime]::UtcNow.ToString("o")
        elapsed_seconds = $ElapsedSeconds
        cpu_seconds = $Process.TotalProcessorTime.TotalSeconds
        working_set_bytes = $Process.WorkingSet64
        private_bytes = $Process.PrivateMemorySize64
        threads = $Process.Threads.Count
        handles = $Process.HandleCount
        logical_processors = [Environment]::ProcessorCount
    }
}

function Measure-HostResources {
    param(
        [System.Diagnostics.Process]$Process,
        [string]$Path,
        [int]$TimeoutSeconds
    )

    $resolvedPath = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath(
        $Path
    )

    $stream = [System.IO.File]::Open(
        $resolvedPath,
        [System.IO.FileMode]::CreateNew,
        [System.IO.FileAccess]::Write,
        [System.IO.FileShare]::Read
    )

    try {
        $encoding = New-Object System.Text.UTF8Encoding($false)
        $writer = [System.IO.StreamWriter]::new(
            $stream,
            $encoding
        )

        try {
            $writer.AutoFlush = $true

            $timer = [System.Diagnostics.Stopwatch]::StartNew()
            $count = 0

            while (-not $Process.HasExited) {
                if ($timer.Elapsed.TotalSeconds -ge $TimeoutSeconds) {
                    throw "host_resource_observation_timeout"
                }

                try {
                    $sample = Get-HostPerformanceSample `
                        -Process $Process `
                        -ElapsedSeconds $timer.Elapsed.TotalSeconds
                } catch {
                    if ($Process.HasExited) {
                        break
                    }

                    throw
                }

                $writer.WriteLine(
                    ($sample | ConvertTo-Json -Compress)
                )

                $count++

                if ($Process.WaitForExit(1000)) {
                    break
                }
            }

            if ($count -eq 0) {
                throw "missing_host_resource_samples"
            }

            Write-Host "[PASS] Host resource samples: $count"
        } finally {
            $writer.Dispose()
        }
    } finally {
        $stream.Dispose()
    }
}

function Invoke-HostPerformanceObserver {
    Push-Location $PSScriptRoot

    try {
        . "$PSScriptRoot\exit-evidence.ps1"

        $binary = (Resolve-Path ".\hyperv-connect-host.exe").Path
        $logPath = "host-performance.log"
        $resourcePath = "host-resources.jsonl"

        foreach ($path in @(
            $resourcePath,
            "$logPath.exit.json"
        )) {
            if (Test-Path -LiteralPath $path) {
                throw "Performance evidence already exists."
            }
        }

        $candidates = @(
            Get-Process -Name "hyperv-connect-host" `
                -ErrorAction SilentlyContinue
        )

        if ($candidates.Count -ne 1) {
            throw "Expected exactly one host connector."
        }

        $process = [System.Diagnostics.Process]::GetProcessById(
            $candidates[0].Id
        )

        try {
            $null = $process.Handle

            if (
                $process.HasExited -or
                $process.MainModule.FileName -ne $binary
            ) {
                throw "Invalid performance process identity."
            }

            $instance = Get-CimInstance `
                -ClassName Win32_Process `
                -Filter "ProcessId = $($process.Id)"

            if ($null -eq $instance) {
                throw "Host process information unavailable."
            }

            $parent = Get-CimInstance `
                -ClassName Win32_Process `
                -Filter "ProcessId = $($instance.ParentProcessId)"

            if (
                $null -eq $parent -or
                $parent.Name -ne "cmd.exe" -or
                $parent.CreationDate -gt $instance.CreationDate
            ) {
                throw "Unexpected host launcher."
            }

            $pattern = '\s/d\s+/c\s+"?' +
                '\.\\hyperv-connect-host\.exe ' +
                '-vm-id [a-fA-F0-9-]{36} ' +
                '-allow-tcp 192\.168\.127\.1:9443 ' +
                '-enable-local-relay-test > ' +
                'host-performance\.log 2>&1"?\s*$'

            if ($parent.CommandLine -notmatch $pattern) {
                throw "Unexpected performance launch arguments."
            }

            Write-Host "[PASS] Isolated host launch verified"

            $exitCode = Wait-ObservedHostExit `
                -Process $process `
                -ConsoleLog $logPath `
                -TimeoutSeconds $TimeoutSeconds `
                -ReadyMessage "READY: Start guest performance measurements." `
                -OnReady {
                    Measure-HostResources `
                        -Process $process `
                        -Path $resourcePath `
                        -TimeoutSeconds $TimeoutSeconds
                }

            if ($exitCode -ne 0) {
                throw "Unsuccessful performance host exit."
            }

            Write-Host "PASS: Native host performance evidence captured."
        } finally {
            $process.Dispose()
        }
    } finally {
        Pop-Location
    }
}

if ($MyInvocation.InvocationName -ne ".") {
    Invoke-HostPerformanceObserver
}
