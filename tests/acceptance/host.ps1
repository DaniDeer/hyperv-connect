param(
    [string]$ReportPath = ".\host-acceptance.tap",
    [string]$HostBinary = ".\hyperv-connect-host.exe",
    [string]$TestBinary = ".\hyperv-connect-host.test.exe",
    [string]$GatewayTestBinary = ".\hyperv-connect-gateway.test.exe",
    [string]$DependencyTestBinary = ".\hyperv-connect-dependencylog.test.exe",
    [string]$HostLog = "",
    [string]$HostFileLog = "",
    [string]$HostExitReport = "",
    [string]$ExpectedHostSHA256 = "",
    [string]$ExpectedTestSHA256 = "",
    [string]$ExpectedGatewayTestSHA256 = "",
    [string]$ExpectedDependencyTestSHA256 = "",
    [switch]$RequireRecovery,
    [switch]$RequireShutdown,
    [switch]$SkipRegression
)

$ErrorActionPreference = "Stop"

. "$PSScriptRoot\evidence.ps1"

$script:Passed = 0
$script:Failed = 0
$script:Skipped = 0

$script:TestNumber = 0

Set-Content `
    -LiteralPath $ReportPath `
    -Value "TAP version 13" `
    -Encoding ASCII

function Write-TestResult {
    param(
        [string]$Status,
        [string]$Message
    )

    $script:TestNumber++

    Add-Content `
        -LiteralPath $ReportPath `
        -Value "$Status $script:TestNumber - $Message" `
        -Encoding ASCII
}

function Write-Section {
    param([string]$Name)

    Write-Host "`n=== $Name ==="
}

function Write-Pass {
    param([string]$Message)

    Write-Host "[PASS] $Message" -ForegroundColor Green
    $script:Passed++

    Write-TestResult -Status "ok" -Message $Message
}

function Write-Fail {
    param([string]$Message)

    Write-Host "[FAIL] $Message" -ForegroundColor Red
    $script:Failed++

    Write-TestResult -Status "not ok" -Message $Message
}

function Write-Skip {
    param([string]$Message)

    Write-Host "[SKIP] $Message" -ForegroundColor Yellow
    $script:Skipped++

    Write-TestResult `
        -Status "ok" `
        -Message "$Message # SKIP"
}

function Test-BinaryIntegrity {
    param(
        [string]$Name,
        [string]$Path,
        [string]$ExpectedHash
    )

    if (-not (Test-Path -LiteralPath $Path -PathType Leaf)) {
        Write-Fail "$Name binary not found"
        return $false
    }

    $hash = (Get-FileHash `
        -LiteralPath $Path `
        -Algorithm SHA256).Hash

    Write-Host "$Name SHA256: $hash"

    if ([string]::IsNullOrWhiteSpace($ExpectedHash)) {
        Write-Skip "$Name hash comparison: no expected hash"
        return $false
    }

    if ($hash -eq $ExpectedHash) {
        Write-Pass "$Name binary integrity"
        return $true
    }

    Write-Fail "$Name binary integrity"
    return $false
}

Write-Section "Host Environment"

Write-Host "Timestamp: $([DateTime]::UtcNow.ToString('o'))"
Write-Host "PowerShell: $($PSVersionTable.PSVersion)"

$os = Get-CimInstance Win32_OperatingSystem

Write-Host "Operating system: $($os.Caption)"
Write-Host "OS version: $($os.Version)"
Write-Host "OS build: $($os.BuildNumber)"
Write-Host "Architecture: $($os.OSArchitecture)"

Write-Section "Hyper-V Environment"

$computer = Get-CimInstance Win32_ComputerSystem

if ($computer.HypervisorPresent) {
    Write-Pass "Hypervisor present"
} else {
    Write-Fail "Hypervisor not detected"
}

try {
    $vmms = Get-Service -Name vmms -ErrorAction Stop

    if ($vmms.Status -eq "Running") {
        Write-Pass "Hyper-V Virtual Machine Management running"
    } else {
        Write-Fail "Hyper-V Virtual Machine Management not running"
    }
} catch {
    Write-Fail "Unable to inspect Hyper-V management service"
}

Write-Section "Binary Integrity"

$null = Test-BinaryIntegrity `
    -Name "Host" `
    -Path $HostBinary `
    -ExpectedHash $ExpectedHostSHA256

$testIntegrity = Test-BinaryIntegrity `
    -Name "Test" `
    -Path $TestBinary `
    -ExpectedHash $ExpectedTestSHA256

$gatewayTestIntegrity = Test-BinaryIntegrity `
    -Name "Gateway test" `
    -Path $GatewayTestBinary `
    -ExpectedHash $ExpectedGatewayTestSHA256

$dependencyTestIntegrity = Test-BinaryIntegrity `
    -Name "Dependency diagnostic test" `
    -Path $DependencyTestBinary `
    -ExpectedHash $ExpectedDependencyTestSHA256

Write-Section "Windows Regression"

