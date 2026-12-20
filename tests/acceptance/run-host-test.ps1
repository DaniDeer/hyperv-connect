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

    function New-ShutdownTestSnapshot {
        param(
            [int]$Active,
            [int]$Requests,
            [DateTimeOffset]$Time,
            [string]$Trigger = "periodic",
            [int]$RuntimeID = 2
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

    $activeSnapshot = New-ShutdownTestSnapshot `
        -Active 1 -Requests 2 -Time $now

    $activeRecords = @($beforeProbe + $activeSnapshot)

    $receipt = ConvertFrom-ShutdownReceipt `
        -Line "SHUTDOWN-READY 1 1 33 123"

    Test-Case "Valid guest shutdown receipt" {
        if (
            $receipt.sent_datagrams -ne 1 -or
            $receipt.received_datagrams -ne 1 -or
            $receipt.sent_bytes -ne 33 -or
            $receipt.received_bytes -ne 123
        ) {
            throw "Unexpected parsed shutdown receipt."
        }
    }

    foreach ($invalid in @(
        ""
        "YES"
        "SHUTDOWN-READY 0 1 33 123"
        "SHUTDOWN-READY 1 2 33 123"
        "SHUTDOWN-READY 1 1 0 123"
        "SHUTDOWN-READY 1 1 33 4097"
        "SHUTDOWN-READY 1 1 33 123 extra"
        "shutdown-ready 1 1 33 123"
    )) {
        Test-Case "Reject invalid shutdown receipt: $invalid" {
            Assert-Throws {
                ConvertFrom-ShutdownReceipt -Line $invalid
            } "Invalid guest shutdown"
        }
    }

    Test-Case "Inactive UDP baseline" {
        if (
            $baseline.RuntimeID -ne 2 -or
            $baseline.Active -ne 0 -or
            $baseline.Requests -ne 1
        ) {
            throw "Unexpected baseline."
        }
    }

    Test-Case "Correlated active shutdown flow" {
        if (-not (Test-ShutdownFlowReadiness `
            -Records $activeRecords `
            -Baseline $baseline `
            -AuthorizedAfter $authorizedAfter)) {
            throw "Valid shutdown probe rejected."
        }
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
                -AuthorizedAfter $authorizedAfter) {
                throw "Unexpected shutdown readiness."
            }
        }
    }

    Test-Case "Reject snapshot before authorization" {
        if (Test-ShutdownFlowReadiness `
            -Records $activeRecords `
            -Baseline $baseline `
            -AuthorizedAfter $now.AddSeconds(1)) {
            throw "Unauthorized snapshot accepted."
        }
    }

    Test-Case "Reject unrelated additional UDP request" {
        $unexpected = New-ShutdownTestSnapshot `
            -Active 1 -Requests 3 -Time $now

        Assert-Throws {
            Test-ShutdownFlowReadiness `
                -Records @($beforeProbe + $unexpected) `
                -Baseline $baseline `
                -AuthorizedAfter $authorizedAfter
        } "Unexpected UDP requests"
    }

    $shutdownEvent = [PSCustomObject]@{
        msg = "host.shutdown.requested"
    }

    Test-Case "Reject premature host shutdown" {
        Assert-Throws {
            Test-ShutdownFlowReadiness `
                -Records @($activeRecords + $shutdownEvent) `
                -Baseline $baseline `
                -AuthorizedAfter $authorizedAfter
        } "Recovered runtime ended before shutdown authorization"
    }

    Test-Case "Reject ambiguous UDP metric" {
        $duplicate = New-ShutdownTestSnapshot `
            -Active 1 -Requests 2 -Time $now

        $duplicate.snapshot.metrics += $duplicate.snapshot.metrics[0]

        Assert-Throws {
            Get-ShutdownUDPSnapshot `
                -Records @($beforeProbe + $duplicate)
        } "Missing or ambiguous UDP metric"
    }

    $cancelled = [PSCustomObject]@{
        msg = "flow.closed"
        'runtime.id' = 2
        protocol = "udp"
        outcome = "cancelled"
        sent_datagrams = 1
        received_datagrams = 1
        sent_bytes = 33
        received_bytes = 123
    }

    $finalSnapshot = New-ShutdownTestSnapshot `
        -Active 0 -Requests 2 `
        -Time $now.AddSeconds(1) -Trigger "shutdown"

    $finalRecords = @(
        $activeRecords
        $shutdownEvent
        $cancelled
        $finalSnapshot
    )

    Test-Case "Complete correlated UDP shutdown evidence" {
        Assert-ShutdownProbeEvidence `
            -Records $finalRecords `
            -Baseline $baseline `
            -Receipt $receipt
    }

    Test-Case "Reject missing cancelled UDP flow" {
        Assert-Throws {
            Assert-ShutdownProbeEvidence `
                -Records @($activeRecords + $shutdownEvent + $finalSnapshot) `
                -Baseline $baseline `
                -Receipt $receipt
        } "Unexpected shutdown UDP flow lifecycle"
    }

    Test-Case "Reject additional closed UDP flow" {
        Assert-Throws {
            Assert-ShutdownProbeEvidence `
                -Records @($finalRecords + $cancelled) `
                -Baseline $baseline `
                -Receipt $receipt
        } "Unexpected shutdown UDP flow lifecycle"
    }

    Test-Case "Reject UDP flow closed before shutdown" {
        Assert-Throws {
            Assert-ShutdownProbeEvidence `
                -Records @(
                    $activeRecords
                    $cancelled
                    $shutdownEvent
                    $finalSnapshot
                ) `
                -Baseline $baseline `
                -Receipt $receipt
        } "UDP probe did not terminate during host shutdown"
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
                $cancelled.$field = $original + 1

                Assert-Throws {
                    Assert-ShutdownProbeEvidence `
                        -Records $finalRecords `
                        -Baseline $baseline `
                        -Receipt $receipt
                } "Shutdown UDP transfer mismatch"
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
                    -Receipt $receipt
            } "UDP probe did not terminate during host shutdown"
        } finally {
            $cancelled.outcome = "cancelled"
        }
    }

    Test-Case "Reject missing final shutdown snapshot" {
        Assert-Throws {
            Assert-ShutdownProbeEvidence `
                -Records @($activeRecords + $shutdownEvent + $cancelled) `
                -Baseline $baseline `
                -Receipt $receipt
        } "Unexpected final UDP shutdown counters"
    }

    Test-Case "Reject residual active UDP flow" {
        $finalSnapshot.snapshot.metrics[0].value = 1

        try {
            Assert-Throws {
                Assert-ShutdownProbeEvidence `
                    -Records $finalRecords `
                    -Baseline $baseline `
                    -Receipt $receipt
            } "Unexpected final UDP shutdown counters"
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
                    -Receipt $receipt
            } "Unexpected final UDP shutdown counters"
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
