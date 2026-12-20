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

function Get-ShutdownUDPCounter {
    param(
        [object]$Snapshot,
        [string]$Name
    )

    $points = @(
        $Snapshot.snapshot.metrics | Where-Object {
            $_.name -ceq "hyperv_connect.flow.$Name" -and
            $_.attributes.protocol -ceq "udp"
        }
    )

    if ($points.Count -ne 1) {
        throw "Missing or ambiguous UDP metric: $Name"
    }

    $value = $points[0].value

    if (
        ($value -isnot [int] -and $value -isnot [long]) -or
        $value -lt 0
    ) {
        throw "Invalid UDP metric: $Name"
    }

    return [long]$value
}

function Get-ShutdownUDPSnapshot {
    param(
        [object[]]$Records,
        [string]$Trigger = "periodic"
    )

    $runtime = @(
        Get-RecoveredRuntimeRecords -Records $Records
    )

    $snapshots = @(
        $runtime | Where-Object {
            $_.msg -ceq "metrics.snapshot" -and
            $_.trigger -ceq $Trigger
        }
    )

    if ($snapshots.Count -eq 0) {
        return
    }

    $latest = $snapshots[-1]

    return [PSCustomObject]@{
        RuntimeID = $latest.'runtime.id'
        Time = [DateTimeOffset]$latest.time
        Active = Get-ShutdownUDPCounter `
            -Snapshot $latest -Name "active"
        Requests = Get-ShutdownUDPCounter `
            -Snapshot $latest -Name "requests"
    }
}

function Assert-ShutdownRuntimeAvailable {
    param([object[]]$Records)

    $shutdown = @(
        $Records | Where-Object {
            $_.msg -ceq "host.shutdown.requested"
        }
    )

    $ended = @(
        Get-RecoveredRuntimeRecords -Records $Records |
            Where-Object {
                $_.msg -ceq "runtime.transport.ended"
            }
    )

    if ($shutdown.Count -ne 0 -or $ended.Count -ne 0) {
        throw "Recovered runtime ended before shutdown authorization."
    }
}

function Test-FreshShutdownSnapshot {
    param([object]$Snapshot)

    if ($null -eq $Snapshot) {
        return $false
    }

    $age = (
        [DateTimeOffset]::UtcNow - $Snapshot.Time
    ).TotalSeconds

    return ($age -ge 0 -and $age -le 15)
}

function ConvertFrom-ShutdownReceipt {
    param([string]$Line)

    if ($Line -cnotmatch '^SHUTDOWN-READY 1 1 ([1-9][0-9]{0,3}) ([1-9][0-9]{0,3})$') {
        throw "Invalid guest shutdown receipt."
    }

    $sent = [int]$Matches[1]
    $received = [int]$Matches[2]

    if ($sent -gt 4096 -or $received -gt 4096) {
        throw "Invalid guest shutdown transfer size."
    }

    return [PSCustomObject]@{
        sent_datagrams = 1
        received_datagrams = 1
        sent_bytes = $sent
        received_bytes = $received
    }
}

function Read-ShutdownReceipt {
    param(
        [System.Diagnostics.Process]$Process,
        [int]$TimeoutSeconds = 300
    )

    if ([Console]::IsInputRedirected) {
        throw "Shutdown receipt requires an interactive console."
    }

    Write-Host "Paste the complete SHUTDOWN-READY line from the guest:"

    $clock = [System.Diagnostics.Stopwatch]::StartNew()
    $line = ""

    while ($clock.Elapsed.TotalSeconds -lt $TimeoutSeconds) {
        if ($null -ne $Process -and $Process.HasExited) {
            throw "Observer exited before guest shutdown receipt."
        }

        if (-not [Console]::KeyAvailable) {
            Start-Sleep -Milliseconds 100
            continue
        }

        $key = [Console]::ReadKey($true)

        if ($key.Key -eq [ConsoleKey]::Enter) {
            Write-Host ""
            return (ConvertFrom-ShutdownReceipt -Line $line)
        }

        if ($key.Key -eq [ConsoleKey]::Backspace) {
            if ($line.Length -gt 0) {
                $line = $line.Substring(0, $line.Length - 1)
                [Console]::Write("`b `b")
            }

            continue
        }

        if (
            [char]::IsControl($key.KeyChar) -or
            $line.Length -ge 96
        ) {
            throw "Invalid shutdown receipt input."
        }

        $line += $key.KeyChar
        [Console]::Write($key.KeyChar)
    }

    throw "Guest shutdown receipt timeout."
}

function Test-ShutdownFlowReadiness {
    param(
        [object[]]$Records,
        [object]$Baseline,
        [DateTimeOffset]$AuthorizedAfter
    )

    Assert-ShutdownRuntimeAvailable -Records $Records

    $latest = Get-ShutdownUDPSnapshot -Records $Records

    if (-not (Test-FreshShutdownSnapshot -Snapshot $latest)) {
        return $false
    }

    if (
        $latest.RuntimeID -ne $Baseline.RuntimeID -or
        $latest.Time -le $AuthorizedAfter -or
        $latest.Time -le $Baseline.Time
    ) {
        return $false
    }

    if (
        $latest.Requests -lt $Baseline.Requests -or
        $latest.Requests -gt ($Baseline.Requests + 1)
    ) {
        throw "Unexpected UDP requests during shutdown probe."
    }

    return (
        $latest.Active -eq 1 -and
        $latest.Requests -eq ($Baseline.Requests + 1)
    )
}

