param(
    [string]$ReportPath = ".\host-acceptance.tap",
    [string]$HostBinary = ".\hyperv-connect-host.exe",
    [string]$TestBinary = ".\hyperv-connect-host.test.exe",
    [string]$GatewayTestBinary = ".\hyperv-connect-gateway.test.exe",
    [string]$DependencyTestBinary = ".\hyperv-connect-dependencylog.test.exe",
    [string]$HostLog = "",
    [string]$ExpectedHostSHA256 = "",
    [string]$ExpectedTestSHA256 = "",
    [string]$ExpectedGatewayTestSHA256 = "",
    [string]$ExpectedDependencyTestSHA256 = "",
    [switch]$RequireRecovery,
    [switch]$RequireShutdown,
    [switch]$SkipRegression
)

$ErrorActionPreference = "Stop"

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
        return
    }

    $hash = (Get-FileHash `
        -LiteralPath $Path `
        -Algorithm SHA256).Hash

    Write-Host "$Name SHA256: $hash"

    if ([string]::IsNullOrWhiteSpace($ExpectedHash)) {
        Write-Skip "$Name hash comparison: no expected hash"
        return
    }

    if ($hash -eq $ExpectedHash) {
        Write-Pass "$Name binary integrity"
    } else {
        Write-Fail "$Name binary integrity"
    }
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

Test-BinaryIntegrity `
    -Name "Host" `
    -Path $HostBinary `
    -ExpectedHash $ExpectedHostSHA256

Test-BinaryIntegrity `
    -Name "Test" `
    -Path $TestBinary `
    -ExpectedHash $ExpectedTestSHA256

Test-BinaryIntegrity `
    -Name "Gateway test" `
    -Path $GatewayTestBinary `
    -ExpectedHash $ExpectedGatewayTestSHA256

Test-BinaryIntegrity `
    -Name "Dependency diagnostic test" `
    -Path $DependencyTestBinary `
    -ExpectedHash $ExpectedDependencyTestSHA256

Write-Section "Windows Regression"

if ($SkipRegression) {
    Write-Skip "Windows regression explicitly skipped"
} elseif (-not (
    Test-Path -LiteralPath $TestBinary -PathType Leaf
)) {
    Write-Fail "Windows regression: test binary missing"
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
} elseif (-not (
    Test-Path -LiteralPath $GatewayTestBinary -PathType Leaf
)) {
    Write-Fail "Windows gateway regression: test binary missing"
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
} elseif (-not (
    Test-Path -LiteralPath $DependencyTestBinary -PathType Leaf
)) {
    Write-Fail "Windows dependency regression: test binary missing"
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

Write-Section "Host Runtime Evidence"

if ([string]::IsNullOrWhiteSpace($HostLog)) {
    Write-Skip "Host runtime evidence: no log configured"
} elseif (-not (
    Test-Path -LiteralPath $HostLog -PathType Leaf
)) {
    Write-Fail "Host runtime log not found"
} else {
    $content = Get-Content -LiteralPath $HostLog -Raw

    $markers = @(
        @{
            Name = "Declarative configuration"
            Value = "Configuration mode: declarative"
        },
        @{
            Name = "Authorized VM connection"
            Value = "Authorized VM connected:"
        },
        @{
            Name = "Generic IPv4 gateway"
            Value = "Generic IPv4 gateway enabled"
        },
        @{
            Name = "Ethernet transport"
            Value = "Ethernet transport established"
        },
        @{
            Name = "DHCP service"
            Value = "DHCP service started:"
        },
        @{
            Name = "Native DNS resolver"
            Value = "DNS resolver: native host"
        },
        @{
            Name = "DNS TCP service"
            Value = "DNS TCP service:"
        },
        @{
            Name = "DNS UDP service"
            Value = "DNS UDP service:"
        }
    )

    foreach ($marker in $markers) {
        if ($content.Contains($marker.Value)) {
            Write-Pass $marker.Name
        } else {
            Write-Fail $marker.Name
        }
    }

    Write-Skip "Protocol policy evidence requires separate controlled flow validation"
}

Write-Section "Runtime Lifecycle"

if (-not $RequireRecovery -and -not $RequireShutdown) {
    Write-Skip "Lifecycle verification not requested"
} elseif (
    [string]::IsNullOrWhiteSpace($HostLog) -or
    -not (Test-Path -LiteralPath $HostLog -PathType Leaf)
) {
    Write-Fail "Lifecycle verification requires a runtime log"
} else {
    $content = Get-Content -LiteralPath $HostLog -Raw

    $connections = [regex]::Matches(
        $content,
        "Authorized VM connected: runtime=(\d+)"
    )

    $completed = [regex]::Matches(
        $content,
        "VM runtime cleanup completed: runtime=(\d+)"
    )

    $transportCount = [regex]::Matches(
        $content,
        "Ethernet transport established"
    ).Count

    Write-Host "Authorized connections: $($connections.Count)"
    Write-Host "Established transports: $transportCount"
    Write-Host "Completed runtimes: $($completed.Count)"

    if ($RequireRecovery) {
        $recovered = $false

        for ($i = 1; $i -lt $connections.Count; $i++) {
            $previous = $connections[$i - 1]
            $current = $connections[$i]

            $previousID = $previous.Groups[1].Value
            $currentID = $current.Groups[1].Value

            if ($previousID -eq $currentID) {
                continue
            }

            foreach ($cleanup in $completed) {
                if (
                    $cleanup.Groups[1].Value -eq $previousID -and
                    $cleanup.Index -gt $previous.Index -and
                    $cleanup.Index -lt $current.Index
                ) {
                    $recovered = $true
                    break
                }
            }

            if ($recovered) {
                break
            }
        }

        if ($recovered -and $transportCount -ge 2) {
            Write-Pass "Transport recovery after runtime cleanup"
        } else {
            Write-Fail "Transport recovery not verified"
        }
    }

    if ($RequireShutdown) {
        $shutdownSteps = @(
            "close transport",
            "stop internal services",
            "drain admitted handlers",
            "drain service workers",
            "destroy network stack"
        )

        $shutdownIndex = $content.LastIndexOf(
            "Host process shutdown requested"
        )

        if ($shutdownIndex -lt 0) {
            Write-Fail "Controlled shutdown not requested"
        } else {
            Write-Pass "Controlled shutdown requested"

            $shutdownLog = $content.Substring($shutdownIndex)

            foreach ($step in $shutdownSteps) {
                $marker = 'VM runtime shutdown step completed: step="' +
                    $step + '"'

                if ($shutdownLog.Contains($marker)) {
                    Write-Pass "Shutdown step: $step"
                } else {
                    Write-Fail "Shutdown step: $step"
                }
            }

            if ($shutdownLog -match
                "VM runtime stopped:[^\r\n]*active_handlers=0(?:\s|$)") {
                Write-Pass "No remaining active handlers"
            } else {
                Write-Fail "Handler cleanup not verified"
            }

            if ($shutdownLog.Contains("Host process stopped")) {
                Write-Pass "Host process stopped cleanly"
            } else {
                Write-Fail "Clean process termination not verified"
            }
        }
    }

    if ($content -match
        "runtime shutdown failed|runtime initialization cleanup failed|shutdown step failed|Host process failed") {
        Write-Fail "Runtime lifecycle errors detected"
    } else {
        Write-Pass "No recorded runtime lifecycle failures"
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
