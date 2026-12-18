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

    $authorizedAfter = [DateTimeOffset]::UtcNow.AddSeconds(-5)

    $snapshot = [PSCustomObject]@{
        msg = "metrics.snapshot"
        'runtime.id' = 2
        trigger = "periodic"
        time = [DateTimeOffset]::UtcNow.ToString("o")
        snapshot = [PSCustomObject]@{
            metrics = @(
                [PSCustomObject]@{
                    name = "hyperv_connect.flow.active"
                    attributes = [PSCustomObject]@{
                        protocol = "udp"
                    }
                    value = 1
                }
            )
        }
    }

    Test-Case "Fresh active shutdown snapshot" {
        $records = @($recovered + $snapshot)

        if (-not (Test-ShutdownFlowReadiness `
            -Records $records `
            -AuthorizedAfter $authorizedAfter)) {

            throw "Shutdown readiness not recognized."
        }
    }

    Test-Case "Reject missing shutdown snapshot" {
        if (Test-ShutdownFlowReadiness `
            -Records $recovered `
            -AuthorizedAfter $authorizedAfter) {

            throw "Missing shutdown snapshot accepted."
        }
    }

    Test-Case "Reject snapshot before shutdown authorization" {
        $records = @($recovered + $snapshot)

        if (Test-ShutdownFlowReadiness `
            -Records $records `
            -AuthorizedAfter ([DateTimeOffset]::UtcNow.AddSeconds(1))) {

            throw "Unauthorized snapshot accepted."
        }
    }

    Test-Case "Reject stale shutdown snapshot" {
        $original = $snapshot.time

        try {
            $snapshot.time = (
                [DateTimeOffset]::UtcNow.AddSeconds(-30)
            ).ToString("o")

            if (Test-ShutdownFlowReadiness `
                -Records @($recovered + $snapshot) `
                -AuthorizedAfter $authorizedAfter.AddMinutes(-1)) {

                throw "Stale shutdown snapshot accepted."
            }
        } finally {
            $snapshot.time = $original
        }
    }

    Test-Case "Reject inactive UDP shutdown snapshot" {
        $snapshot.snapshot.metrics[0].value = 0

        try {
            if (Test-ShutdownFlowReadiness `
                -Records @($recovered + $snapshot) `
                -AuthorizedAfter $authorizedAfter) {

                throw "Inactive UDP snapshot accepted."
            }
        } finally {
            $snapshot.snapshot.metrics[0].value = 1
        }
    }

    Test-Case "Reject shutdown snapshot from initial runtime" {
        $snapshot.'runtime.id' = 1

        try {
            if (Test-ShutdownFlowReadiness `
                -Records @($recovered + $snapshot) `
                -AuthorizedAfter $authorizedAfter) {

                throw "Initial runtime snapshot accepted."
            }
        } finally {
            $snapshot.'runtime.id' = 2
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

    Write-Host ""
    Write-Host "PASS: $script:Passed host orchestrator regression tests."
} finally {
    Pop-Location

    Remove-Item -LiteralPath $root -Recurse -Force
}
