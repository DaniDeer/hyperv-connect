$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

$revision = "0123456789abcdef0123456789abcdef01234567"

. "$PSScriptRoot/run-host.ps1" `
    -ConfigPath "config.test.yaml" `
    -ExpectedRevision $revision

$script:Passed = 0

function Assert-Throws {
    param(
        [scriptblock]$Action,
        [string]$Expected
    )

    try {
        & $Action | Out-Null
    } catch {
        if ($_.Exception.Message -notlike "*$Expected*") {
            throw
        }

        return
    }

    throw "Expected failure was not raised: $Expected"
}

function Test-Case {
    param(
        [string]$Name,
        [scriptblock]$Action
    )

    & $Action | Out-Null

    $script:Passed++

    Write-Host "[PASS] $Name"
}

$root = Join-Path (
    [System.IO.Path]::GetTempPath()
) "hyperv-connect-host-test-$([Guid]::NewGuid().ToString('N'))"

$null = New-Item -ItemType Directory -Path $root

Push-Location $root

try {
    Test-Case "Valid local filename" {
        Assert-LocalFilename -Name "host-managed.jsonl"
    }

    foreach ($name in @(
        "../host.exe"
        "..\host.exe"
        "C:\host.exe"
        "host&command.exe"
        "host file.exe"
        "host.exe."
        "NUL"
        "CON.txt"
        "COM1.log"
        "LPT1.log"
    )) {
        Test-Case "Reject unsafe filename: $name" {
            Assert-Throws {
                Assert-LocalFilename -Name $name
            } "Expected a safe local filename"
        }
    }

    Test-Case "Fresh evidence path" {
        Assert-FreshPath -Path "new.tap"
    }

    Set-Content -LiteralPath "existing.tap" -Value "evidence"

    Test-Case "Reject existing evidence" {
        Assert-Throws {
            Assert-FreshPath -Path "existing.tap"
        } "Acceptance artifact already exists"
    }

    $hash = "a" * 64

    Test-Case "Valid checksum manifest" {
        Set-Content -LiteralPath "SHA256SUMS" -Value @(
            "$hash  host.exe"
            "$hash *guest.sh"
        )

        $result = Read-AcceptanceManifest -Path "SHA256SUMS"

        if (
            $result.Count -ne 2 -or
            $result["host.exe"] -ne $hash -or
            $result["guest.sh"] -ne $hash
        ) {
            throw "Unexpected manifest contents."
        }
    }

    Test-Case "Reject malformed checksum" {
        Set-Content -LiteralPath "SHA256SUMS" `
            -Value "invalid  host.exe"

        Assert-Throws {
            Read-AcceptanceManifest -Path "SHA256SUMS"
        } "Invalid acceptance checksum manifest"
    }

    Test-Case "Reject duplicate manifest entry" {
        Set-Content -LiteralPath "SHA256SUMS" -Value @(
            "$hash  host.exe"
            "$hash  HOST.exe"
        )

        Assert-Throws {
            Read-AcceptanceManifest -Path "SHA256SUMS"
        } "Duplicate acceptance manifest entry"
    }

    Test-Case "Reject manifest path traversal" {
        Set-Content -LiteralPath "SHA256SUMS" `
            -Value "$hash  ../host.exe"

        Assert-Throws {
            Read-AcceptanceManifest -Path "SHA256SUMS"
        } "Expected a safe local filename"
    }

    Test-Case "Reject empty manifest" {
        [System.IO.File]::WriteAllText(
            (Join-Path $root "SHA256SUMS"),
            ""
        )

        Assert-Throws {
            Read-AcceptanceManifest -Path "SHA256SUMS"
        } "Empty acceptance checksum manifest"
    }

    Test-Case "Reject incomplete manifest" {
        Assert-Throws {
            Assert-AcceptanceIntegrity -Hashes @{}
        } "Missing required manifest entry"
    }

    Test-Case "Valid source revision" {
        Set-Content -LiteralPath "build-info.txt" -Value @(
            "Source revision: $revision"
            "Source state: clean"
        )

        Assert-SourceRevision -Revision $revision
    }

    Test-Case "Reject abbreviated source revision" {
        Assert-Throws {
            Assert-SourceRevision -Revision "0123456"
        } "Expected a complete Git commit SHA"
    }

    Test-Case "Reject unexpected source revision" {
        Assert-Throws {
            Assert-SourceRevision -Revision ("b" * 40)
        } "Unexpected acceptance source revision"
    }

    Test-Case "Reject dirty source metadata" {
        Set-Content -LiteralPath "build-info.txt" -Value @(
            "Source revision: $revision"
            "Source state: dirty"
        )

        Assert-Throws {
            Assert-SourceRevision -Revision $revision
        } "Acceptance package source was not clean"
    }

    Test-Case "Reject duplicate source revision" {
        Set-Content -LiteralPath "build-info.txt" -Value @(
            "Source revision: $revision"
            "Source revision: $revision"
            "Source state: clean"
        )

        Assert-Throws {
            Assert-SourceRevision -Revision $revision
        } "Unexpected acceptance source revision"
    }

    $report = @(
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

    Test-Case "Valid regression report" {
        Set-Content -LiteralPath "regression.tap" -Value $report

        Assert-RegressionReport -Path "regression.tap"
    }

    Test-Case "Reject incomplete regression report" {
        Set-Content -LiteralPath "regression.tap" `
            -Value $report[0..10]

        Assert-Throws {
            Assert-RegressionReport -Path "regression.tap"
        } "Incomplete host regression report"
    }

    Test-Case "Reject failed regression check" {
        $invalid = $report.Clone()
        $invalid[7] = "not ok 7 - Windows regression suite"

        Set-Content -LiteralPath "regression.tap" -Value $invalid

        Assert-Throws {
            Assert-RegressionReport -Path "regression.tap"
        } "Unexpected host regression evidence"
    }

    Test-Case "Reject skipped required regression" {
        $invalid = $report.Clone()
        $invalid[7] += " # SKIP"

        Set-Content -LiteralPath "regression.tap" -Value $invalid

        Assert-Throws {
            Assert-RegressionReport -Path "regression.tap"
        } "Unexpected host regression evidence"
    }

    Test-Case "Reject incorrect regression plan" {
        $invalid = $report.Clone()
        $invalid[11] = "1..9"

        Set-Content -LiteralPath "regression.tap" -Value $invalid

        Assert-Throws {
            Assert-RegressionReport -Path "regression.tap"
        } "Unexpected host regression evidence"
    }

    Write-Host ""
    $package = Join-Path $root "package"
    $null = New-Item -ItemType Directory -Path $package

    Push-Location $package

    try {
        $packageHashes = @{}

        foreach ($name in Get-RequiredAcceptanceArtifacts) {
            Set-Content -LiteralPath $name `
                -Value "Synthetic acceptance artifact: $name"

            $packageHashes[$name] = (
                Get-FileHash -LiteralPath $name -Algorithm SHA256
            ).Hash
        }

        Test-Case "Complete package integrity" {
            Assert-AcceptanceIntegrity -Hashes $packageHashes
        }

        $target = "hyperv-connect-host.exe"
        $original = [System.IO.File]::ReadAllBytes(
            (Join-Path $package $target)
        )

        Test-Case "Reject missing package artifact" {
            Remove-Item -LiteralPath $target

            try {
                Assert-Throws {
                    Assert-AcceptanceIntegrity -Hashes $packageHashes
                } "Missing acceptance artifact"
            } finally {
                [System.IO.File]::WriteAllBytes(
                    (Join-Path $package $target),
                    $original
                )
            }
        }

        Test-Case "Reject modified package artifact" {
            Add-Content -LiteralPath $target -Value "Modified"

            try {
                Assert-Throws {
                    Assert-AcceptanceIntegrity -Hashes $packageHashes
                } "Acceptance checksum mismatch"
            } finally {
                [System.IO.File]::WriteAllBytes(
                    (Join-Path $package $target),
                    $original
                )
            }
        }

        Test-Case "Reject incorrect expected hash" {
            $invalid = $packageHashes.Clone()
            $invalid[$target] = "0" * 64

            Assert-Throws {
                Assert-AcceptanceIntegrity -Hashes $invalid
            } "Acceptance checksum mismatch"
        }

        Test-Case "Reject missing required checksum" {
            $invalid = $packageHashes.Clone()
            $invalid.Remove($target)

            Assert-Throws {
                Assert-AcceptanceIntegrity -Hashes $invalid
            } "Missing required manifest entry"
        }

        Test-Case "Reject missing additional artifact" {
            $invalid = $packageHashes.Clone()
            $invalid["missing.txt"] = "0" * 64

            Assert-Throws {
                Assert-AcceptanceIntegrity -Hashes $invalid
            } "Missing acceptance artifact"
        }
    } finally {
        Pop-Location
    }

    Write-Host ""
    $livePath = Join-Path $root "live.log"
    $encoding = New-Object System.Text.UTF8Encoding($false)

    Test-Case "Missing live evidence is not ready" {
        $records = @(Read-LiveHostEvidence -Path $livePath)

        if ($records.Count -ne 0) {
            throw "Unexpected live evidence."
        }
    }

    Test-Case "Empty live evidence is not ready" {
        [System.IO.File]::WriteAllText(
            $livePath,
            "",
            $encoding
        )

        $records = @(Read-LiveHostEvidence -Path $livePath)

        if ($records.Count -ne 0) {
            throw "Unexpected live evidence."
        }
    }

    Test-Case "Complete live JSON records" {
        [System.IO.File]::WriteAllText(
            $livePath,
            "{`"msg`":`"host.started`"}`n" +
            "{`"msg`":`"host.waiting`"}`n",
            $encoding
        )

        $records = @(Read-LiveHostEvidence -Path $livePath)

        if (
            $records.Count -ne 2 -or
            $records[0].msg -ne "host.started" -or
            $records[1].msg -ne "host.waiting"
        ) {
            throw "Unexpected live evidence records."
        }
    }

    Test-Case "Incomplete trailing JSON is deferred" {
        [System.IO.File]::WriteAllText(
            $livePath,
            "{`"msg`":`"host.started`"}`n" +
            "{`"msg`":",
            $encoding
        )

        $records = @(Read-LiveHostEvidence -Path $livePath)

        if (
            $records.Count -ne 1 -or
            $records[0].msg -ne "host.started"
        ) {
            throw "Unexpected incomplete-record handling."
        }
    }

    Test-Case "Completed trailing JSON becomes visible" {
        [System.IO.File]::AppendAllText(
            $livePath,
            "`"host.waiting`"}`n",
            $encoding
        )

        $records = @(Read-LiveHostEvidence -Path $livePath)

        if (
            $records.Count -ne 2 -or
            $records[1].msg -ne "host.waiting"
        ) {
            throw "Completed record was not observed."
        }
    }

    Test-Case "Reject malformed complete JSON" {
        [System.IO.File]::WriteAllText(
            $livePath,
            "{invalid}`n",
            $encoding
        )

        Assert-Throws {
            Read-LiveHostEvidence -Path $livePath
        } "Invalid live acceptance evidence JSON"
    }

    Test-Case "Reject empty complete record" {
        [System.IO.File]::WriteAllText(
            $livePath,
            "`n",
            $encoding
        )

        Assert-Throws {
            Read-LiveHostEvidence -Path $livePath
        } "Invalid live acceptance evidence record"
    }

    Write-Host ""
    $initial = @(
        [PSCustomObject]@{
            msg = "vm.connected"
            'runtime.id' = 1
        }
        [PSCustomObject]@{
            msg = "flow.closed"
            'runtime.id' = 1
            protocol = "tcp"
            outcome = "success"
        }
        [PSCustomObject]@{
            msg = "flow.closed"
            'runtime.id' = 1
            protocol = "tcp"
            outcome = "success"
        }
        [PSCustomObject]@{
            msg = "flow.closed"
            'runtime.id' = 1
            protocol = "udp"
            outcome = "idle_timeout"
            sent_datagrams = 3
            received_datagrams = 3
        }
        [PSCustomObject]@{
            msg = "flow.rejected"
            'runtime.id' = 1
            protocol = "tcp"
            reason = "policy"
        }
        [PSCustomObject]@{
            msg = "flow.rejected"
            'runtime.id' = 1
            protocol = "udp"
            reason = "policy"
        }
    )

    Test-Case "Complete initial flow readiness" {
        if (-not (Test-InitialFlowReadiness -Records $initial)) {
            throw "Initial readiness not recognized."
        }
    }

    Test-Case "Reject missing initial TCP flow" {
        $records = @($initial[0, 1, 3, 4, 5])

        if (Test-InitialFlowReadiness -Records $records) {
            throw "Incomplete TCP evidence accepted."
        }
    }

    Test-Case "Reject missing initial UDP idle evidence" {
        $records = @($initial[0, 1, 2, 4, 5])

        if (Test-InitialFlowReadiness -Records $records) {
            throw "Missing UDP idle evidence accepted."
        }
    }

    Test-Case "Reject missing initial policy evidence" {
        $records = @($initial[0..4])

        if (Test-InitialFlowReadiness -Records $records) {
            throw "Incomplete policy evidence accepted."
        }
    }

    $initialCapacityWait = @(
        $initial[0]
        $initial[1]
        [PSCustomObject]@{
            msg = "flow.rejected"
            'runtime.id' = 1
            protocol = "tcp"
            reason = "capacity"
        }
        $initial[2]
        $initial[3]
        $initial[4]
        $initial[5]
    )

    Test-Case "Allow bounded initial TCP slot wait only in capacity mode" {
        if (-not (Test-InitialFlowReadiness `
            -Records $initialCapacityWait -RequireCapacity)) {
            throw "Successful TCP admission after session release was rejected."
        }

        if (Test-InitialFlowReadiness -Records $initialCapacityWait) {
            throw "Preliminary capacity rejection was accepted in standard mode."
        }
    }

    Test-Case "Accept delayed first TCP completion during capacity readmission" {
        $records = @(
            $initial[0]
            $initialCapacityWait[2]
            $initial[1]
            $initial[2]
            $initial[3]
            $initial[4]
            $initial[5]
        )

        if (-not (Test-InitialFlowReadiness -Records $records -RequireCapacity)) {
            throw "Concurrent TCP completion ordering rejected valid capacity evidence."
        }

        if (Test-InitialFlowReadiness -Records $records) {
            throw "Concurrent capacity rejection passed standard acceptance."
        }
    }

    Test-Case "Reject early TCP capacity rejection without two successful completions" {
        $records = @(
            $initial[0]
            $initialCapacityWait[2]
            $initial[1]
            $initial[3]
            $initial[4]
            $initial[5]
        )

        if (Test-InitialFlowReadiness -Records $records -RequireCapacity) {
            throw "Incomplete TCP evidence was accepted after early rejection."
        }
    }

    Test-Case "Reject initial TCP readmission without eventual success" {
        $records = @(
            $initial[0]
            $initial[1]
            $initialCapacityWait[2]
            $initial[3]
            $initial[4]
            $initial[5]
        )

        if (Test-InitialFlowReadiness -Records $records -RequireCapacity) {
            throw "A failed authorized TCP probe was treated as successful."
        }
    }

    Test-Case "Reject excess initial TCP release attempts" {
        $records = @($initial[0], $initial[1])
        for ($attempt = 0; $attempt -lt $script:TCPAdmissionMaxAttempts; $attempt++) {
            $records += [PSCustomObject]@{
                msg = "flow.rejected"
                'runtime.id' = 1
                protocol = "tcp"
                reason = "capacity"
            }
        }
        $records += @($initial[2], $initial[3], $initial[4], $initial[5])

        if (Test-InitialFlowReadiness -Records $records -RequireCapacity) {
            throw "Unbounded preliminary capacity rejection evidence was accepted."
        }
    }

    $recovered = @(
        $initial

        [PSCustomObject]@{
            msg = "vm.connected"
            'runtime.id' = 2
        }
        [PSCustomObject]@{
            msg = "flow.closed"
            'runtime.id' = 2
            protocol = "tcp"
            outcome = "success"
        }
        [PSCustomObject]@{
            msg = "flow.closed"
            'runtime.id' = 2
            protocol = "tcp"
            outcome = "success"
        }
        [PSCustomObject]@{
            msg = "flow.closed"
            'runtime.id' = 2
            protocol = "udp"
            outcome = "idle_timeout"
            sent_datagrams = 1
            received_datagrams = 1
        }
    )

    Test-Case "Complete recovered flow readiness" {
        if (-not (Test-RecoveredFlowReadiness -Records $recovered)) {
            throw "Recovered readiness not recognized."
        }
    }

    Test-Case "Reject missing runtime recovery" {
        if (Test-RecoveredFlowReadiness -Records $initial) {
            throw "Initial runtime accepted as recovered."
        }
    }

    Test-Case "Reject incomplete recovered UDP flow" {
        $records = @($recovered[0..8])

        if (Test-RecoveredFlowReadiness -Records $records) {
            throw "Incomplete recovered UDP evidence accepted."
        }
    }

    Test-Case "Reject unexpected additional runtime" {
        $records = @(
            $recovered

            [PSCustomObject]@{
                msg = "vm.connected"
                'runtime.id' = 3
            }
        )

        Assert-Throws {
            Test-RecoveredFlowReadiness -Records $records
        } "Unexpected additional runtime connection"
    }

    function New-CapacityTestSnapshot {
        param(
            [DateTimeOffset]$Time,
            [int]$TCPActive = 1,
            [int]$UDPActive = 1,
            [long]$TCPRejected = 1,
            [long]$UDPRejected = 1,
            [long]$TCPRequests = 2,
            [long]$UDPRequests = 2,
            [int]$RuntimeID = 1
        )

        $metrics = @()
        foreach ($protocol in @("tcp", "udp")) {
            $active = if ($protocol -eq "tcp") { $TCPActive } else { $UDPActive }
            $rejected = if ($protocol -eq "tcp") { $TCPRejected } else { $UDPRejected }

            $metrics += [PSCustomObject]@{
                name = "hyperv_connect.flow.active"
                attributes = [PSCustomObject]@{ protocol = $protocol }
                value = $active
            }
            $metrics += [PSCustomObject]@{
                name = "hyperv_connect.flow.rejections"
                attributes = [PSCustomObject]@{
                    protocol = $protocol
                    reason = "capacity"
                }
                value = $rejected
            }
            $requests = if ($protocol -eq "tcp") { $TCPRequests } else { $UDPRequests }
            $metrics += [PSCustomObject]@{
                name = "hyperv_connect.flow.requests"
                attributes = [PSCustomObject]@{ protocol = $protocol }
                value = $requests
            }
        }

        return [PSCustomObject]@{
            msg = "metrics.snapshot"
            'runtime.id' = $RuntimeID
            trigger = "periodic"
            time = $Time.ToString("o")
            snapshot = [PSCustomObject]@{ metrics = $metrics }
        }
    }

    $capacityBaseTime = [DateTimeOffset]::UtcNow.AddSeconds(-24)
    $capacityBaseline = [PSCustomObject]@{
        RuntimeID = "1"
        Time = $capacityBaseTime
        TCPRejected = 0
        UDPRejected = 0
        TCPRequests = 0
        UDPRequests = 0
    }
    $capacityEvents = @(
        [PSCustomObject]@{
            msg = "flow.rejected"
            'runtime.id' = 1
            protocol = "tcp"
            reason = "capacity"
            time = $capacityBaseTime.AddSeconds(2).ToString("o")
        }
        [PSCustomObject]@{
            msg = "flow.rejected"
            'runtime.id' = 1
            protocol = "udp"
            reason = "capacity"
            time = $capacityBaseTime.AddSeconds(3).ToString("o")
        }
    )
    $capacitySnapshot = New-CapacityTestSnapshot `
        -Time $capacityBaseTime.AddSeconds(10)
    $capacityRecords = @($capacityEvents + $capacitySnapshot)

    $initialBaselineRecords = @(
        [PSCustomObject]@{ msg = "vm.connected"; 'runtime.id' = 1 }
        [PSCustomObject]@{
            msg = "flow.closed"
            'runtime.id' = 1
            protocol = "udp"
            outcome = "idle_timeout"
            time = $capacityBaseTime.AddSeconds(2).ToString("o")
        }
        (New-CapacityTestSnapshot `
            -Time $capacityBaseTime.AddSeconds(10) `
            -TCPActive 0 -UDPActive 1 `
            -TCPRequests 5 -UDPRequests 8)
    )

    Test-Case "Capture capacity counters after the initial UDP readmission" {
        $baseline = Get-InitialCapacityBaseline -Records $initialBaselineRecords
        if (
            $null -eq $baseline -or
            $baseline.RuntimeID -ne "1" -or
            $baseline.TCPActive -ne 0 -or
            $baseline.UDPActive -ne 1 -or
            $baseline.UDPRequests -ne 8
        ) {
            throw "Unexpected initial capacity baseline."
        }
    }

    Test-Case "Reject capacity baseline without post-idle snapshot" {
        if (Get-InitialCapacityBaseline -Records @($initialBaselineRecords[0], $initialBaselineRecords[1])) {
            throw "Baseline without a periodic snapshot was accepted."
        }
    }

    Test-Case "Reject capacity baseline from the wrong runtime" {
        $wrongRuntime = @(
            [PSCustomObject]@{ msg = "vm.connected"; 'runtime.id' = 1 }
            $initialBaselineRecords[1]
            (New-CapacityTestSnapshot `
                -Time $capacityBaseTime.AddSeconds(10) `
                -TCPActive 0 -UDPActive 1 -RuntimeID 2)
        )

        if (Get-InitialCapacityBaseline -Records $wrongRuntime) {
            throw "Wrong-runtime capacity baseline accepted."
        }
    }

    Test-Case "Confirm both protocol capacity rejection metrics" {
        Assert-CapacityEvidence `
            -Records $capacityRecords `
            -Baseline $capacityBaseline
    }

    Test-Case "Reject capacity timeout without host events" {
        if (Test-CapacityEvidenceReadiness `
            -Records @($capacitySnapshot) `
            -Baseline $capacityBaseline) {
            throw "Timeout-only capacity evidence accepted."
        }
    }

    foreach ($variant in @(
        @{ Name = "Wrong rejection reason"; Events = @(
            $capacityEvents[0]
            [PSCustomObject]@{
                msg = "flow.rejected"
                'runtime.id' = 1
                protocol = "udp"
                reason = "policy"
                time = $capacityBaseTime.AddSeconds(3).ToString("o")
            }
        ) }
        @{ Name = "Wrong runtime"; Events = @(
            $capacityEvents[0]
            [PSCustomObject]@{
                msg = "flow.rejected"
                'runtime.id' = 2
                protocol = "udp"
                reason = "capacity"
                time = $capacityBaseTime.AddSeconds(3).ToString("o")
            }
        ) }
    )) {
        Test-Case "Reject capacity evidence: $($variant.Name)" {
            if (Test-CapacityEvidenceReadiness `
                -Records @($variant.Events + $capacitySnapshot) `
                -Baseline $capacityBaseline) {
                throw "Invalid capacity evidence accepted."
            }
        }
    }

    Test-Case "Reject capacity snapshot with UDP admission missing" {
        $partial = New-CapacityTestSnapshot `
            -Time $capacityBaseTime.AddSeconds(10) -UDPActive 0

        if (Test-CapacityEvidenceReadiness `
            -Records @($capacityEvents + $partial) `
            -Baseline $capacityBaseline) {
            throw "Single-protocol active snapshot accepted."
        }
    }

    $readmissionRecords = @(
        $capacityEvents
        $capacitySnapshot
        [PSCustomObject]@{
            msg = "flow.closed"
            'runtime.id' = 1
            protocol = "tcp"
            outcome = "success"
            time = $capacityBaseTime.AddSeconds(12).ToString("o")
        }
        [PSCustomObject]@{
            msg = "flow.closed"
            'runtime.id' = 1
            protocol = "tcp"
            outcome = "success"
            time = $capacityBaseTime.AddSeconds(13).ToString("o")
        }
        [PSCustomObject]@{
            msg = "flow.closed"
            'runtime.id' = 1
            protocol = "udp"
            outcome = "idle_timeout"
            time = $capacityBaseTime.AddSeconds(14).ToString("o")
        }
        (New-CapacityTestSnapshot `
            -Time $capacityBaseTime.AddSeconds(15) `
            -UDPRequests 3)
        (New-CapacityTestSnapshot `
            -Time $capacityBaseTime.AddSeconds(16) `
            -TCPActive 0 -UDPActive 1 `
            -TCPRequests 3 -UDPRequests 3)
    )

    Test-Case "Require TCP completion and UDP idle readmission evidence" {
        Assert-CapacityEvidence `
            -Records $readmissionRecords `
            -Baseline $capacityBaseline `
            -RequireReadmission
    }

    Test-Case "Reject capacity readmission without completed flows" {
        Assert-Throws {
            Assert-CapacityEvidence `
                -Records @($capacityEvents + $capacitySnapshot) `
                -Baseline $capacityBaseline `
                -RequireReadmission
        } "Missing TCP or UDP capacity readmission evidence"
    }

    $readmissionCapacityRetry = [PSCustomObject]@{
        msg = "flow.rejected"
        'runtime.id' = 1
        protocol = "tcp"
        reason = "capacity"
        time = $capacityBaseTime.AddSeconds(12.5).ToString("o")
    }

    $readmissionWithRetry = @(
        $capacityEvents
        $capacitySnapshot
        [PSCustomObject]@{
            msg = "flow.closed"
            'runtime.id' = 1
            protocol = "tcp"
            outcome = "success"
            time = $capacityBaseTime.AddSeconds(12).ToString("o")
        }
        $readmissionCapacityRetry
        [PSCustomObject]@{
            msg = "flow.closed"
            'runtime.id' = 1
            protocol = "tcp"
            outcome = "success"
            time = $capacityBaseTime.AddSeconds(13).ToString("o")
        }
        [PSCustomObject]@{
            msg = "flow.closed"
            'runtime.id' = 1
            protocol = "udp"
            outcome = "idle_timeout"
            time = $capacityBaseTime.AddSeconds(14).ToString("o")
        }
        (New-CapacityTestSnapshot `
            -Time $capacityBaseTime.AddSeconds(15) `
            -UDPRequests 3 -TCPRequests 3)
        (New-CapacityTestSnapshot `
            -Time $capacityBaseTime.AddSeconds(16) `
            -TCPActive 0 -UDPActive 1 `
            -TCPRejected 2 -TCPRequests 4 -UDPRequests 3)
    )

    Test-Case "Separate readmission retry from intentional TCP saturation" {
        Assert-CapacityEvidence `
            -Records $readmissionWithRetry `
            -Baseline $capacityBaseline `
            -RequireReadmission
    }

    $readmissionBeforeClose = @(
        $readmissionWithRetry[0..2]
        [PSCustomObject]@{
            msg = "flow.rejected"
            'runtime.id' = 1
            protocol = "tcp"
            reason = "capacity"
            time = $capacityBaseTime.AddSeconds(11.5).ToString("o")
        }
        $readmissionWithRetry[3]
        $readmissionWithRetry[5..($readmissionWithRetry.Count - 1)]
    )

    Test-Case "Accept TCP readmission retry before primary flow completion" {
        Assert-CapacityEvidence `
            -Records $readmissionBeforeClose `
            -Baseline $capacityBaseline `
            -RequireReadmission

        $release = Get-CapacityTCPReleaseSnapshot `
            -Records $readmissionBeforeClose `
            -Baseline $capacityBaseline

        if (
            $null -eq $release -or
            $release.Time -ne $capacityBaseTime.AddSeconds(16)
        ) {
            throw "Release evidence omitted an early readmission retry."
        }
    }

    Test-Case "Reject ambiguous TCP saturation before qualifying snapshot" {
        $records = @(
            $capacityEvents
            [PSCustomObject]@{
                msg = "flow.rejected"
                'runtime.id' = 1
                protocol = "tcp"
                reason = "capacity"
                time = $capacityBaseTime.AddSeconds(4).ToString("o")
            }
            $capacitySnapshot
        )

        Assert-Throws {
            Assert-CapacityEvidence `
                -Records $records `
                -Baseline $capacityBaseline
        } "Missing or ambiguous tcp capacity rejection evidence"
    }

    Test-Case "Require readmission release snapshot for final capacity evidence" {
        $withoutRelease = @(
            $readmissionRecords | Where-Object {
                -not (
                    $_.msg -ceq "metrics.snapshot" -and
                    [DateTimeOffset]$_.time -eq $capacityBaseTime.AddSeconds(16)
                )
            }
        )
        Assert-Throws {
            Assert-CapacityEvidence `
                -Records $withoutRelease `
                -Baseline $capacityBaseline `
                -RequireReadmission
        } "Missing inactive TCP session-release snapshot after readmission"
    }

    Test-Case "Reject preliminary TCP capacity retry as saturation evidence" {
        $preliminaryOnly = @(
            $capacityEvents[1]
            $capacitySnapshot
            [PSCustomObject]@{
                msg = "flow.closed"
                'runtime.id' = 1
                protocol = "tcp"
                outcome = "success"
                time = $capacityBaseTime.AddSeconds(12).ToString("o")
            }
            $readmissionCapacityRetry
            [PSCustomObject]@{
                msg = "flow.closed"
                'runtime.id' = 1
                protocol = "tcp"
                outcome = "success"
                time = $capacityBaseTime.AddSeconds(13).ToString("o")
            }
        )

        Assert-Throws {
            Assert-CapacityEvidence `
                -Records $preliminaryOnly `
                -Baseline $capacityBaseline `
                -RequireReadmission
        } "Missing or ambiguous tcp capacity rejection evidence"
    }

    Test-Case "Reject TCP capacity rejection after readmission success" {
        $lateReject = [PSCustomObject]@{
            msg = "flow.rejected"
            'runtime.id' = 1
            protocol = "tcp"
            reason = "capacity"
            time = $capacityBaseTime.AddSeconds(14).ToString("o")
        }
        $records = @(
            $capacityEvents
            $capacitySnapshot
            [PSCustomObject]@{
                msg = "flow.closed"
                'runtime.id' = 1
                protocol = "tcp"
                outcome = "success"
                time = $capacityBaseTime.AddSeconds(12).ToString("o")
            }
            [PSCustomObject]@{
                msg = "flow.closed"
                'runtime.id' = 1
                protocol = "tcp"
                outcome = "success"
                time = $capacityBaseTime.AddSeconds(13).ToString("o")
            }
            $lateReject
        )

        Assert-Throws {
            Assert-CapacityEvidence `
                -Records $records `
                -Baseline $capacityBaseline `
                -RequireReadmission
        } "TCP capacity rejection occurred after successful readmission"
    }

    Test-Case "Require fresh inactive host evidence after TCP readmission" {
        $release = Get-CapacityTCPReleaseSnapshot `
            -Records $readmissionRecords -Baseline $capacityBaseline
        if (
            $null -eq $release -or
            $release.Time -ne $capacityBaseTime.AddSeconds(16)
        ) {
            throw "Post-readmission inactive TCP evidence was not recognized."
        }

        $withoutRelease = @(
            $readmissionRecords | Where-Object {
                -not (
                    $_.msg -ceq "metrics.snapshot" -and
                    [DateTimeOffset]$_.time -eq $capacityBaseTime.AddSeconds(16)
                )
            }
        )
        if (Get-CapacityTCPReleaseSnapshot `
            -Records $withoutRelease -Baseline $capacityBaseline) {
            throw "Missing session-release evidence was accepted."
        }
    }

    Test-Case "Reject an inactive TCP snapshot with stale request counters" {
        $staleCounters = @(
            $readmissionRecords | Where-Object {
                -not (
                    $_.msg -ceq "metrics.snapshot" -and
                    [DateTimeOffset]$_.time -eq $capacityBaseTime.AddSeconds(16)
                )
            }
            (New-CapacityTestSnapshot `
                -Time $capacityBaseTime.AddSeconds(16) `
                -TCPActive 0 -UDPActive 1 `
                -TCPRequests 2 -UDPRequests 3)
        )
        if (Get-CapacityTCPReleaseSnapshot `
            -Records $staleCounters -Baseline $capacityBaseline) {
            throw "Inactive snapshot without readmission counters was accepted."
        }
    }

    Test-Case "Reject policy denial during TCP readmission" {
        $policyRejection = [PSCustomObject]@{
            msg = "flow.rejected"
            'runtime.id' = 1
            protocol = "tcp"
            reason = "policy"
            time = $capacityBaseTime.AddSeconds(12.5).ToString("o")
        }
        $records = @(
            $capacityEvents
            $capacitySnapshot
            [PSCustomObject]@{
                msg = "flow.closed"
                'runtime.id' = 1
                protocol = "tcp"
                outcome = "success"
                time = $capacityBaseTime.AddSeconds(12).ToString("o")
            }
            $policyRejection
            [PSCustomObject]@{
                msg = "flow.closed"
                'runtime.id' = 1
                protocol = "tcp"
                outcome = "success"
                time = $capacityBaseTime.AddSeconds(13).ToString("o")
            }
        )

        Assert-Throws {
            Assert-CapacityEvidence `
                -Records $records `
                -Baseline $capacityBaseline `
                -RequireReadmission
        } "Unexpected TCP policy rejection during capacity qualification"
    }

    Test-Case "Reject stale capacity snapshot" {
        $stale = New-CapacityTestSnapshot `
            -Time $capacityBaseTime.AddSeconds(1)

        if (Test-CapacityEvidenceReadiness `
            -Records @($capacityEvents + $stale) `
            -Baseline $capacityBaseline) {
            throw "Stale capacity snapshot accepted."
        }
    }

    $recoveryActiveTime = $capacityBaseTime.AddSeconds(18)
    $capacityRecovery = @(
        [PSCustomObject]@{ msg = "vm.connected"; 'runtime.id' = 1 }
        $capacityEvents
        $capacitySnapshot
        [PSCustomObject]@{
            msg = "flow.closed"
            'runtime.id' = 1
            protocol = "tcp"
            outcome = "success"
            time = $capacityBaseTime.AddSeconds(12).ToString("o")
        }
        [PSCustomObject]@{
            msg = "flow.closed"
            'runtime.id' = 1
            protocol = "tcp"
            outcome = "success"
            time = $capacityBaseTime.AddSeconds(13).ToString("o")
        }
        [PSCustomObject]@{
            msg = "flow.closed"
            'runtime.id' = 1
            protocol = "udp"
            outcome = "idle_timeout"
            time = $capacityBaseTime.AddSeconds(14).ToString("o")
        }
        (New-CapacityTestSnapshot `
            -Time $capacityBaseTime.AddSeconds(15) `
            -UDPRequests 3 -TCPRequests 3)
        (New-CapacityTestSnapshot `
            -Time $capacityBaseTime.AddSeconds(16) `
            -TCPActive 0 -UDPActive 1 `
            -TCPRequests 3 -UDPRequests 3)
        (New-CapacityTestSnapshot -Time $recoveryActiveTime)
        [PSCustomObject]@{
            msg = "flow.closed"
            'runtime.id' = 1
            protocol = "tcp"
            outcome = "cancelled"
            time = $recoveryActiveTime.AddSeconds(3).ToString("o")
        }
        [PSCustomObject]@{
            msg = "flow.closed"
            'runtime.id' = 1
            protocol = "udp"
            outcome = "cancelled"
            time = $recoveryActiveTime.AddSeconds(3).ToString("o")
        }
        [PSCustomObject]@{ msg = "vm.connected"; 'runtime.id' = 2 }
        [PSCustomObject]@{
            msg = "flow.closed"
            'runtime.id' = 2
            protocol = "tcp"
            outcome = "success"
        }
        [PSCustomObject]@{
            msg = "flow.closed"
            'runtime.id' = 2
            protocol = "tcp"
            outcome = "success"
        }
        [PSCustomObject]@{
            msg = "flow.closed"
            'runtime.id' = 2
            protocol = "udp"
            outcome = "idle_timeout"
            sent_datagrams = 1
            received_datagrams = 1
        }
    )

    $capacityRecoveryWait = @(
        $capacityRecovery[0..13]
        [PSCustomObject]@{
            msg = "flow.rejected"
            'runtime.id' = 2
            protocol = "tcp"
            reason = "capacity"
        }
        $capacityRecovery[14..15]
    )

    Test-Case "Allow recovered TCP slot wait only in capacity mode" {
        if (-not (Test-RecoveredFlowReadiness `
            -Records $capacityRecoveryWait `
            -RequireCapacity `
            -CapacityBaseline $capacityBaseline)) {
            throw "Recovered TCP admission after session release was rejected."
        }

        if (Test-RecoveredFlowReadiness -Records $capacityRecoveryWait) {
            throw "Recovered preliminary capacity rejection passed standard mode."
        }
    }

    Test-Case "Accept delayed recovered TCP completion during capacity readmission" {
        $records = @(
            $capacityRecovery[0..12]
            [PSCustomObject]@{
                msg = "flow.rejected"
                'runtime.id' = 2
                protocol = "tcp"
                reason = "capacity"
            }
            $capacityRecovery[13..15]
        )

        if (-not (Test-RecoveredFlowReadiness `
            -Records $records `
            -RequireCapacity `
            -CapacityBaseline $capacityBaseline)) {
            throw "Concurrent recovered TCP completion ordering was rejected."
        }

        if (Test-RecoveredFlowReadiness -Records $records) {
            throw "Concurrent recovered capacity rejection passed standard acceptance."
        }
    }

    Test-Case "Reject recovered TCP retry without a later successful completion" {
        $records = @(
            $capacityRecovery[0..13]
            [PSCustomObject]@{
                msg = "flow.rejected"
                'runtime.id' = 2
                protocol = "tcp"
                reason = "capacity"
            }
            $capacityRecovery[15]
        )
        if (Test-RecoveredFlowReadiness `
            -Records $records `
            -RequireCapacity `
            -CapacityBaseline $capacityBaseline) {
            throw "Failed recovered TCP retry was treated as successful."
        }
    }

    Test-Case "Reject recovered capacity event after successful admission" {
        $records = @(
            $capacityRecovery
            [PSCustomObject]@{
                msg = "flow.rejected"
                'runtime.id' = 2
                protocol = "tcp"
                reason = "capacity"
            }
        )
        if (Test-RecoveredFlowReadiness `
            -Records $records `
            -RequireCapacity `
            -CapacityBaseline $capacityBaseline) {
            throw "Post-admission capacity rejection was accepted."
        }
    }

    Test-Case "Recover capacity from simultaneously occupied TCP and UDP flows" {
        if (-not (Test-RecoveredFlowReadiness `
            -Records $capacityRecovery `
            -RequireCapacity `
            -CapacityBaseline $capacityBaseline)) {
            throw "Capacity recovery evidence was incomplete."
        }
    }

    Test-Case "Reject recovery hold before host confirms TCP slot release" {
        $beforeRelease = @(
            $capacityRecovery | Where-Object {
                -not (
                    $_.msg -ceq "metrics.snapshot" -and
                    (
                        [DateTimeOffset]$_.time -eq $recoveryActiveTime -or
                        [DateTimeOffset]$_.time -eq $capacityBaseTime.AddSeconds(16)
                    )
                )
            }
            (New-CapacityTestSnapshot `
                -Time $capacityBaseTime.AddSeconds(15) `
                -TCPActive 1 -UDPActive 1 `
                -TCPRequests 3 -UDPRequests 3)
            (New-CapacityTestSnapshot `
                -Time $recoveryActiveTime `
                -TCPActive 1 -UDPActive 1 `
                -TCPRequests 3 -UDPRequests 3)
        )
        if (Test-RecoveredFlowReadiness `
            -Records $beforeRelease `
            -RequireCapacity `
            -CapacityBaseline $capacityBaseline) {
            throw "Recovery hold before TCP slot release was accepted."
        }
    }

    Test-Case "Reject replacement runtime without old UDP cancellation" {
        $withoutUDP = @(
            $capacityRecovery | Where-Object {
                -not (
                    $_.msg -ceq "flow.closed" -and
                    $_.'runtime.id' -eq 1 -and
                    $_.protocol -ceq "udp"
                )
            }
        )

        if (Test-RecoveredFlowReadiness `
            -Records $withoutUDP `
            -RequireCapacity `
            -CapacityBaseline $capacityBaseline) {
            throw "Missing old-runtime UDP cancellation accepted."
        }
    }

    function New-ShutdownTestSnapshot {
        param(
            [int]$Active,
            [int]$Requests,
            [DateTimeOffset]$Time,
            [string]$Trigger = "periodic",
            [int]$RuntimeID = 2,
            [int]$TCPActive = $Active,
            [int]$TCPRequests = $Requests
        )

        return [PSCustomObject]@{
            msg = "metrics.snapshot"
            'runtime.id' = $RuntimeID
            trigger = $Trigger
            time = $Time.ToString("o")
            snapshot = [PSCustomObject]@{
                metrics = @(
                    [PSCustomObject]@{
                        name = "hyperv_connect.flow.active"
                        attributes = [PSCustomObject]@{
                            protocol = "udp"
                        }
                        value = $Active
                    }
                    [PSCustomObject]@{
                        name = "hyperv_connect.flow.requests"
                        attributes = [PSCustomObject]@{
                            protocol = "udp"
                        }
                        value = $Requests
                    }
                    [PSCustomObject]@{
                        name = "hyperv_connect.flow.active"
                        attributes = [PSCustomObject]@{
                            protocol = "tcp"
                        }
                        value = $TCPActive
                    }
                    [PSCustomObject]@{
                        name = "hyperv_connect.flow.requests"
                        attributes = [PSCustomObject]@{
                            protocol = "tcp"
                        }
                        value = $TCPRequests
                    }
                )
            }
        }
    }

    $now = [DateTimeOffset]::UtcNow
    $authorizedAfter = $now.AddSeconds(-5)

    $baselineSnapshot = New-ShutdownTestSnapshot `
        -Active 0 -Requests 1 -Time $now.AddSeconds(-6)

    $beforeProbe = @($recovered + $baselineSnapshot)

    $baseline = Get-ShutdownUDPSnapshot -Records $beforeProbe
    $readyReceipt = [PSCustomObject]@{
        Kind = "ready"
        Token = "0123456789abcdef0123456789abcdef"
        SentDatagrams = 1L
        ReceivedDatagrams = 1L
        SentBytes = 33L
        ReceivedBytes = 123L
    }
    $completionReceipt = [PSCustomObject]@{
        Kind = "complete"
        Token = $readyReceipt.Token
        SentDatagrams = 2L
        ReceivedDatagrams = 2L
        SentBytes = 66L
        ReceivedBytes = 246L
    }

    $activeSnapshot = New-ShutdownTestSnapshot `
        -Active 1 -Requests 2 -Time $now

    $activeRecords = @($beforeProbe + $activeSnapshot)

    Test-Case "Inactive UDP baseline" {
        if (
            $baseline.RuntimeID -ne 2 -or
            $baseline.Active -ne 0 -or
            $baseline.Requests -ne 1 -or
            $baseline.TCPActive -ne 0 -or
            $baseline.TCPRequests -ne 1
        ) {
            throw "Unexpected baseline."
        }
    }

    Test-Case "Correlated active shutdown flow" {
        if (-not (Test-ShutdownFlowReadiness `
            -Records $activeRecords `
            -Baseline $baseline `
            -AuthorizedAfter $authorizedAfter `
            -GuestReceipt $readyReceipt)) {
            throw "Valid shutdown probe rejected."
        }
    }

    Test-Case "Reject activity without a guest-origin readiness receipt" {
        if (Test-ShutdownFlowReadiness `
            -Records $activeRecords `
            -Baseline $baseline `
            -AuthorizedAfter $authorizedAfter `
            -GuestReceipt $null) {
            throw "Aggregate activity without a guest receipt was accepted."
        }
    }

    Test-Case "Parse current host-nonce guest readiness receipt" {
        $parsed = ConvertFrom-ShutdownReceipt `
            -Line "SHUTDOWN-READY $($readyReceipt.Token) 1 1 33 123" `
            -Kind ready
        if ($parsed.Token -cne $readyReceipt.Token -or $parsed.SentDatagrams -ne 1) {
            throw "Guest readiness receipt was not parsed correctly."
        }
        Assert-Throws {
            Read-BoundedOperatorReceipt `
                -Kind ready `
                -ExpectedToken $readyReceipt.Token `
                -TimeoutSeconds 1 `
                -InputProvider {
                    "SHUTDOWN-READY 00000000000000000000000000000000 1 1 33 123"
                }
        } "does not match"
        Assert-Throws {
            ConvertFrom-ShutdownReceipt `
                -Line "SHUTDOWN-READY $($readyReceipt.Token) 0 1 33 123" `
                -Kind ready
        } "Invalid guest ready receipt"
    }

    foreach ($variant in @(
        @{ Name = "Missing snapshot"; Records = $recovered }
        @{ Name = "Unchanged baseline"; Records = $beforeProbe }
        @{
            Name = "Inactive flow"
            Records = @($beforeProbe + (
                New-ShutdownTestSnapshot -Active 0 `
                    -Requests 2 -Time $now
            ))
        }
        @{
            Name = "Unchanged requests"
            Records = @($beforeProbe + (
                New-ShutdownTestSnapshot -Active 1 `
                    -Requests 1 -Time $now
            ))
        }
        @{
            Name = "Multiple active flows"
            Records = @($beforeProbe + (
                New-ShutdownTestSnapshot -Active 2 `
                    -Requests 2 -Time $now
            ))
        }
        @{
            Name = "Stale snapshot"
            Records = @($beforeProbe + (
                New-ShutdownTestSnapshot -Active 1 `
                    -Requests 2 -Time $now.AddSeconds(-30)
            ))
        }
        @{
            Name = "Wrong runtime"
            Records = @($beforeProbe + (
                New-ShutdownTestSnapshot -Active 1 `
                    -Requests 2 -Time $now -RuntimeID 1
            ))
        }
    )) {
        Test-Case "Reject shutdown readiness: $($variant.Name)" {
            if (Test-ShutdownFlowReadiness `
                -Records $variant.Records `
                -Baseline $baseline `
                -AuthorizedAfter $authorizedAfter `
                -GuestReceipt $readyReceipt) {
                throw "Unexpected shutdown readiness."
            }
        }
    }

    Test-Case "Reject snapshot before authorization" {
        if (Test-ShutdownFlowReadiness `
            -Records $activeRecords `
            -Baseline $baseline `
            -AuthorizedAfter $now.AddSeconds(1) `
            -GuestReceipt $readyReceipt) {
            throw "Unauthorized snapshot accepted."
        }
    }

    Test-Case "Reject unrelated additional UDP flow" {
        $unexpected = New-ShutdownTestSnapshot `
            -Active 1 -Requests 3 -Time $now

        if (Test-ShutdownFlowReadiness `
            -Records @($beforeProbe + $unexpected) `
            -Baseline $baseline `
            -AuthorizedAfter $authorizedAfter `
            -GuestReceipt $readyReceipt) {
            throw "Unrelated UDP flow was accepted as the shutdown probe."
        }
    }

    $shutdownEvent = [PSCustomObject]@{
        msg = "host.shutdown.requested"
    }

    Test-Case "Reject premature host shutdown" {
        Assert-Throws {
            Test-ShutdownFlowReadiness `
                -Records @($activeRecords + $shutdownEvent) `
                -Baseline $baseline `
                -AuthorizedAfter $authorizedAfter `
                -GuestReceipt $readyReceipt
        } "Recovered runtime ended before shutdown authorization"
    }

    Test-Case "Reject ambiguous UDP metric" {
        $duplicate = New-ShutdownTestSnapshot `
            -Active 1 -Requests 2 -Time $now

        $duplicate.snapshot.metrics += $duplicate.snapshot.metrics[0]

        Assert-Throws {
            Get-ShutdownUDPSnapshot `
                -Records @($beforeProbe + $duplicate)
        } "Missing or ambiguous udp metric"
    }

    Test-Case "Reject shutdown readiness without active TCP" {
        $udpOnly = New-ShutdownTestSnapshot `
            -Active 1 -Requests 2 -Time $now `
            -TCPActive 0 -TCPRequests 2

        if (Test-ShutdownFlowReadiness `
            -Records @($beforeProbe + $udpOnly) `
            -Baseline $baseline `
            -AuthorizedAfter $authorizedAfter `
            -GuestReceipt $readyReceipt) {
            throw "UDP-only shutdown flow was accepted."
        }
    }

    Test-Case "Reject shutdown readiness with stale TCP request count" {
        $unexpected = New-ShutdownTestSnapshot `
            -Active 1 -Requests 2 -Time $now `
            -TCPActive 1 -TCPRequests 1

        if (Test-ShutdownFlowReadiness `
            -Records @($beforeProbe + $unexpected) `
            -Baseline $baseline `
            -AuthorizedAfter $authorizedAfter `
            -GuestReceipt $readyReceipt) {
            throw "Unrelated TCP flow was accepted as the shutdown probe."
        }
    }

    $cancelled = [PSCustomObject]@{
        msg = "flow.closed"
        'runtime.id' = 2
        protocol = "udp"
        outcome = "cancelled"
        sent_datagrams = 2
        received_datagrams = 2
        sent_bytes = 66
        received_bytes = 246
    }

    $cancelledTCP = [PSCustomObject]@{
        msg = "flow.closed"
        'runtime.id' = 2
        protocol = "tcp"
        outcome = "cancelled"
    }

    $finalSnapshot = New-ShutdownTestSnapshot `
        -Active 0 -Requests 2 `
        -Time $now.AddSeconds(1) -Trigger "shutdown"

    $finalRecords = @(
        $activeRecords
        $shutdownEvent
        $cancelledTCP
        $cancelled
        $finalSnapshot
    )

    Test-Case "Complete correlated TCP and UDP shutdown evidence" {
        Assert-ShutdownProbeEvidence `
            -Records $finalRecords `
            -Baseline $baseline `
                -GuestReady $readyReceipt `
                -GuestCompletion $completionReceipt
    }

    Test-Case "Allow additional validated UDP keepalives after readiness" {
        # Completion reports two exchanges while readiness reported the first;
        # host counters are checked against this final guest snapshot.
        Assert-ShutdownProbeEvidence `
            -Records $finalRecords `
            -Baseline $baseline `
            -GuestReady $readyReceipt `
            -GuestCompletion $completionReceipt
    }

    Test-Case "Reject guest transfer counter mismatch" {
        $wrongCompletion = [PSCustomObject]@{
            Kind = "complete"
            Token = $completionReceipt.Token
            SentDatagrams = 4L
            ReceivedDatagrams = 2L
            SentBytes = 66L
            ReceivedBytes = 246L
        }
        Assert-Throws {
            Assert-ShutdownProbeEvidence `
                -Records $finalRecords `
                -Baseline $baseline `
                -GuestReady $readyReceipt `
                -GuestCompletion $wrongCompletion
        } "do not match guest completion evidence"
    }

    Test-Case "Reject completion totals below readiness receipt" {
        $inconsistentCompletion = [PSCustomObject]@{
            Kind = "complete"
            Token = $completionReceipt.Token
            SentDatagrams = 1L
            ReceivedDatagrams = 1L
            SentBytes = 32L
            ReceivedBytes = 123L
        }
        Assert-Throws {
            Assert-ShutdownProbeEvidence `
                -Records $finalRecords `
                -Baseline $baseline `
                -GuestReady $readyReceipt `
                -GuestCompletion $inconsistentCompletion
        } "Missing or inconsistent guest-origin shutdown receipts"
    }

    Test-Case "Reject missing cancelled UDP flow" {
        Assert-Throws {
            Assert-ShutdownProbeEvidence `
                -Records @($activeRecords + $shutdownEvent + $finalSnapshot) `
                -Baseline $baseline `
                -GuestReady $readyReceipt `
                -GuestCompletion $completionReceipt
        } "Unexpected shutdown TCP or UDP flow lifecycle"
    }

    Test-Case "Reject additional closed UDP flow" {
        Assert-Throws {
            Assert-ShutdownProbeEvidence `
                -Records @($finalRecords + $cancelled) `
                -Baseline $baseline `
                -GuestReady $readyReceipt `
                -GuestCompletion $completionReceipt
        } "Unexpected shutdown TCP or UDP flow lifecycle"
    }

    Test-Case "Reject UDP flow closed before shutdown" {
        Assert-Throws {
            Assert-ShutdownProbeEvidence `
                -Records @(
                    $activeRecords
                    $cancelledTCP
                    $cancelled
                    $shutdownEvent
                    $finalSnapshot
                ) `
                -Baseline $baseline `
                -GuestReady $readyReceipt `
                -GuestCompletion $completionReceipt
        } "TCP or UDP probe did not terminate during host shutdown"
    }

    foreach ($field in @(
        "sent_datagrams"
        "received_datagrams"
        "sent_bytes"
        "received_bytes"
    )) {
        Test-Case "Reject shutdown transfer mismatch: $field" {
            $original = $cancelled.$field

            try {
                $cancelled.$field = 0

                Assert-Throws {
                    Assert-ShutdownProbeEvidence `
                        -Records $finalRecords `
                        -Baseline $baseline `
                -GuestReady $readyReceipt `
                -GuestCompletion $completionReceipt
                } "Invalid shutdown UDP transfer evidence"
            } finally {
                $cancelled.$field = $original
            }
        }
    }

    Test-Case "Reject non-cancelled shutdown flow" {
        $cancelled.outcome = "idle_timeout"

        try {
            Assert-Throws {
                Assert-ShutdownProbeEvidence `
                    -Records $finalRecords `
                    -Baseline $baseline `
                -GuestReady $readyReceipt `
                -GuestCompletion $completionReceipt
                } "TCP or UDP probe did not terminate during host shutdown"
        } finally {
            $cancelled.outcome = "cancelled"
        }
    }

    Test-Case "Reject missing final shutdown snapshot" {
        Assert-Throws {
            Assert-ShutdownProbeEvidence `
                -Records @(
                    $activeRecords
                    $shutdownEvent
                    $cancelledTCP
                    $cancelled
                ) `
                -Baseline $baseline `
                -GuestReady $readyReceipt `
                -GuestCompletion $completionReceipt
        } "Unexpected final TCP or UDP shutdown counters"
    }

    Test-Case "Reject residual active UDP flow" {
        $finalSnapshot.snapshot.metrics[0].value = 1

        try {
            Assert-Throws {
                Assert-ShutdownProbeEvidence `
                    -Records $finalRecords `
                    -Baseline $baseline `
                -GuestReady $readyReceipt `
                -GuestCompletion $completionReceipt
                } "Unexpected final TCP or UDP shutdown counters"
        } finally {
            $finalSnapshot.snapshot.metrics[0].value = 0
        }
    }

    Test-Case "Reject additional final UDP request" {
        $finalSnapshot.snapshot.metrics[1].value = 3

        try {
            Assert-Throws {
                Assert-ShutdownProbeEvidence `
                    -Records $finalRecords `
                    -Baseline $baseline `
                -GuestReady $readyReceipt `
                -GuestCompletion $completionReceipt
                } "Unexpected final TCP or UDP shutdown counters"
        } finally {
            $finalSnapshot.snapshot.metrics[1].value = 2
        }
    }

    Test-Case "Immediate acceptance condition" {
        Wait-AcceptanceCondition `
            -Condition { $true } `
            -Description "Synthetic readiness" `
            -TimeoutSeconds 1
    }

    Test-Case "Delayed valid operator receipt remains within bounded wait" {
        $script:attempt = 0
        $receipt = Read-BoundedOperatorReceipt `
            -Kind ready `
            -ExpectedToken $readyReceipt.Token `
            -TimeoutSeconds 2 `
            -InputProvider {
                $script:attempt++
                if ($script:attempt -lt 3) { return }
                "SHUTDOWN-READY $($readyReceipt.Token) 1 1 33 123"
            }
        if ($receipt.Token -cne $readyReceipt.Token) {
            throw "Delayed valid operator receipt was rejected."
        }
    }

    Test-Case "Operator receipt timeout is bounded" {
        Assert-Throws {
            Read-BoundedOperatorReceipt `
                -Kind ready `
                -ExpectedToken $readyReceipt.Token `
                -TimeoutSeconds 1 `
                -InputProvider { return }
        } "Timed out waiting"
    }

    Test-Case "Host exit while waiting for operator receipt is rejected" {
        $process = Start-Process -FilePath (Get-Process -Id $PID).Path `
            -ArgumentList @("-NoProfile", "-Command", "exit 0") -PassThru -Wait
        Assert-Throws {
            Read-BoundedOperatorReceipt `
                -Kind ready `
                -ExpectedToken $readyReceipt.Token `
                -Process $process `
                -TimeoutSeconds 2 `
                -InputProvider { return }
        } "Host process exited while waiting"
    }

    Test-Case "Acceptance condition timeout" {
        Assert-Throws {
            Wait-AcceptanceCondition `
                -Condition { $false } `
                -Description "Synthetic timeout" `
                -TimeoutSeconds 1
        } "Acceptance timeout"
    }

    Write-Host ""
    $finalReport = @(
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

    Test-Case "Complete final host acceptance report" {
        Set-Content -LiteralPath "final.tap" -Value $finalReport

        Assert-FinalHostTAP -Path "final.tap"
    }

    Test-Case "Reject incomplete final host report" {
        Set-Content -LiteralPath "final.tap" `
            -Value $finalReport[0..16]

        Assert-Throws {
            Assert-FinalHostTAP -Path "final.tap"
        } "Incomplete final host acceptance report"
    }

    Test-Case "Reject failed final runtime check" {
        $invalid = $finalReport.Clone()
        $invalid[11] = "not ok 11 - Console runtime lifecycle and recovery"

        Set-Content -LiteralPath "final.tap" -Value $invalid

        Assert-Throws {
            Assert-FinalHostTAP -Path "final.tap"
        } "Unexpected final host acceptance evidence"
    }

    Test-Case "Reject skipped final runtime check" {
        $invalid = $finalReport.Clone()
        $invalid[13] += " # SKIP"

        Set-Content -LiteralPath "final.tap" -Value $invalid

        Assert-Throws {
            Assert-FinalHostTAP -Path "final.tap"
        } "Unexpected final host acceptance evidence"
    }

    Test-Case "Reject incorrect final report plan" {
        $invalid = $finalReport.Clone()
        $invalid[17] = "1..15"

        Set-Content -LiteralPath "final.tap" -Value $invalid

        Assert-Throws {
            Assert-FinalHostTAP -Path "final.tap"
        } "Unexpected final host acceptance evidence"
    }

    Test-Case "Reject missing successful host exit evidence" {
        $invalid = $finalReport.Clone()
        $invalid[16] = "ok 16 - Host exit evidence not requested # SKIP"

        Set-Content -LiteralPath "final.tap" -Value $invalid

        Assert-Throws {
            Assert-FinalHostTAP -Path "final.tap"
        } "Unexpected final host acceptance evidence"
    }


    function Test-ManualRegressionIntegrity {
        param(
            [string]$Fault = "None",
            [string]$Target = "",
            [switch]$SkipRegression
        )

        # Isolate operating system discovery from the actual
        # regression execution and integrity validation.
        function Get-CimInstance {
            param([string]$ClassName)

            switch ($ClassName) {
                "Win32_OperatingSystem" {
                    [PSCustomObject]@{
                        Caption = "Synthetic Windows environment"
                        Version = "10.0"
                        BuildNumber = "1"
                        OSArchitecture = "64-bit"
                    }
                }
                "Win32_ComputerSystem" {
                    [PSCustomObject]@{
                        HypervisorPresent = $true
                    }
                }
                default {
                    throw "Unexpected operating system query."
                }
            }
        }

        function Get-Service {
            [CmdletBinding()]
            param([string]$Name)

            if ($Name -ne "vmms") {
                throw "Unexpected service query."
            }

            return [PSCustomObject]@{
                Status = "Running"
            }
        }

        $directory = Join-Path $root (
            "integrity-" + [Guid]::NewGuid().ToString("N")
        )

        $null = New-Item -ItemType Directory -Path $directory

        $hostBinary = Join-Path $directory "host-binary.dat"

        Set-Content -LiteralPath $hostBinary `
            -Value "Synthetic host artifact" `
            -Encoding ASCII

        $parameters = @{
            ReportPath = Join-Path $directory "report.tap"
            HostBinary = $hostBinary
            ExpectedHostSHA256 = (
                Get-FileHash -LiteralPath $hostBinary `
                    -Algorithm SHA256
            ).Hash
        }

        $binaries = @(
            @{
                Name = "HostTest"
                PathKey = "TestBinary"
                HashKey = "ExpectedTestSHA256"
            }
            @{
                Name = "GatewayTest"
                PathKey = "GatewayTestBinary"
                HashKey = "ExpectedGatewayTestSHA256"
            }
            @{
                Name = "DependencyTest"
                PathKey = "DependencyTestBinary"
                HashKey = "ExpectedDependencyTestSHA256"
            }
        )

        foreach ($binary in $binaries) {
            $binary.Path = Join-Path $directory (
                $binary.Name + ".ps1"
            )

            $binary.Marker = $binary.Path + ".executed"

            Set-Content -LiteralPath $binary.Path `
                -Encoding ASCII `
                -Value @(
                    'Set-Content -LiteralPath "${PSCommandPath}.executed" -Value "invoked"'
                    'exit 0'
                )

            $parameters[$binary.PathKey] = $binary.Path

            $parameters[$binary.HashKey] = (
                Get-FileHash -LiteralPath $binary.Path `
                    -Algorithm SHA256
            ).Hash

            if ($binary.Name -eq $Target) {
                switch ($Fault) {
                    "Mismatch" {
                        $parameters[$binary.HashKey] = "0" * 64
                    }
                    "NoHash" {
                        $parameters[$binary.HashKey] = ""
                    }
                    "Missing" {
                        Remove-Item -LiteralPath $binary.Path
                    }
                    default {
                        throw "Unexpected integrity test fault."
                    }
                }
            }
        }

        if ($SkipRegression) {
            $parameters["SkipRegression"] = $true
        }

        & "$PSScriptRoot/host.ps1" @parameters

        $actualExit = $LASTEXITCODE

        $expectedExit = if ($Fault -eq "None") {
            0
        } else {
            1
        }

        if ($actualExit -ne $expectedExit) {
            throw "Unexpected host regression exit status."
        }

        foreach ($binary in $binaries) {
            $executed = Test-Path -LiteralPath $binary.Marker

            $expectedExecution = (
                -not $SkipRegression -and
                $binary.Name -ne $Target
            )

            if ($executed -ne $expectedExecution) {
                throw "Unexpected regression execution: $($binary.Name)"
            }
        }
    }

    Test-Case "Verified regression binaries execute" {
        Test-ManualRegressionIntegrity
    }

    foreach ($target in @(
        "HostTest",
        "GatewayTest",
        "DependencyTest"
    )) {
        foreach ($fault in @(
            "Mismatch",
            "NoHash",
            "Missing"
        )) {
            Test-Case "Block $target with $fault" {
                Test-ManualRegressionIntegrity `
                    -Target $target `
                    -Fault $fault
            }
        }
    }

    Test-Case "Explicit regression skip prevents execution" {
        Test-ManualRegressionIntegrity -SkipRegression
    }

    Test-Case "Integrity failure remains visible when regression is skipped" {
        Test-ManualRegressionIntegrity `
            -Target "DependencyTest" `
            -Fault "Mismatch" `
            -SkipRegression
    }

    Write-Host ""
    Write-Host "PASS: $script:Passed host orchestrator regression tests."
} finally {
    Pop-Location

    Remove-Item -LiteralPath $root -Recurse -Force
}
