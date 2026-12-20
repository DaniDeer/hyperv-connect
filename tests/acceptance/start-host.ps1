param(
    [string]$ConfigPath = "config.yaml",
    [string]$HostBinary = "hyperv-connect-host.exe",
    [string]$LogPath = ""
)

$ErrorActionPreference = "Stop"

Set-Location $PSScriptRoot

if ([string]::IsNullOrWhiteSpace($LogPath)) {
    $timestamp = Get-Date -Format "yyyyMMdd-HHmmss"
    $LogPath = "host-runtime-$timestamp.log"
}

# Restrict arguments to local filenames for safe cmd.exe
# redirection and predictable artifact handling.
foreach ($file in @($ConfigPath, $HostBinary, $LogPath)) {
    if ($file -notmatch '^[a-zA-Z0-9][a-zA-Z0-9._-]*$') {
        throw "Expected a local filename: $file"
    }
}

if (-not (Test-Path -LiteralPath $ConfigPath -PathType Leaf)) {
    throw "Configuration file not found: $ConfigPath"
}

if (-not (Test-Path -LiteralPath $HostBinary -PathType Leaf)) {
    throw "Host binary not found: $HostBinary"
}

if (Test-Path -LiteralPath $LogPath) {
    throw "Runtime log already exists: $LogPath"
}

$exitReport = "$LogPath.exit.json"

if (Test-Path -LiteralPath $exitReport) {
    throw "Host exit report already exists."
}

$processName = [System.IO.Path]::GetFileNameWithoutExtension(
    $HostBinary
)

$existingProcess = Get-Process `
    -Name $processName `
    -ErrorAction SilentlyContinue

if ($existingProcess) {
    throw "Host connector is already running."
}

Write-Host "=== Hyper-V Connect Host Startup ==="
Write-Host "Working directory: $PSScriptRoot"
Write-Host "Host binary:       $HostBinary"
Write-Host "Configuration:     $ConfigPath"
Write-Host "Runtime log:       $LogPath"

$binaryHash = Get-FileHash `
    -LiteralPath $HostBinary `
    -Algorithm SHA256

Write-Host "Binary SHA256:     $($binaryHash.Hash)"
Write-Host ""
Write-Host "Monitor the runtime log in another PowerShell:"
Write-Host "Get-Content .\$LogPath -Wait"
Write-Host ""
Write-Host "Start the exit observer in another PowerShell:"
Write-Host ".\watch-host-exit.ps1 -ConfigPath $ConfigPath -HostBinary $HostBinary -LogPath $LogPath"
Write-Host ""
Write-Host "Wait for the exit observer to report READY."
Write-Host "Stop any optional Get-Content -Wait log monitor first."
Write-Host "Keep the independent exit observer running."
Write-Host "Press Ctrl+C in THIS window to request controlled shutdown."
Write-Host ""

# Preserve the validated direct stdout/stderr redirection.
# PowerShell pipelines may lose final shutdown messages.
$command = ".\$HostBinary -config $ConfigPath " +
    "-enable-external-tcp-test > $LogPath 2>&1"

& cmd.exe /d /c $command

$exitCode = $LASTEXITCODE

Write-Host ""
Write-Host "Launcher exit code: $exitCode"
Write-Host "Runtime log: $LogPath"

exit $exitCode