function Assert-ShutdownProbeEvidence {
    param(
        [object[]]$Records,
        [object]$Baseline,
        [object]$Receipt
    )

    $baselineIndex = -1
    $shutdownIndex = -1
    $closed = @()

    for ($index = 0; $index -lt $Records.Count; $index++) {
        $record = $Records[$index]

        if ($record.msg -ceq "host.shutdown.requested") {
            if ($shutdownIndex -ge 0) {
                throw "Duplicate host shutdown request."
            }

            $shutdownIndex = $index
        }

        if (
            -not $record.PSObject.Properties["runtime.id"] -or
            $record.'runtime.id' -ne $Baseline.RuntimeID
        ) {
            continue
        }

        if (
            $record.msg -ceq "metrics.snapshot" -and
            $record.trigger -ceq "periodic" -and
            [DateTimeOffset]$record.time -eq $Baseline.Time
        ) {
            if ($baselineIndex -ge 0) {
                throw "Ambiguous shutdown metric baseline."
            }

            if (
                (Get-ShutdownUDPCounter -Snapshot $record -Name "active") -ne 0 -or
                (Get-ShutdownUDPCounter -Snapshot $record -Name "requests") -ne $Baseline.Requests
            ) {
                throw "Shutdown metric baseline mismatch."
            }

            $baselineIndex = $index
        }

        if (
            $baselineIndex -ge 0 -and
            $record.msg -ceq "flow.closed" -and
            $record.protocol -ceq "udp"
        ) {
            $closed += [PSCustomObject]@{
                Index = $index
                Record = $record
            }
        }
    }

    if (
        $baselineIndex -lt 0 -or
        $shutdownIndex -le $baselineIndex -or
        $closed.Count -ne 1
    ) {
        throw "Unexpected shutdown UDP flow lifecycle."
    }

    $flow = $closed[0]

    if (
        $flow.Index -le $shutdownIndex -or
        $flow.Record.outcome -cne "cancelled"
    ) {
        throw "UDP probe did not terminate during host shutdown."
    }

    foreach ($field in @(
        "sent_datagrams"
        "received_datagrams"
        "sent_bytes"
        "received_bytes"
    )) {
        $actual = $flow.Record.$field

        if (
            ($actual -isnot [int] -and $actual -isnot [long]) -or
            $actual -ne $Receipt.$field
        ) {
            throw "Shutdown UDP transfer mismatch: $field"
        }
    }

    $final = Get-ShutdownUDPSnapshot `
        -Records $Records -Trigger "shutdown"

    if (
        $null -eq $final -or
        $final.RuntimeID -ne $Baseline.RuntimeID -or
        $final.Time -lt $Baseline.Time -or
        $final.Active -ne 0 -or
        $final.Requests -ne ($Baseline.Requests + 1)
    ) {
        throw "Unexpected final UDP shutdown counters."
    }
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

        $shutdownState = @{ Baseline = $null }

        Wait-AcceptanceCondition `
            -Description "Inactive UDP shutdown baseline" `
            -Process $observer `
            -TimeoutSeconds 30 `
            -Condition {
                $records = @(Read-LiveHostEvidence -Path $HostLog)

                Assert-ShutdownRuntimeAvailable -Records $records

                $snapshot = Get-ShutdownUDPSnapshot -Records $records

                if (
                    -not (Test-FreshShutdownSnapshot -Snapshot $snapshot) -or
                    $snapshot.Active -ne 0 -or
                    $snapshot.Requests -lt 1
                ) {
                    return $false
                }

                $shutdownState.Baseline = $snapshot

                return $true
            }

        $shutdownBaseline = $shutdownState.Baseline
        $shutdownAuthorizedAfter = [DateTimeOffset]::UtcNow

        Write-Host ""
        Write-Host "UDP baseline requests: $($shutdownBaseline.Requests)"
        Write-Host "Confirm YES at the guest shutdown preparation checkpoint." `
            -ForegroundColor Green

        $shutdownReceipt = Read-ShutdownReceipt -Process $observer

        Wait-AcceptanceCondition `
            -Description "Correlated active UDP shutdown flow" `
            -Process $observer `
            -TimeoutSeconds 15 `
            -Condition {
                $records = @(Read-LiveHostEvidence -Path $HostLog)

                return (
                    Test-ShutdownFlowReadiness `
                        -Records $records `
                        -Baseline $shutdownBaseline `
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

        foreach ($path in @($HostLog, $HostFileLog)) {
            $records = @(Read-LiveHostEvidence -Path $path)

            Assert-ShutdownProbeEvidence `
                -Records $records `
                -Baseline $shutdownBaseline `
                -Receipt $shutdownReceipt

            Write-Host "[PASS] Correlated shutdown UDP evidence: $path"
        }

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
