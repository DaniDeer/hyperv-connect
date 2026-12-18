param(
    [Parameter(Mandatory = $true)]
    [string]$ConfigPath,

    [Parameter(Mandatory = $true)]
    [string]$ExpectedRevision,

    [string]$HostLog = "host-acceptance.log",

    [string]$HostFileLog = "host-managed.jsonl"
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

function Assert-LocalFilename {
    param([string]$Name)

    if (
        $Name -notmatch '^[a-zA-Z0-9][a-zA-Z0-9._-]*$' -or
        $Name.EndsWith(".") -or
        $Name -match '^(CON|PRN|AUX|NUL|COM[0-9]|LPT[0-9])([.]|$)'
    ) {
        throw "Expected a safe local filename."
    }
}

function Assert-FreshPath {
    param([string]$Path)

    if (Test-Path -LiteralPath $Path) {
        throw "Acceptance artifact already exists: $Path"
    }
}

function Read-AcceptanceManifest {
    param([string]$Path)

    $hashes = @{}

    foreach ($line in Get-Content -LiteralPath $Path) {
        if ($line -notmatch '^([a-fA-F0-9]{64}) [ *](.+)$') {
            throw "Invalid acceptance checksum manifest."
        }

        $hash = $Matches[1]
        $name = $Matches[2]

        Assert-LocalFilename -Name $name

        if ($hashes.ContainsKey($name)) {
            throw "Duplicate acceptance manifest entry."
        }

        $hashes[$name] = $hash
    }

    if ($hashes.Count -eq 0) {
        throw "Empty acceptance checksum manifest."
    }

    return $hashes
}

function Get-RequiredAcceptanceArtifacts {
    @(
        "hyperv-connect-host.exe"
        "hyperv-connect-host.test.exe"
        "hyperv-connect-gateway.test.exe"
        "hyperv-connect-dependencylog.test.exe"
        "host.ps1"
        "evidence.ps1"
        "evidence-test.ps1"
        "exit-evidence.ps1"
        "exit-evidence-test.ps1"
        "watch-host-exit.ps1"
        "start-host.ps1"
        "run-host.ps1"
        "run-host-test.ps1"
        "guest.sh"
        "recovery.sh"
        "start-guest.sh"
        "network-probes.py"
        "network-probes-test.py"
        "network-performance.py"
        "network-performance-test.py"
        "watch-host-performance.ps1"
        "host-performance-test.ps1"
        "recovery-test.py"
        "run-guest.sh"
        "run-guest-test.py"
        "guest-profile.example.env"
        "host-telemetry.example.yaml"
        "README.md"
        "build-info.txt"
    )
}

function Assert-AcceptanceIntegrity {
    param([hashtable]$Hashes)

    $required = @(Get-RequiredAcceptanceArtifacts)

    foreach ($name in $required) {
        if (-not $Hashes.ContainsKey($name)) {
            throw "Missing required manifest entry: $name"
        }
    }

    foreach ($name in $Hashes.Keys) {
        if (-not (
            Test-Path -LiteralPath $name -PathType Leaf
        )) {
            throw "Missing acceptance artifact: $name"
        }

        $actual = (
            Get-FileHash -LiteralPath $name -Algorithm SHA256
        ).Hash

        if ($actual -ne $Hashes[$name]) {
            throw "Acceptance checksum mismatch: $name"
        }
    }

    Write-Host "[PASS] Acceptance package integrity"
}

function Assert-SourceRevision {
    param([string]$Revision)

    if ($Revision -notmatch '^[a-fA-F0-9]{40}$') {
        throw "Expected a complete Git commit SHA."
    }

    $metadata = @(Get-Content -LiteralPath "build-info.txt")

    $revisionLines = @(
        $metadata | Where-Object {
            $_ -match '^Source revision: '
        }
    )

    if (
        $revisionLines.Count -ne 1 -or
        $revisionLines[0] -ne "Source revision: $Revision"
    ) {
        throw "Unexpected acceptance source revision."
    }

    if ($metadata -notcontains "Source state: clean") {
        throw "Acceptance package source was not clean."
    }

    Write-Host "[PASS] Acceptance source revision"
}

function Assert-RegressionReport {
    param([string]$Path)

    $expected = @(
        "TAP version 13"
        "ok 1 - Hypervisor present"
        "ok 2 - Hyper-V Virtual Machine Management running"
        "ok 3 - Host binary integrity"
        "ok 4 - Test binary integrity"
        "ok 5 - Gateway test binary integrity"
        "ok 6 - Dependency diagnostic test binary integrity"
        "ok 7 - Windows regression suite"
        "ok 8 - Windows gateway regression suite"
        "ok 9 - Windows dependency diagnostic regression suite"
        "ok 10 - Structured runtime evidence not requested # SKIP"
        "1..10"
    )

    $actual = @(Get-Content -LiteralPath $Path)

    if ($actual.Count -ne $expected.Count) {
        throw "Incomplete host regression report."
    }

    for ($index = 0; $index -lt $expected.Count; $index++) {
        if ($actual[$index] -cne $expected[$index]) {
            throw "Unexpected host regression evidence."
        }
    }

    Write-Host "[PASS] Host regression TAP evidence"
}

function Invoke-HostRegression {
    param([hashtable]$Hashes)

    $powershell = Join-Path $PSHOME "powershell.exe"

    foreach ($script in @(
        "evidence-test.ps1"
        "exit-evidence-test.ps1"
    )) {
        & $powershell -NoProfile -File $script

        if ($LASTEXITCODE -ne 0) {
            throw "Acceptance regression failed: $script"
        }
    }

    & $powershell -NoProfile -File ".\host.ps1" `
        -ReportPath "host-regression.tap" `
        -ExpectedHostSHA256 $Hashes["hyperv-connect-host.exe"] `
        -ExpectedTestSHA256 $Hashes["hyperv-connect-host.test.exe"] `
        -ExpectedGatewayTestSHA256 $Hashes["hyperv-connect-gateway.test.exe"] `
        -ExpectedDependencyTestSHA256 $Hashes["hyperv-connect-dependencylog.test.exe"]

    if ($LASTEXITCODE -ne 0) {
        throw "Native Windows regression failed."
    }

    Assert-RegressionReport -Path "host-regression.tap"
}

function Read-LiveHostEvidence {
    param([string]$Path)

    if (-not (Test-Path -LiteralPath $Path -PathType Leaf)) {
        return
    }

    $resolvedPath = (Resolve-Path -LiteralPath $Path).Path

    $stream = [System.IO.File]::Open(
        $resolvedPath,
        [System.IO.FileMode]::Open,
        [System.IO.FileAccess]::Read,
        [System.IO.FileShare]::ReadWrite
    )

    try {
        # Read only the bytes present when this snapshot began.
        $length = $stream.Length

        if ($length -gt 16777216) {
            throw "Live acceptance evidence exceeds size limit."
        }

        $bytes = New-Object byte[] ([int]$length)
        $offset = 0

        while ($offset -lt $length) {
            $count = $stream.Read(
                $bytes,
                $offset,
                [int]($length - $offset)
            )

            if ($count -eq 0) {
                throw "Live acceptance evidence was truncated."
            }

            $offset += $count
        }
    } finally {
        $stream.Dispose()
    }

    $lastNewline = [Array]::LastIndexOf(
        $bytes,
        [byte]10
    )

    if ($lastNewline -lt 0) {
        return
    }

    $encoding = New-Object System.Text.UTF8Encoding($false, $true)

    $text = $encoding.GetString(
        $bytes,
        0,
        $lastNewline + 1
    )

    $lines = $text.Split([char]10)

    for ($index = 0; $index -lt ($lines.Count - 1); $index++) {
        $line = $lines[$index].TrimEnd([char]13)

        if (
            [string]::IsNullOrWhiteSpace($line) -or
            -not $line.TrimStart().StartsWith("{")
        ) {
            throw "Invalid live acceptance evidence record."
        }

        try {
            $record = ConvertFrom-Json `
                -InputObject $line `
                -ErrorAction Stop
        } catch {
            throw "Invalid live acceptance evidence JSON."
        }

        if ($record -isnot [PSCustomObject]) {
            throw "Invalid live acceptance evidence object."
        }

        $record
    }
}

function Wait-AcceptanceCondition {
    param(
        [scriptblock]$Condition,
        [string]$Description,
        [int]$TimeoutSeconds = 120,
        [System.Diagnostics.Process]$Process
    )

    $clock = [System.Diagnostics.Stopwatch]::StartNew()

    while ($clock.Elapsed.TotalSeconds -lt $TimeoutSeconds) {
        if ($null -ne $Process -and $Process.HasExited) {
            throw "Acceptance process exited: $Description"
        }

        if (& $Condition) {
            Write-Host "[PASS] $Description"
            return
        }

        Start-Sleep -Milliseconds 500
    }

    throw "Acceptance timeout: $Description"
}

function Test-InitialFlowReadiness {
    param([object[]]$Records)

    $runtime = @(
        $Records | Where-Object {
            $_.PSObject.Properties["runtime.id"] -and
            $_.'runtime.id' -eq 1
        }
    )

    $tcp = @(
        $runtime | Where-Object {
            $_.msg -ceq "flow.closed" -and
            $_.protocol -ceq "tcp" -and
            $_.outcome -ceq "success"
        }
    )

    $idle = @(
        $runtime | Where-Object {
            $_.msg -ceq "flow.closed" -and
            $_.protocol -ceq "udp" -and
            $_.outcome -ceq "idle_timeout" -and
            $_.sent_datagrams -ge 3 -and
            $_.received_datagrams -ge 3
        }
    )

    foreach ($protocol in @("tcp", "udp")) {
        $rejected = @(
            $runtime | Where-Object {
                $_.msg -ceq "flow.rejected" -and
                $_.protocol -ceq $protocol -and
                $_.reason -ceq "policy"
            }
        )

        if ($rejected.Count -eq 0) {
            return $false
        }
    }

    return ($tcp.Count -ge 2 -and $idle.Count -ge 1)
}

function Get-RecoveredRuntimeRecords {
    param([object[]]$Records)

    $connections = @(
        $Records | Where-Object {
            $_.msg -ceq "vm.connected"
        }
    )

    if ($connections.Count -lt 2) {
        return
    }

    if ($connections.Count -ne 2) {
        throw "Unexpected additional runtime connection."
    }

    $runtimeID = $connections[1].'runtime.id'

    $Records | Where-Object {
        $_.PSObject.Properties["runtime.id"] -and
        $_.'runtime.id' -eq $runtimeID
    }
}

function Test-RecoveredFlowReadiness {
    param([object[]]$Records)

    $runtime = @(
        Get-RecoveredRuntimeRecords -Records $Records
    )

    $tcp = @(
        $runtime | Where-Object {
            $_.msg -ceq "flow.closed" -and
            $_.protocol -ceq "tcp" -and
            $_.outcome -ceq "success"
        }
    )

    $udp = @(
        $runtime | Where-Object {
            $_.msg -ceq "flow.closed" -and
            $_.protocol -ceq "udp" -and
            $_.outcome -ceq "idle_timeout" -and
            $_.sent_datagrams -gt 0 -and
            $_.received_datagrams -gt 0
        }
    )

    return ($tcp.Count -ge 2 -and $udp.Count -ge 1)
}

function Test-ShutdownFlowReadiness {
    param(
        [object[]]$Records,
        [DateTimeOffset]$AuthorizedAfter
    )

    $runtime = @(
        Get-RecoveredRuntimeRecords -Records $Records
    )

    $snapshots = @(
        $runtime | Where-Object {
            $_.msg -ceq "metrics.snapshot" -and
            $_.trigger -ceq "periodic"
        }
    )

    if ($snapshots.Count -eq 0) {
        return $false
    }

    $latest = $snapshots[-1]
    $timestamp = [DateTimeOffset]$latest.time

    if ($timestamp -le $AuthorizedAfter) {
        return $false
    }

    $age = (
        [DateTimeOffset]::UtcNow - $timestamp
    ).TotalSeconds

    if ($age -lt 0 -or $age -gt 15) {
        return $false
    }

    $active = @(
        $latest.snapshot.metrics | Where-Object {
            $_.name -ceq "hyperv_connect.flow.active" -and
            $_.attributes.protocol -ceq "udp" -and
            $_.value -gt 0
        }
    )

    return ($active.Count -eq 1)
}

function Invoke-HostRuntime {
    param([hashtable]$Hashes)

    $powershell = Join-Path $PSHOME "powershell.exe"
    $readyPath = "$HostLog.observer.ready"

    Assert-FreshPath -Path $readyPath

    $launcher = $null
    $observer = $null

    try {
        $launcher = Start-Process `
            -FilePath $powershell `
            -ArgumentList @(
                "-NoProfile"
                "-File"
                ".\start-host.ps1"
                "-ConfigPath"
                $ConfigPath
                "-LogPath"
                $HostLog
            ) `
            -WorkingDirectory $PSScriptRoot `
            -PassThru

        Wait-AcceptanceCondition `
            -Description "Host startup" `
            -Process $launcher `
            -TimeoutSeconds 30 `
            -Condition {
                $records = @(Read-LiveHostEvidence -Path $HostLog)

                return (@(
                    $records | Where-Object {
                        $_.msg -ceq "host.waiting"
                    }
                ).Count -eq 1)
            }

        $observer = Start-Process `
            -FilePath $powershell `
            -ArgumentList @(
                "-NoProfile"
                "-File"
                ".\watch-host-exit.ps1"
                "-ConfigPath"
                $ConfigPath
                "-LogPath"
                $HostLog
                "-ReadyPath"
                $readyPath
                "-ExpectedLauncherId"
                "$($launcher.Id)"
                "-TimeoutSeconds"
                "1200"
            ) `
            -WorkingDirectory $PSScriptRoot `
            -PassThru

        Wait-AcceptanceCondition `
            -Description "Independent exit observer ready" `
            -Process $observer `
            -TimeoutSeconds 30 `
            -Condition {
                if (-not (Test-Path -LiteralPath $readyPath -PathType Leaf)) {
                    return $false
                }

                $observedId = Get-Content `
                    -LiteralPath $readyPath `
                    -Raw

                if ($observedId -notmatch '^[1-9][0-9]*$') {
                    throw "Invalid observer readiness identity."
                }

                $candidates = @(
                    Get-Process `
                        -Name "hyperv-connect-host" `
                        -ErrorAction SilentlyContinue
                )

                if (
                    $candidates.Count -ne 1 -or
                    "$($candidates[0].Id)" -cne $observedId
                ) {
                    throw "Observer readiness process identity mismatch."
                }

                return $true
            }

        Write-Host ""
        Write-Host "Start the guest acceptance orchestrator now."

        Wait-AcceptanceCondition `
            -Description "Initial TCP UDP policy and idle evidence" `
            -Process $observer `
            -TimeoutSeconds 300 `
            -Condition {
                $records = @(Read-LiveHostEvidence -Path $HostLog)

                return (
                    Test-InitialFlowReadiness -Records $records
                )
            }

        Write-Host ""
        Write-Host "Confirm YES at the initial guest checkpoint." `
            -ForegroundColor Green

        Wait-AcceptanceCondition `
            -Description "Recovered TCP and completed UDP flow evidence" `
            -Process $observer `
            -TimeoutSeconds 600 `
            -Condition {
                $records = @(Read-LiveHostEvidence -Path $HostLog)

                return (
                    Test-RecoveredFlowReadiness -Records $records
                )
            }

        Write-Host ""
        $shutdownAuthorizedAfter = [DateTimeOffset]::UtcNow

        Write-Host "Confirm YES at the guest shutdown preparation checkpoint." `
            -ForegroundColor Green

        Wait-AcceptanceCondition `
            -Description "New active UDP shutdown flow" `
            -Process $observer `
            -TimeoutSeconds 300 `
            -Condition {
                $records = @(Read-LiveHostEvidence -Path $HostLog)

                return (
                    Test-ShutdownFlowReadiness `
                        -Records $records `
                        -AuthorizedAfter $shutdownAuthorizedAfter
                )
            }

        Write-Host ""

        Write-Host "Press Ctrl+C NOW in the HOST LAUNCHER window." `
            -ForegroundColor Green

        Write-Host "Do not interrupt this orchestrator or the observer."

        if (-not $observer.WaitForExit(60000)) {
            throw "Controlled host shutdown timeout."
        }

        if ($observer.ExitCode -ne 0) {
            throw "Independent host exit observation failed."
        }

        Assert-FinalHostReport -Hashes $Hashes

        Write-Host ""
        Write-Host "Confirm YES at the final guest checkpoint." `
            -ForegroundColor Green

        Write-Host "PASS: Host acceptance sequence completed."
    } catch {
        Write-Warning "Host acceptance did not complete successfully."
        Write-Warning "Preserve all generated acceptance evidence."

        if ($null -ne $launcher -and -not $launcher.HasExited) {
            Write-Warning "The host launcher may still be running."
            Write-Warning "Request graceful shutdown with Ctrl+C in the host launcher window."
        }

        if ($null -ne $observer -and -not $observer.HasExited) {
            Write-Warning "Leave the exit observer running until host shutdown or observation timeout."
        }

        Write-Warning "Do not confirm successful acceptance in the guest."
        throw
    } finally {
        if ($null -ne $observer) {
            $observer.Dispose()
        }

        if ($null -ne $launcher) {
            $launcher.Dispose()
        }
    }
}

function Assert-FinalHostTAP {
    param([string]$Path)

    $expected = @(
        "TAP version 13"
        "ok 1 - Hypervisor present"
        "ok 2 - Hyper-V Virtual Machine Management running"
        "ok 3 - Host binary integrity"
        "ok 4 - Test binary integrity"
        "ok 5 - Gateway test binary integrity"
        "ok 6 - Dependency diagnostic test binary integrity"
        "ok 7 - Windows regression explicitly skipped # SKIP"
        "ok 8 - Windows gateway regression explicitly skipped # SKIP"
        "ok 9 - Windows dependency regression explicitly skipped # SKIP"
        "ok 10 - Console and file structured JSON evidence"
        "ok 11 - Console runtime lifecycle and recovery"
        "ok 12 - File runtime lifecycle and recovery"
        "ok 13 - Console TCP UDP policy and metric evidence"
        "ok 14 - File TCP UDP policy and metric evidence"
        "ok 15 - Matching critical logging sink evidence"
        "ok 16 - Successful host process exit"
        "1..16"
    )

    $actual = @(Get-Content -LiteralPath $Path)

    if ($actual.Count -ne $expected.Count) {
        throw "Incomplete final host acceptance report."
    }

    for ($index = 0; $index -lt $expected.Count; $index++) {
        if ($actual[$index] -cne $expected[$index]) {
            throw "Unexpected final host acceptance evidence."
        }
    }
}

function Assert-FinalHostReport {
    param([hashtable]$Hashes)

    Assert-FreshPath -Path "host-acceptance.tap"

    $powershell = Join-Path $PSHOME "powershell.exe"

    & $powershell -NoProfile -File ".\host.ps1" `
        -ReportPath "host-acceptance.tap" `
        -HostLog $HostLog `
        -HostFileLog $HostFileLog `
        -HostExitReport "$HostLog.exit.json" `
        -ExpectedHostSHA256 $Hashes["hyperv-connect-host.exe"] `
        -ExpectedTestSHA256 $Hashes["hyperv-connect-host.test.exe"] `
        -ExpectedGatewayTestSHA256 $Hashes["hyperv-connect-gateway.test.exe"] `
        -ExpectedDependencyTestSHA256 $Hashes["hyperv-connect-dependencylog.test.exe"] `
        -RequireRecovery `
        -RequireShutdown `
        -SkipRegression

    if ($LASTEXITCODE -ne 0) {
        throw "Final structured host acceptance failed."
    }

    Assert-FinalHostTAP -Path "host-acceptance.tap"

    Write-Host "[PASS] Final structured host evidence"
}

function Assert-NativeHostEnvironment {
    if (
        $PSVersionTable.PSEdition -ne "Desktop" -or
        $PSVersionTable.PSVersion.Major -ne 5 -or
        $PSVersionTable.PSVersion.Minor -lt 1 -or
        $env:OS -ne "Windows_NT"
    ) {
        throw "Native host acceptance requires Windows PowerShell 5.1."
    }

    $powershell = Join-Path $PSHOME "powershell.exe"

    if (-not (Test-Path -LiteralPath $powershell -PathType Leaf)) {
        throw "Native Windows PowerShell executable unavailable."
    }
}

function Invoke-HostAcceptance {
    Assert-NativeHostEnvironment

    Push-Location $PSScriptRoot

    try {
        Write-Host "=== Host acceptance preflight ==="

        foreach ($name in @(
            $ConfigPath
            $HostLog
            $HostFileLog
        )) {
            Assert-LocalFilename -Name $name
        }

        if (-not (
            Test-Path -LiteralPath $ConfigPath -PathType Leaf
        )) {
            throw "Host configuration unavailable."
        }

        $artifacts = @(
            $HostLog
            $HostFileLog
            "$HostLog.exit.json"
            "$HostLog.observer.ready"
            "host-regression.tap"
            "host-acceptance.tap"
        )

        if (
            @($artifacts | Sort-Object -Unique).Count -ne
            $artifacts.Count
        ) {
            throw "Acceptance artifact paths must differ."
        }

        foreach ($path in $artifacts) {
            Assert-FreshPath -Path $path
        }

        if (
            Get-Process -Name "hyperv-connect-host" `
                -ErrorAction SilentlyContinue
        ) {
            throw "Host connector is already running."
        }

        $hashes = Read-AcceptanceManifest -Path "SHA256SUMS"

        Assert-AcceptanceIntegrity -Hashes $hashes
        Assert-SourceRevision -Revision $ExpectedRevision

        Write-Host "`n=== Native Windows regression ==="

        Invoke-HostRegression -Hashes $hashes

        Write-Host ""
        Write-Host "PASS: Host preflight and regression completed."

        Invoke-HostRuntime -Hashes $hashes
    } finally {
        Pop-Location
    }
}

if ($MyInvocation.InvocationName -ne ".") {
    Invoke-HostAcceptance
}
