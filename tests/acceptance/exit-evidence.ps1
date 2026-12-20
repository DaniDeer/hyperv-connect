function Get-ClosedConsoleSHA256 {
    param(
        [Parameter(Mandatory = $true)]
        [string]$Path,

        [ValidateRange(1, 60)]
        [int]$TimeoutSeconds = 10
    )

    $stopwatch = [System.Diagnostics.Stopwatch]::StartNew()
    $stream = $null

    # The native process may have terminated while its
    # command interpreter still owns the redirected file.
    while ($null -eq $stream) {
        try {
            $stream = [System.IO.File]::Open(
                $Path,
                [System.IO.FileMode]::Open,
                [System.IO.FileAccess]::Read,
                [System.IO.FileShare]::None
            )
        } catch {
            $failure = $_.Exception

            while ($null -ne $failure.InnerException) {
                $failure = $failure.InnerException
            }

            $errorCode = $failure.HResult -band 0xFFFF

            # Retry only Windows sharing and lock violations.
            if (
                $failure -isnot [System.IO.IOException] -or
                $errorCode -notin @(32, 33)
            ) {
                throw
            }

            if ($stopwatch.Elapsed.TotalSeconds -ge $TimeoutSeconds) {
                throw "console_log_release_timeout"
            }

            Start-Sleep -Milliseconds 100
        }
    }

    try {
        if ($stream.Length -eq 0) {
            throw "empty_console_log"
        }

        $sha256 = [System.Security.Cryptography.SHA256]::Create()

        try {
            $hash = $sha256.ComputeHash($stream)

            return [System.BitConverter]::ToString(
                $hash
            ).Replace("-", "")
        } finally {
            $sha256.Dispose()
        }
    } finally {
        $stream.Dispose()
    }
}


function Wait-ObservedHostExit {
    param(
        [Parameter(Mandatory = $true)]
        [System.Diagnostics.Process]$Process,

        [Parameter(Mandatory = $true)]
        [string]$ConsoleLog,

        [ValidateRange(1, 3600)]
        [int]$TimeoutSeconds = 300,

        [scriptblock]$OnReady,

        [string]$ReadyMessage = "READY: Request controlled host shutdown."
    )

    if (-not (Test-Path -LiteralPath $ConsoleLog -PathType Leaf)) {
        throw "console_log_not_found"
    }

    $consolePath = (Resolve-Path -LiteralPath $ConsoleLog).Path
    $reportPath = "$consolePath.exit.json"

    if (Test-Path -LiteralPath $reportPath) {
        throw "exit_report_already_exists"
    }

    # The caller owns the Process instance and must dispose
    # it after observation. Retain its native process handle
    # before allowing the operator to request shutdown.
    $null = $Process.Handle

    if ($Process.HasExited) {
        throw "host_already_terminated"
    }

    Write-Host "[PASS] Process handle acquired"
    Write-Host "Process ID: $($Process.Id)"

    Write-Host $ReadyMessage `
        -ForegroundColor Green

    # Allow callers to coordinate an action only after the
    # native process handle has been acquired.
    if ($null -ne $OnReady) {
        & $OnReady | Out-Null
    }

    if (-not $Process.WaitForExit($TimeoutSeconds * 1000)) {
        throw "host_exit_observation_timeout"
    }

    $exitCode = $Process.ExitCode

    Write-Host "Actual host exit code: $exitCode"

    $consoleHash = Get-ClosedConsoleSHA256 `
        -Path $consolePath

    $report = [ordered]@{
        schemaVersion = 1
        exitCode = $exitCode
        consoleSHA256 = $consoleHash
    } | ConvertTo-Json -Compress

    $temporaryPath = "$reportPath.$([Guid]::NewGuid().ToString('N')).tmp"

    try {
        [System.IO.File]::WriteAllText(
            $temporaryPath,
            $report,
            [System.Text.Encoding]::ASCII
        )

        # File.Move must not replace a report produced by
        # another observer.
        [System.IO.File]::Move(
            $temporaryPath,
            $reportPath
        )
    } finally {
        if (Test-Path -LiteralPath $temporaryPath) {
            Remove-Item -LiteralPath $temporaryPath -Force
        }
    }

    Write-Host "[PASS] Hash-bound host exit report created"

    return $exitCode
}
