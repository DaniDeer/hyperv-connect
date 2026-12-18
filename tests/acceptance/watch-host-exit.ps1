param(
    [string]$ConfigPath = "config.yaml",
    [string]$HostBinary = "hyperv-connect-host.exe",

    [Parameter(Mandatory = $true)]
    [string]$LogPath,

    [ValidateRange(1, 3600)]
    [int]$TimeoutSeconds = 300,

    [string]$ReadyPath = ""
)

$ErrorActionPreference = "Stop"

Set-Location $PSScriptRoot

. "$PSScriptRoot\exit-evidence.ps1"

foreach ($file in @($ConfigPath, $HostBinary, $LogPath)) {
    if ($file -notmatch '^[a-zA-Z0-9][a-zA-Z0-9._-]*$') {
        throw "Expected a local filename."
    }

    if (-not (Test-Path -LiteralPath $file -PathType Leaf)) {
        throw "Required local file not found."
    }
}

if ($ReadyPath -ne "") {
    if ($ReadyPath -notmatch '^[a-zA-Z0-9][a-zA-Z0-9._-]*$') {
        throw "Expected a local readiness filename."
    }

    if (Test-Path -LiteralPath $ReadyPath) {
        throw "Readiness artifact already exists."
    }
}

$expectedPath = (Resolve-Path -LiteralPath $HostBinary).Path

$processName = [System.IO.Path]::GetFileNameWithoutExtension(
    $HostBinary
)

$candidates = @(
    Get-Process -Name $processName -ErrorAction SilentlyContinue
)

if ($candidates.Count -ne 1) {
    throw "Expected exactly one host process."
}

$process = [System.Diagnostics.Process]::GetProcessById(
    $candidates[0].Id
)

try {
    $null = $process.Handle

    if ($process.HasExited) {
        throw "Host process already terminated."
    }

    if ($process.MainModule.FileName -ne $expectedPath) {
        throw "Unexpected host executable path."
    }

    Write-Host "[PASS] Host executable identity verified"

    $instance = Get-CimInstance `
        -ClassName Win32_Process `
        -Filter "ProcessId = $($process.Id)"

    if ($null -eq $instance) {
        throw "Host process information unavailable."
    }

    $parent = Get-CimInstance `
        -ClassName Win32_Process `
        -Filter "ProcessId = $($instance.ParentProcessId)"

    if ($null -eq $parent -or $parent.Name -ne "cmd.exe") {
        throw "Unexpected host launcher."
    }

    if ($parent.CreationDate -gt $instance.CreationDate) {
        throw "Invalid host launcher creation time."
    }

    $expectedCommand = ".\$HostBinary -config $ConfigPath " +
        "-enable-external-tcp-test > $LogPath 2>&1"

    $commandPattern = '\s/d\s+/c\s+"?' +
        [regex]::Escape($expectedCommand) +
        '"?\s*$'

    if ($parent.CommandLine -notmatch $commandPattern) {
        throw "Host launcher does not match the acceptance session."
    }

    Write-Host "[PASS] Acceptance launch identity verified"

    $onReady = $null

    if ($ReadyPath -ne "") {
        $onReady = {
            $readyFile = Join-Path $PSScriptRoot $ReadyPath

            $stream = [System.IO.File]::Open(
                $readyFile,
                [System.IO.FileMode]::CreateNew,
                [System.IO.FileAccess]::Write,
                [System.IO.FileShare]::None
            )

            try {
                $bytes = [System.Text.Encoding]::ASCII.GetBytes(
                    "$($process.Id)"
                )

                $stream.Write($bytes, 0, $bytes.Length)
            } finally {
                $stream.Dispose()
            }
        }
    }

    $exitCode = Wait-ObservedHostExit `
        -Process $process `
        -ConsoleLog $LogPath `
        -TimeoutSeconds $TimeoutSeconds `
        -OnReady $onReady
} finally {
    $process.Dispose()
}

if ($exitCode -ne 0) {
    Write-Host "FAIL: Host returned an unsuccessful exit code." `
        -ForegroundColor Red

    exit $exitCode
}

Write-Host "PASS: Actual host exit evidence captured." `
    -ForegroundColor Green

exit 0
