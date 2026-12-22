param(
    [Parameter(Mandatory = $true)]
    [string]$ConfigPath,

    [Parameter(Mandatory = $true)]
    [string]$ExpectedRevision,

    [string]$HostLog = "host-acceptance.log",

    [string]$HostFileLog = "host-managed.jsonl",

    [switch]$RequireCapacity
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest
$script:TCPAdmissionMaxAttempts = 8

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
        "capacity-resources.example.yaml"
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
    param(
        [object[]]$Records,
        [switch]$RequireCapacity
    )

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

        if ($rejected.Count -ne 1) {
            return $false
        }
    }

    $tcpSuccessIndexes = @()
    $tcpCapacityIndexes = @()

    for ($index = 0; $index -lt $runtime.Count; $index++) {
        $record = $runtime[$index]

        if (
            $record.msg -ceq "flow.closed" -and
            $record.protocol -ceq "tcp" -and
            $record.outcome -ceq "success"
        ) {
            $tcpSuccessIndexes += $index
        } elseif (
            $record.msg -ceq "flow.rejected" -and
            $record.protocol -ceq "tcp" -and
            $record.reason -ceq "capacity"
        ) {
            $tcpCapacityIndexes += $index
        }
    }

    if ($RequireCapacity -and $tcp.Count -ne 2) {
        return $false
    }

    if ($tcpCapacityIndexes.Count -gt 0) {
        if (
            -not $RequireCapacity -or
            $tcpSuccessIndexes.Count -lt 2 -or
            $tcpCapacityIndexes.Count -ge $script:TCPAdmissionMaxAttempts
        ) {
            return $false
        }

        foreach ($index in $tcpCapacityIndexes) {
            if (
                $index -ge $tcpSuccessIndexes[1]
            ) {
                return $false
            }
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

function Get-CapacitySaturationSnapshot {
    param(
        [object[]]$runtime,
        [object]$Baseline,
        [DateTimeOffset]$primaryTCPClosedTime,
        [switch]$RequireFreshSnapshot
    )

    $qualifying = @(
        $runtime | Where-Object {
            $_.msg -ceq "metrics.snapshot" -and
            $_.trigger -ceq "periodic" -and
            [DateTimeOffset]$_.time -gt $Baseline.Time -and
            (Get-CapacityMetric -Snapshot $_ -Protocol "tcp" -Name "active") -eq 1 -and
            (Get-CapacityMetric -Snapshot $_ -Protocol "udp" -Name "active") -eq 1 -and
            (Get-CapacityMetric -Snapshot $_ -Protocol "tcp" -Name "requests") -eq ($Baseline.TCPRequests + 2) -and
            (Get-CapacityMetric -Snapshot $_ -Protocol "udp" -Name "requests") -eq ($Baseline.UDPRequests + 2) -and
            (Get-CapacityMetric -Snapshot $_ -Protocol "tcp" -Name "rejections" -Reason "capacity") -eq ($Baseline.TCPRejected + 1) -and
            (Get-CapacityMetric -Snapshot $_ -Protocol "udp" -Name "rejections" -Reason "capacity") -eq ($Baseline.UDPRejected + 1) -and
            ([DateTimeOffset]$_.time -lt $primaryTCPClosedTime) -and
            (
                -not $RequireFreshSnapshot -or
                (([DateTimeOffset]::UtcNow - [DateTimeOffset]$_.time).TotalSeconds -ge 0 -and
                    ([DateTimeOffset]::UtcNow - [DateTimeOffset]$_.time).TotalSeconds -le 15)
            )
        }
    )


    if ($qualifying.Count -gt 0) {
        return $qualifying[-1]
    }
}

function Get-CapacityTCPReleaseSnapshot {
    param(
        [object[]]$Records,
        [object]$Baseline
    )

    $runtime = @(
        $Records | Where-Object {
            $_.PSObject.Properties["runtime.id"] -and
            $_.'runtime.id' -eq $Baseline.RuntimeID
        }
    )
    $successIndexes = @()
    $successTimes = @()
    $capacityIndexes = @()

    for ($index = 0; $index -lt $runtime.Count; $index++) {
        $record = $runtime[$index]
        if ($record.msg -notin @("flow.closed", "flow.rejected", "metrics.snapshot")) {
            continue
        }

        if (-not $record.PSObject.Properties["time"]) {
            return
        }

        if ([DateTimeOffset]$record.time -le $Baseline.Time) {
            continue
        }

        if (
            $record.msg -ceq "flow.closed" -and
            $record.protocol -ceq "tcp" -and
            $record.outcome -ceq "success"
        ) {
            $successIndexes += $index
            $successTimes += [DateTimeOffset]$record.time
        } elseif (
            $record.msg -ceq "flow.rejected" -and
            $record.protocol -ceq "tcp" -and
            $record.reason -ceq "capacity"
        ) {
            $capacityIndexes += $index
        }
    }

    if ($successIndexes.Count -ne 2) {
        return
    }

    $saturationSnapshot = Get-CapacitySaturationSnapshot `
        -Runtime $runtime `
        -Baseline $Baseline `
        -PrimaryTCPClosedTime $successTimes[0]

    if ($null -eq $saturationSnapshot) {
        return
    }

    $saturationIndex = [Array]::IndexOf($runtime, $saturationSnapshot)
    if ($saturationIndex -lt 0) {
        return
    }

    $saturationRejections = @(
        $capacityIndexes | Where-Object { $_ -lt $saturationIndex }
    )
    $readmissionRetries = @(
        $capacityIndexes | Where-Object { $_ -gt $saturationIndex }
    )

    if (
        $saturationRejections.Count -ne 1 -or
        $readmissionRetries.Count -ge $script:TCPAdmissionMaxAttempts -or
        @($readmissionRetries | Where-Object {
            $_ -ge $successIndexes[1]
        }).Count -gt 0
    ) {
        return
    }
    $expectedRequests = $Baseline.TCPRequests + 3 + $readmissionRetries.Count
    $expectedRejections = $Baseline.TCPRejected + 1 + $readmissionRetries.Count
    $snapshots = @(
        $runtime | Where-Object {
            $_.msg -ceq "metrics.snapshot" -and
            $_.trigger -ceq "periodic" -and
            [DateTimeOffset]$_.time -gt $successTimes[1] -and
            (Get-CapacityMetric -Snapshot $_ -Protocol "tcp" -Name "active") -eq 0 -and
            (Get-CapacityMetric -Snapshot $_ -Protocol "tcp" -Name "requests") -eq $expectedRequests -and
            (Get-CapacityMetric -Snapshot $_ -Protocol "tcp" -Name "rejections" -Reason "capacity") -eq $expectedRejections
        }
    )

    if ($snapshots.Count -eq 0) {
        return
    }

    $snapshot = $snapshots[-1]
    return [PSCustomObject]@{
        Time = [DateTimeOffset]$snapshot.time
        Record = $snapshot
    }
}

function Test-RecoveredFlowReadiness {
    param(
        [object[]]$Records,
        [switch]$RequireCapacity,
        [object]$CapacityBaseline
    )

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

    if ($tcp.Count -lt 2 -or $udp.Count -lt 1) {
        return $false
    }

    if (-not $RequireCapacity) {
        $capacityRejections = @(
            $runtime | Where-Object {
                $_.msg -ceq "flow.rejected" -and
                $_.protocol -ceq "tcp" -and
                $_.reason -ceq "capacity"
            }
        )

        return ($capacityRejections.Count -eq 0)
    }

    $connections = @(
        $Records | Where-Object {
            $_.msg -ceq "vm.connected"
        }
    )

    if ($connections.Count -ne 2) {
        throw "Unexpected runtime connection count."
    }

    if ($tcp.Count -ne 2) {
        return $false
    }

    $tcpCapacityIndexes = @()
    $tcpSuccessIndexes = @()
    $tcpPolicyRejections = @(
        $runtime | Where-Object {
            $_.msg -ceq "flow.rejected" -and
            $_.protocol -ceq "tcp" -and
            $_.reason -ceq "policy"
        }
    )

    for ($index = 0; $index -lt $runtime.Count; $index++) {
        $record = $runtime[$index]

        if (
            $record.msg -ceq "flow.closed" -and
            $record.protocol -ceq "tcp" -and
            $record.outcome -ceq "success"
        ) {
            $tcpSuccessIndexes += $index
        } elseif (
            $record.msg -ceq "flow.rejected" -and
            $record.protocol -ceq "tcp" -and
            $record.reason -ceq "capacity"
        ) {
            $tcpCapacityIndexes += $index
        }
    }

    if (
        $tcpPolicyRejections.Count -ne 0 -or
        $tcpCapacityIndexes.Count -ge $script:TCPAdmissionMaxAttempts
    ) {
        return $false
    }

    foreach ($index in $tcpCapacityIndexes) {
        if (
            $index -ge $tcpSuccessIndexes[1]
        ) {
            return $false
        }
    }

    $previousRuntimeID = $connections[0].'runtime.id'
    $previousRuntime = @(
        $Records | Where-Object {
            $_.PSObject.Properties["runtime.id"] -and
            $_.'runtime.id' -eq $previousRuntimeID
        }
    )

    $capacityRelease = $null
    if ($null -ne $CapacityBaseline) {
        $capacityRelease = Get-CapacityTCPReleaseSnapshot `
            -Records $Records -Baseline $CapacityBaseline
        if ($null -eq $capacityRelease) {
            return $false
        }
    }

    $previousActive = @(
        $previousRuntime | Where-Object {
            $_.msg -ceq "metrics.snapshot" -and
            $_.trigger -ceq "periodic" -and
            (
                $null -eq $capacityRelease -or
                [DateTimeOffset]$_.time -gt $capacityRelease.Time
            ) -and
            (Get-ShutdownFlowCounter -Snapshot $_ -Protocol "tcp" -Name "active") -eq 1 -and
            (Get-ShutdownFlowCounter -Snapshot $_ -Protocol "udp" -Name "active") -eq 1
        }
    )

    $cancelledTCP = @(
        $previousRuntime | Where-Object {
            $_.msg -ceq "flow.closed" -and
            $_.protocol -ceq "tcp" -and
            $_.outcome -ceq "cancelled"
        }
    )

    $cancelledUDP = @(
        $previousRuntime | Where-Object {
            $_.msg -ceq "flow.closed" -and
            $_.protocol -ceq "udp" -and
            $_.outcome -ceq "cancelled"
        }
    )

    if ($previousActive.Count -lt 1 -or $cancelledTCP.Count -lt 1 -or $cancelledUDP.Count -lt 1) {
        return $false
    }

    $firstCancellation = @($cancelledTCP + $cancelledUDP) |
        Sort-Object { [DateTimeOffset]$_.time } |
        Select-Object -First 1
    $activeBeforeCancellation = @(
        $previousActive | Where-Object {
            [DateTimeOffset]$_.time -le [DateTimeOffset]$firstCancellation.time -and
            ([DateTimeOffset]$firstCancellation.time - [DateTimeOffset]$_.time).TotalSeconds -le 15
        }
    )

    return ($activeBeforeCancellation.Count -ge 1)
}

function Get-ShutdownFlowCounter {
    param(
        [object]$Snapshot,
        [string]$Protocol,
        [string]$Name
    )

    $points = @(
        $Snapshot.snapshot.metrics | Where-Object {
            $_.name -ceq "hyperv_connect.flow.$Name" -and
            $_.attributes.protocol -ceq $Protocol
        }
    )

    if ($points.Count -ne 1) {
        throw "Missing or ambiguous $Protocol metric: $Name"
    }

    $value = $points[0].value
    if (
        ($value -isnot [int] -and $value -isnot [long]) -or
        $value -lt 0
    ) {
        throw "Invalid $Protocol metric: $Name"
    }

    return [long]$value
}

function Get-CapacityMetric {
    param(
        [object]$Snapshot,
        [string]$Protocol,
        [string]$Name,
        [string]$Reason
    )

    $points = @(
        $Snapshot.snapshot.metrics | Where-Object {
            $_.name -ceq "hyperv_connect.flow.$Name" -and
            $_.attributes.protocol -ceq $Protocol -and
            (-not $Reason -or $_.attributes.reason -ceq $Reason)
        }
    )

    if ($points.Count -eq 0) {
        return [long]0
    }

    if ($points.Count -ne 1) {
        throw "Missing or ambiguous $Protocol capacity metric: $Name/$Reason"
    }

    $value = $points[0].value
    if (
        ($value -isnot [int] -and $value -isnot [long]) -or
        $value -lt 0
    ) {
        throw "Invalid $Protocol capacity metric: $Name/$Reason"
    }

    return [long]$value
}

function Get-CapacitySnapshot {
    param(
        [object[]]$Records,
        [string]$RuntimeID
    )

    $snapshots = @(
        $Records | Where-Object {
            $_.PSObject.Properties["runtime.id"] -and
            $_.'runtime.id' -eq $RuntimeID -and
            $_.msg -ceq "metrics.snapshot" -and
            $_.trigger -ceq "periodic"
        }
    )

    if ($snapshots.Count -eq 0) {
        return
    }

    $snapshot = $snapshots[-1]
    return [PSCustomObject]@{
        RuntimeID = $RuntimeID
        Time = [DateTimeOffset]$snapshot.time
        TCPActive = Get-CapacityMetric -Snapshot $snapshot -Protocol "tcp" -Name "active"
        UDPActive = Get-CapacityMetric -Snapshot $snapshot -Protocol "udp" -Name "active"
        TCPRequests = Get-CapacityMetric -Snapshot $snapshot -Protocol "tcp" -Name "requests"
        UDPRequests = Get-CapacityMetric -Snapshot $snapshot -Protocol "udp" -Name "requests"
        TCPRejected = Get-CapacityMetric -Snapshot $snapshot -Protocol "tcp" -Name "rejections" -Reason "capacity"
        UDPRejected = Get-CapacityMetric -Snapshot $snapshot -Protocol "udp" -Name "rejections" -Reason "capacity"
        Record = $snapshot
    }
}

function Get-InitialCapacityBaseline {
    param([object[]]$Records)

    $connections = @(
        $Records | Where-Object { $_.msg -ceq "vm.connected" }
    )

    if ($connections.Count -ne 1) {
        return
    }

    $runtimeID = $connections[0].'runtime.id'
    $idle = @(
        $Records | Where-Object {
            $_.PSObject.Properties["runtime.id"] -and
            $_.'runtime.id' -eq $runtimeID -and
            $_.msg -ceq "flow.closed" -and
            $_.protocol -ceq "udp" -and
            $_.outcome -ceq "idle_timeout"
        }
    ) | Select-Object -Last 1

    if ($null -eq $idle) {
        return
    }

    $snapshot = Get-CapacitySnapshot -Records $Records -RuntimeID $runtimeID
    if (
        -not (Test-FreshShutdownSnapshot -Snapshot $snapshot) -or
        $snapshot.Time -le [DateTimeOffset]$idle.time -or
        $snapshot.TCPActive -ne 0 -or
        $snapshot.UDPActive -ne 1
    ) {
        return
    }

    return $snapshot
}

function Assert-CapacityEvidence {
    param(
        [object[]]$Records,
        [object]$Baseline,
        [switch]$RequireFreshSnapshot,
        [switch]$RequireReadmission
    )

    $runtime = @(
        $Records | Where-Object {
            $_.PSObject.Properties["runtime.id"] -and
            $_.'runtime.id' -eq $Baseline.RuntimeID
        }
    )
    $events = @(
        $runtime | Where-Object {
            $_.msg -ceq "flow.rejected" -and
            $_.reason -ceq "capacity" -and
            [DateTimeOffset]$_.time -gt $Baseline.Time
        }
    )

    $udpCapacityEvents = @(
        $events | Where-Object { $_.protocol -ceq "udp" }
    )
    if ($udpCapacityEvents.Count -ne 1) {
        throw "Missing or ambiguous udp capacity rejection evidence."
    }

    $tcpCapacityIndexes = @()
    $tcpSuccessIndexes = @()
    $tcpSuccessTimes = @()
    $tcpPolicyRejections = @(
        $runtime | Where-Object {
            $_.msg -ceq "flow.rejected" -and
            $_.protocol -ceq "tcp" -and
            $_.reason -ceq "policy" -and
            [DateTimeOffset]$_.time -gt $Baseline.Time
        }
    )

    for ($index = 0; $index -lt $runtime.Count; $index++) {
        $record = $runtime[$index]
        if ([DateTimeOffset]$record.time -le $Baseline.Time) {
            continue
        }

        if (
            $record.msg -ceq "flow.closed" -and
            $record.protocol -ceq "tcp" -and
            $record.outcome -ceq "success"
        ) {
            $tcpSuccessIndexes += $index
            $tcpSuccessTimes += [DateTimeOffset]$record.time
        } elseif (
            $record.msg -ceq "flow.rejected" -and
            $record.protocol -ceq "tcp" -and
            $record.reason -ceq "capacity"
        ) {
            $tcpCapacityIndexes += $index
        }
    }

    if ($tcpPolicyRejections.Count -ne 0) {
        throw "Unexpected TCP policy rejection during capacity qualification."
    }

    if ($tcpCapacityIndexes.Count -eq 0) {
        throw "Missing or ambiguous tcp capacity rejection evidence."
    }

    $primaryTCPClosedTime = if ($tcpSuccessTimes.Count -gt 0) {
        $tcpSuccessTimes[0]
    } else {
        [DateTimeOffset]::MaxValue
    }

    $saturationSnapshot = Get-CapacitySaturationSnapshot `
        -Runtime $runtime `
        -Baseline $Baseline `
        -PrimaryTCPClosedTime $primaryTCPClosedTime `
        -RequireFreshSnapshot:$RequireFreshSnapshot

    if ($null -eq $saturationSnapshot) {
        throw "No same-runtime metric snapshot confirms both protocols active after capacity rejection."
    }

    $saturationIndex = [Array]::IndexOf($runtime, $saturationSnapshot)

    if ($saturationIndex -lt 0) {
        throw "Missing or ambiguous tcp capacity rejection evidence."
    }

    $saturationTCPRejections = @(
        $tcpCapacityIndexes | Where-Object { $_ -lt $saturationIndex }
    )
    $readmissionTCPRejections = @(
        $tcpCapacityIndexes | Where-Object { $_ -gt $saturationIndex }
    )

    if (
        $saturationTCPRejections.Count -ne 1 -or
        [DateTimeOffset]$runtime[$saturationTCPRejections[0]].time -gt
            [DateTimeOffset]$saturationSnapshot.time
    ) {
        throw "Missing or ambiguous tcp capacity rejection evidence."
    }

    if (
        [Array]::IndexOf($runtime, $udpCapacityEvents[0]) -ge $saturationIndex -or
        [DateTimeOffset]$udpCapacityEvents[0].time -gt
            [DateTimeOffset]$saturationSnapshot.time
    ) {
        throw "Missing or ambiguous udp capacity rejection evidence."
    }

    if ($readmissionTCPRejections.Count -ge $script:TCPAdmissionMaxAttempts) {
        throw "Too many preliminary TCP readmission rejections."
    }

    if (
        $tcpSuccessIndexes.Count -gt 1 -and
        @($readmissionTCPRejections | Where-Object {
            $_ -ge $tcpSuccessIndexes[1]
        }).Count -gt 0
    ) {
        throw "TCP capacity rejection occurred after successful readmission."
    }

    if ($RequireReadmission) {
        $tcpSuccess = @(
            $runtime | Where-Object {
                $_.msg -ceq "flow.closed" -and
                $_.protocol -ceq "tcp" -and
                $_.outcome -ceq "success" -and
                [DateTimeOffset]$_.time -gt $Baseline.Time
            }
        )
        $udpExpired = @(
            $runtime | Where-Object {
                $_.msg -ceq "flow.closed" -and
                $_.protocol -ceq "udp" -and
                $_.outcome -ceq "idle_timeout" -and
                [DateTimeOffset]$_.time -gt $Baseline.Time
            }
        )
        $udpReadmissionSnapshot = @(
            $runtime | Where-Object {
                $_.msg -ceq "metrics.snapshot" -and
                $_.trigger -ceq "periodic" -and
                [DateTimeOffset]$_.time -gt $Baseline.Time -and
                (Get-CapacityMetric -Snapshot $_ -Protocol "udp" -Name "requests") -ge ($Baseline.UDPRequests + 3)
            }
        )

        if (
            $tcpSuccess.Count -ne 2 -or
            $udpExpired.Count -lt 1 -or
            $udpReadmissionSnapshot.Count -lt 1
        ) {
            throw "Missing TCP or UDP capacity readmission evidence."
        }

        if ($null -eq (Get-CapacityTCPReleaseSnapshot `
            -Records $Records -Baseline $Baseline)) {
            throw "Missing inactive TCP session-release snapshot after readmission."
        }
    }

    Write-Host "[PASS] TCP and UDP capacity rejection and simultaneous active metrics"
}

function Test-CapacityEvidenceReadiness {
    param(
        [object[]]$Records,
        [object]$Baseline
    )

    try {
        Assert-CapacityEvidence `
            -Records $Records `
            -Baseline $Baseline `
            -RequireFreshSnapshot
        return $true
    } catch {
        if ($_.Exception.Message -like "No same-runtime metric snapshot*") {
            return $false
        }

        if ($_.Exception.Message -like "Missing * capacity rejection evidence.") {
            return $false
        }

        throw
    }
}

function Get-ShutdownUDPCounter {
    param(
        [object]$Snapshot,
        [string]$Name
    )

    return Get-ShutdownFlowCounter `
        -Snapshot $Snapshot -Protocol "udp" -Name $Name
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
        TCPActive = Get-ShutdownFlowCounter `
            -Snapshot $latest -Protocol "tcp" -Name "active"
        TCPRequests = Get-ShutdownFlowCounter `
            -Snapshot $latest -Protocol "tcp" -Name "requests"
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

function Test-ShutdownEvidenceInteger {
    param($Value)

    return (
        $Value -is [int] -or
        $Value -is [long] -or
        $Value -is [uint64]
    )
}

function ConvertFrom-ShutdownReceipt {
    param([string]$Line, [string]$Kind)

    $pattern = if ($Kind -ceq "ready") {
        '^SHUTDOWN-READY ([a-f0-9]{32}) ([1-9][0-9]*) ([1-9][0-9]*) ([1-9][0-9]*) ([1-9][0-9]*)$'
    } else {
        '^GUEST-ACCEPTED ([a-f0-9]{32}) ([1-9][0-9]*) ([1-9][0-9]*) ([1-9][0-9]*) ([1-9][0-9]*)$'
    }

    if ($Line -cnotmatch $pattern) {
        throw "Invalid guest $Kind receipt."
    }

    return [PSCustomObject]@{
        Kind = $Kind
        Token = $Matches[1]
        SentDatagrams = [long]$Matches[2]
        ReceivedDatagrams = [long]$Matches[3]
        SentBytes = [long]$Matches[4]
        ReceivedBytes = [long]$Matches[5]
    }
}

function Read-BoundedOperatorReceipt {
    param(
        [string]$Kind,
        [string]$ExpectedToken,
        [System.Diagnostics.Process]$Process,
        [int]$TimeoutSeconds = 300,
        [scriptblock]$InputProvider
    )

    $clock = [System.Diagnostics.Stopwatch]::StartNew()
    $line = New-Object System.Text.StringBuilder

    while ($clock.Elapsed.TotalSeconds -lt $TimeoutSeconds) {
        if ($null -ne $Process -and $Process.HasExited) {
            throw "Host process exited while waiting for guest $Kind receipt."
        }

        if ($null -ne $InputProvider) {
            $provided = & $InputProvider
            if ($null -ne $provided) {
                $receipt = ConvertFrom-ShutdownReceipt -Line ([string]$provided) -Kind $Kind
                if ($receipt.Token -cne $ExpectedToken) {
                    throw "Guest $Kind receipt does not match the current host nonce."
                }
                return $receipt
            }
            Start-Sleep -Milliseconds 10
            continue
        }

        if ([Console]::KeyAvailable) {
            $key = [Console]::ReadKey($true)
            if (
                $key.Key -eq [System.ConsoleKey]::Z -and
                ($key.Modifiers -band [System.ConsoleModifiers]::Control)
            ) {
                throw "Operator receipt input ended before a complete line."
            }
            if ($key.Key -eq [System.ConsoleKey]::Enter) {
                Write-Host ""
                $receipt = ConvertFrom-ShutdownReceipt -Line $line.ToString() -Kind $Kind
                if ($receipt.Token -cne $ExpectedToken) {
                    throw "Guest $Kind receipt does not match the current host nonce."
                }
                return $receipt
            }
            if ($key.Key -eq [System.ConsoleKey]::Backspace) {
                if ($line.Length -gt 0) {
                    $line.Length = $line.Length - 1
                    Write-Host "`b `b" -NoNewline
                }
            } elseif (-not [char]::IsControl($key.KeyChar)) {
                [void]$line.Append($key.KeyChar)
                Write-Host $key.KeyChar -NoNewline
            }
        } else {
            Start-Sleep -Milliseconds 100
        }
    }

    throw "Timed out waiting for guest $Kind receipt."
}

function Test-ShutdownFlowReadiness {
    param(
        [object[]]$Records,
        [object]$Baseline,
        [DateTimeOffset]$AuthorizedAfter,
        [object]$GuestReceipt
    )

    if (
        $null -eq $GuestReceipt -or
        $GuestReceipt.Kind -cne "ready" -or
        $GuestReceipt.Token -notmatch '^[a-f0-9]{32}$' -or
        $GuestReceipt.SentDatagrams -ne 1 -or
        $GuestReceipt.ReceivedDatagrams -ne 1
    ) {
        return $false
    }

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
        $latest.Requests -le $Baseline.Requests
    ) {
        return $false
    }

    return (
        $latest.Active -eq 1 -and
        $latest.TCPActive -eq 1 -and
        $latest.Requests -eq ($Baseline.Requests + 1) -and
        $latest.TCPRequests -eq ($Baseline.TCPRequests + 1)
    )
}

function Assert-ShutdownProbeEvidence {
    param(
        [object[]]$Records,
        [object]$Baseline,
        [object]$GuestReady,
        [object]$GuestCompletion
    )

    $baselineIndex = -1
    $shutdownIndex = -1
    $closedTCP = @()
    $closedUDP = @()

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
                (Get-ShutdownUDPCounter -Snapshot $record -Name "requests") -ne $Baseline.Requests -or
                (Get-ShutdownFlowCounter -Snapshot $record -Protocol "tcp" -Name "active") -ne 0 -or
                (Get-ShutdownFlowCounter -Snapshot $record -Protocol "tcp" -Name "requests") -ne $Baseline.TCPRequests
            ) {
                throw "Shutdown metric baseline mismatch."
            }

            $baselineIndex = $index
        }

        if ($baselineIndex -ge 0 -and $record.msg -ceq "flow.closed") {
            if ($record.protocol -ceq "tcp") {
                $closedTCP += [PSCustomObject]@{
                    Index = $index
                    Record = $record
                }
            } elseif ($record.protocol -ceq "udp") {
                $closedUDP += [PSCustomObject]@{
                    Index = $index
                    Record = $record
                }
            }
        }
    }

    if (
        $baselineIndex -lt 0 -or
        $shutdownIndex -le $baselineIndex -or
        $closedTCP.Count -ne 1 -or
        $closedUDP.Count -ne 1
    ) {
        throw "Unexpected shutdown TCP or UDP flow lifecycle."
    }

    $tcpFlow = $closedTCP[0]
    $udpFlow = $closedUDP[0]

    if (
        $null -eq $GuestReady -or
        $GuestReady.Kind -cne "ready" -or
        $null -eq $GuestCompletion -or
        $GuestCompletion.Kind -cne "complete" -or
        $GuestReady.Token -cne $GuestCompletion.Token -or
        $GuestReady.SentDatagrams -ne 1 -or
        $GuestReady.ReceivedDatagrams -ne 1 -or
        $GuestCompletion.SentDatagrams -lt $GuestReady.SentDatagrams -or
        $GuestCompletion.ReceivedDatagrams -lt $GuestReady.ReceivedDatagrams -or
        $GuestCompletion.SentBytes -lt $GuestReady.SentBytes -or
        $GuestCompletion.ReceivedBytes -lt $GuestReady.ReceivedBytes
    ) {
        throw "Missing or inconsistent guest-origin shutdown receipts."
    }

    if (
        $tcpFlow.Index -le $shutdownIndex -or
        $tcpFlow.Record.outcome -cne "cancelled" -or
        $udpFlow.Index -le $shutdownIndex -or
        $udpFlow.Record.outcome -cne "cancelled"
    ) {
        throw "TCP or UDP probe did not terminate during host shutdown."
    }

    foreach ($field in @("sent_datagrams", "received_datagrams", "sent_bytes", "received_bytes")) {
        if (-not (Test-ShutdownEvidenceInteger $udpFlow.Record.$field) -or $udpFlow.Record.$field -le 0) {
            throw "Invalid shutdown UDP transfer evidence: $field"
        }
    }

    $final = Get-ShutdownUDPSnapshot `
        -Records $Records -Trigger "shutdown"

    if ($udpFlow.Record.received_datagrams -gt $udpFlow.Record.sent_datagrams) {
        throw "Shutdown UDP receive count exceeds sent count."
    }

    foreach ($pair in @(
        @{ Host = [long]$udpFlow.Record.sent_datagrams; Guest = $GuestCompletion.SentDatagrams; Name = "sent datagrams" }
        @{ Host = [long]$udpFlow.Record.received_datagrams; Guest = $GuestCompletion.ReceivedDatagrams; Name = "received datagrams" }
    )) {
        if (
            $pair.Host -lt [Math]::Max(0, ($pair.Guest - 1)) -or
            $pair.Host -gt ($pair.Guest + 1)
        ) {
            throw "Shutdown UDP $($pair.Name) do not match guest completion evidence."
        }
    }
    foreach ($pair in @(
        @{ Host = [long]$udpFlow.Record.sent_bytes; Guest = $GuestCompletion.SentBytes; Name = "sent bytes" }
        @{ Host = [long]$udpFlow.Record.received_bytes; Guest = $GuestCompletion.ReceivedBytes; Name = "received bytes" }
    )) {
        if ([Math]::Abs($pair.Host - $pair.Guest) -gt 4096) {
            throw "Shutdown UDP $($pair.Name) do not match guest completion evidence."
        }
    }

    if (
        $null -eq $final -or
        $final.RuntimeID -ne $Baseline.RuntimeID -or
        $final.Time -lt $Baseline.Time -or
        $final.Active -ne 0 -or
        $final.TCPActive -ne 0 -or
        $final.Requests -ne ($Baseline.Requests + 1) -or
        $final.TCPRequests -ne ($Baseline.TCPRequests + 1)
    ) {
        throw "Unexpected final TCP or UDP shutdown counters."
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
                    Test-InitialFlowReadiness `
                        -Records $records `
                        -RequireCapacity:$RequireCapacity
                )
            }

        Write-Host ""

        if ($RequireCapacity) {
            $capacityBaselineState = @{ Snapshot = $null }

            Wait-AcceptanceCondition `
                -Description "Fresh forwarding capacity baseline after initial probes" `
                -Process $observer `
                -TimeoutSeconds 30 `
                -Condition {
                    $records = @(Read-LiveHostEvidence -Path $HostLog)
                    $snapshot = Get-InitialCapacityBaseline -Records $records
                    if ($null -eq $snapshot) {
                        return $false
                    }

                    $capacityBaselineState.Snapshot = $snapshot
                    return $true
                }

            $capacityBaseline = $capacityBaselineState.Snapshot

            Wait-AcceptanceCondition `
                -Description "Same-runtime TCP and UDP capacity rejection evidence" `
                -Process $observer `
                -TimeoutSeconds 90 `
                -Condition {
                    $records = @(Read-LiveHostEvidence -Path $HostLog)
                    return Test-CapacityEvidenceReadiness `
                        -Records $records `
                        -Baseline $capacityBaseline
                }
        }

        Wait-AcceptanceCondition `
            -Description "Recovered TCP and completed UDP flow evidence" `
            -Process $observer `
            -TimeoutSeconds 600 `
            -Condition {
                $records = @(Read-LiveHostEvidence -Path $HostLog)

                return (
                    Test-RecoveredFlowReadiness `
                        -Records $records `
                        -RequireCapacity:$RequireCapacity `
                        -CapacityBaseline $(if ($RequireCapacity) { $capacityBaseline } else { $null })
                )
            }

        $shutdownState = @{ Baseline = $null }

        Wait-AcceptanceCondition `
            -Description "Inactive TCP and UDP shutdown baseline" `
            -Process $observer `
            -TimeoutSeconds 90 `
            -Condition {
                $records = @(Read-LiveHostEvidence -Path $HostLog)

                Assert-ShutdownRuntimeAvailable -Records $records

                $snapshot = Get-ShutdownUDPSnapshot -Records $records

                if (
                    -not (Test-FreshShutdownSnapshot -Snapshot $snapshot) -or
                    $snapshot.Active -ne 0 -or
                    $snapshot.TCPActive -ne 0 -or
                    $snapshot.Requests -lt 1
                ) {
                    return $false
                }

                $shutdownState.Baseline = $snapshot

                return $true
            }

        $shutdownBaseline = $shutdownState.Baseline
        $shutdownToken = [Guid]::NewGuid().ToString("N")

        Write-Host ""
        Write-Host "[READY] Fresh inactive TCP and UDP shutdown baseline captured."
        Write-Host "Copy this nonce into the guest when it requests shutdown authorization: $shutdownToken"
        Write-Host "UDP baseline requests: $($shutdownBaseline.Requests)"
        Write-Host "TCP baseline requests: $($shutdownBaseline.TCPRequests)"
        Write-Host "Waiting up to 300 seconds for the guest's validated-flow readiness receipt."
        Write-Host "Paste the complete SHUTDOWN-READY receipt from the guest window now."

        $guestReady = Read-BoundedOperatorReceipt `
            -Kind "ready" `
            -ExpectedToken $shutdownToken `
            -Process $observer `
            -TimeoutSeconds 300
        $shutdownAuthorizedAfter = [DateTimeOffset]::UtcNow

        Write-Host "[PASS] Guest readiness receipt accepted; waiting up to 30 seconds for same-runtime active TCP and UDP evidence."

        Wait-AcceptanceCondition `
            -Description "Correlated active TCP and UDP shutdown flows" `
            -Process $observer `
            -TimeoutSeconds 30 `
            -Condition {
                $records = @(Read-LiveHostEvidence -Path $HostLog)

                return (
                    Test-ShutdownFlowReadiness `
                        -Records $records `
                        -Baseline $shutdownBaseline `
                        -AuthorizedAfter $shutdownAuthorizedAfter `
                        -GuestReceipt $guestReady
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

        Write-Host "Paste the GUEST-ACCEPTED completion receipt from the guest window (300-second limit)."
        $guestCompletion = Read-BoundedOperatorReceipt `
            -Kind "complete" `
            -ExpectedToken $shutdownToken `
            -TimeoutSeconds 300

        foreach ($path in @($HostLog, $HostFileLog)) {
            $records = @(Read-LiveHostEvidence -Path $path)

            if ($RequireCapacity) {
                Assert-CapacityEvidence `
                    -Records $records `
                    -Baseline $capacityBaseline `
                    -RequireReadmission
            }

            Assert-ShutdownProbeEvidence `
                -Records $records `
                -Baseline $shutdownBaseline `
                -GuestReady $guestReady `
                -GuestCompletion $guestCompletion

            Write-Host "[PASS] Correlated shutdown TCP and UDP evidence: $path"
        }

        Write-Host ""
        Write-Host "PASS: Host and guest shutdown acceptance evidence completed."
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
