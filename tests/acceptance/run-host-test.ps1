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
    Write-Host "PASS: $script:Passed host preflight regression tests."
} finally {
    Pop-Location

    Remove-Item -LiteralPath $root -Recurse -Force
}
