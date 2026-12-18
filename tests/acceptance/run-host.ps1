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
        "recovery-test.py"
        "run-guest.sh"
        "run-guest-test.py"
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

function Invoke-HostAcceptance {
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
        Write-Host "Runtime orchestration is not yet implemented."
    } finally {
        Pop-Location
    }
}

if ($MyInvocation.InvocationName -ne ".") {
    Invoke-HostAcceptance
}