if ($SkipRegression) {
    Write-Skip "Windows regression explicitly skipped"
} elseif (-not $testIntegrity) {
    Write-Fail "Windows regression: test binary integrity not verified"
} else {
    $testPath = (Resolve-Path -LiteralPath $TestBinary).Path

    & $testPath `
        "-test.v" `
        "-test.count=1" `
        "-test.timeout=120s"

    if ($LASTEXITCODE -eq 0) {
        Write-Pass "Windows regression suite"
    } else {
        Write-Fail "Windows regression suite"
    }
}

Write-Section "Windows Gateway Regression"

if ($SkipRegression) {
    Write-Skip "Windows gateway regression explicitly skipped"
} elseif (-not $gatewayTestIntegrity) {
    Write-Fail "Windows gateway regression: test binary integrity not verified"
} else {
    $gatewayTestPath = (Resolve-Path -LiteralPath $GatewayTestBinary).Path

    & $gatewayTestPath `
        "-test.v" `
        "-test.count=1" `
        "-test.timeout=180s"

    if ($LASTEXITCODE -eq 0) {
        Write-Pass "Windows gateway regression suite"
    } else {
        Write-Fail "Windows gateway regression suite"
    }
}

Write-Section "Windows Dependency Diagnostic Regression"

if ($SkipRegression) {
    Write-Skip "Windows dependency regression explicitly skipped"
} elseif (-not $dependencyTestIntegrity) {
    Write-Fail "Windows dependency regression: test binary integrity not verified"
} else {
    $dependencyTestPath = (
        Resolve-Path -LiteralPath $DependencyTestBinary
    ).Path

    & $dependencyTestPath `
        "-test.v" `
        "-test.count=1" `
        "-test.timeout=120s"

    if ($LASTEXITCODE -eq 0) {
        Write-Pass "Windows dependency diagnostic regression suite"
    } else {
        Write-Fail "Windows dependency diagnostic regression suite"
    }
}

Write-Section "Structured Host Evidence"

$runtimeRequested = (
    -not [string]::IsNullOrWhiteSpace($HostLog) -or
    -not [string]::IsNullOrWhiteSpace($HostFileLog) -or
    -not [string]::IsNullOrWhiteSpace($HostExitReport) -or
    $RequireRecovery -or
    $RequireShutdown
)

if (-not $runtimeRequested) {
    Write-Skip "Structured runtime evidence not requested"
} else {
    try {
        Assert-EvidenceCondition (
            $RequireRecovery -and
            $RequireShutdown -and
            -not [string]::IsNullOrWhiteSpace($HostLog) -and
            -not [string]::IsNullOrWhiteSpace($HostFileLog) -and
            -not [string]::IsNullOrWhiteSpace($HostExitReport)
        ) "incomplete_native_acceptance_profile"

        $consolePath = (Resolve-Path -LiteralPath $HostLog).Path
        $filePath = (Resolve-Path -LiteralPath $HostFileLog).Path

        Assert-EvidenceCondition (
            $consolePath -ne $filePath
        ) "logging_sink_paths_must_differ"

        $consoleRecords = @(Read-HostEvidence -Path $HostLog)
        $fileRecords = @(Read-HostEvidence -Path $HostFileLog)

        Write-Pass "Console and file structured JSON evidence"

        Assert-HostLifecycleEvidence `
            -Records $consoleRecords `
            -RequireRecovery

        Write-Pass "Console runtime lifecycle and recovery"

        Assert-HostLifecycleEvidence `
            -Records $fileRecords `
            -RequireRecovery

        Write-Pass "File runtime lifecycle and recovery"

        Assert-HostFlowEvidence -Records $consoleRecords

        Write-Pass "Console TCP UDP policy and metric evidence"

        Assert-HostFlowEvidence -Records $fileRecords

        Write-Pass "File TCP UDP policy and metric evidence"

        Assert-MatchingHostEvidence `
            -ConsoleRecords $consoleRecords `
            -FileRecords $fileRecords

        Write-Pass "Matching critical logging sink evidence"

        Assert-HostExitEvidence `
            -Path $HostExitReport `
            -ConsoleLog $HostLog

        Write-Pass "Successful host process exit"
    } catch {
        # Do not dump raw operational records or configuration
        # details into the acceptance report.
        $reason = $_.Exception.Message

        if (
            $reason -cmatch
                '^[a-z_]+(?:: [a-z.]+| at line [0-9]+)?$'
        ) {
            Write-Host "Evidence failure category: $reason"
        }

        Write-Fail "Structured host acceptance validation"
    }
}

Write-Section "Summary"

Write-Host "Passed:  $script:Passed"
Write-Host "Failed:  $script:Failed"
Write-Host "Skipped: $script:Skipped"

Add-Content `
    -LiteralPath $ReportPath `
    -Value "1..$script:TestNumber" `
    -Encoding ASCII

Write-Host "Report:  $ReportPath"

if ($script:Failed -gt 0) {
    exit 1
}

exit 0
