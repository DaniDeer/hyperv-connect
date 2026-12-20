$ErrorActionPreference = "Stop"

. "$PSScriptRoot\exit-evidence.ps1"
. "$PSScriptRoot\evidence.ps1"

$directory = Join-Path (
    [System.IO.Path]::GetTempPath()
) ("hyperv-connect-exit-" + [Guid]::NewGuid().ToString("N"))

New-Item -ItemType Directory -Path $directory | Out-Null

$script:passed = 0


function Write-TestPass {
    param([string]$Name)

    $script:passed++

    Write-Host "[PASS] $Name"
}


function Assert-TestCondition {
    param(
        [bool]$Condition,
        [string]$Message
    )

    if (-not $Condition) {
        throw $Message
    }
}


function Assert-ExitRejected {
    param(
        [scriptblock]$Action,
        [string]$Expected
    )

    $failure = $null

    try {
        & $Action | Out-Null
    } catch {
        $failure = $_
    }

    if ($null -eq $failure) {
        throw "Expected operation to fail."
    }

    if (
        -not [string]::IsNullOrWhiteSpace($Expected) -and
        $failure.Exception.Message -notlike "*$Expected*"
    ) {
        throw "Unexpected failure: $($failure.Exception.Message)"
    }
}


function New-ExitTestFixture {
    param(
        [string]$Name,
        [int]$ExitCode = 0
    )

    $fixtureDirectory = Join-Path $directory $Name

    New-Item -ItemType Directory `
        -Path $fixtureDirectory | Out-Null

    $log = Join-Path $fixtureDirectory "console.log"
    $signal = Join-Path $fixtureDirectory "release"

    [System.IO.File]::WriteAllText(
        $log,
        "controlled test console evidence"
    )

    # Keep the child alive until the observer explicitly
    # releases it after acquiring its process handle.
    $escapedSignal = $signal.Replace("'", "''")

    $command = @"
`$deadline = [DateTime]::UtcNow.AddSeconds(60)

while (-not [System.IO.File]::Exists('$escapedSignal')) {
    if ([DateTime]::UtcNow -ge `$deadline) {
        exit 99
    }

    Start-Sleep -Milliseconds 50
}

exit $ExitCode
"@

    $encoded = [Convert]::ToBase64String(
        [System.Text.Encoding]::Unicode.GetBytes($command)
    )

    $process = Start-Process `
        -FilePath (Join-Path $PSHOME "powershell.exe") `
        -ArgumentList @(
            "-NoProfile",
            "-NonInteractive",
            "-EncodedCommand",
            $encoded
        ) `
        -WindowStyle Hidden `
        -PassThru

    return [PSCustomObject]@{
        Process = $process
        Console = $log
        Signal = $signal
        Report = "$log.exit.json"
    }
}


function Remove-ExitTestFixture {
    param($Fixture)

    try {
        if (-not $Fixture.Process.HasExited) {
            $Fixture.Process.Kill()

            if (-not $Fixture.Process.WaitForExit(5000)) {
                throw "Test process did not terminate."
            }
        }
    } finally {
        $Fixture.Process.Dispose()
    }
}


try {
    # Validate actual exit codes from real child processes.
    foreach ($expectedCode in @(0, 7)) {
        $fixture = New-ExitTestFixture `
            -Name "exit-$expectedCode" `
            -ExitCode $expectedCode

        try {
            $signalPath = $fixture.Signal

            $release = {
                [System.IO.File]::WriteAllText(
                    $signalPath,
                    "release"
                )
            }.GetNewClosure()

            $actualCode = Wait-ObservedHostExit `
                -Process $fixture.Process `
                -ConsoleLog $fixture.Console `
                -TimeoutSeconds 30 `
                -OnReady $release

            Assert-TestCondition (
                $actualCode -eq $expectedCode
            ) "Unexpected actual process exit code."

            $report = Get-Content `
                -LiteralPath $fixture.Report `
                -Raw | ConvertFrom-Json

            Assert-TestCondition (
                $report.schemaVersion -eq 1 -and
                $report.exitCode -eq $expectedCode
            ) "Unexpected exit report."

            Write-TestPass "Actual process exit code $expectedCode"

            $expectedHash = (
                Get-FileHash `
                    -LiteralPath $fixture.Console `
                    -Algorithm SHA256
            ).Hash

            Assert-TestCondition (
                $report.consoleSHA256 -eq $expectedHash
            ) "Incorrect console evidence hash."

            Write-TestPass "Console SHA256 for exit code $expectedCode"

            if ($expectedCode -eq 0) {
                Assert-HostExitEvidence `
                    -Path $fixture.Report `
                    -ConsoleLog $fixture.Console

                Write-TestPass "Generated report accepted by validator"

                Add-Content `
                    -LiteralPath $fixture.Console `
                    -Value "modified evidence"

                Assert-ExitRejected `
                    -Expected "host_exit_evidence_hash_mismatch" `
                    -Action {
                        Assert-HostExitEvidence `
                            -Path $fixture.Report `
                            -ConsoleLog $fixture.Console
                    }

                Write-TestPass "Modified console evidence rejected"
            } else {
                Assert-ExitRejected `
                    -Expected "unsuccessful_host_exit" `
                    -Action {
                        Assert-HostExitEvidence `
                            -Path $fixture.Report `
                            -ConsoleLog $fixture.Console
                    }

                Write-TestPass "Nonzero exit report rejected by validator"
            }
        } finally {
            Remove-ExitTestFixture -Fixture $fixture
        }
    }

    # A timeout must not be interpreted as process completion.
    $fixture = New-ExitTestFixture -Name "timeout"

    try {
        Assert-ExitRejected `
            -Expected "host_exit_observation_timeout" `
            -Action {
                Wait-ObservedHostExit `
                    -Process $fixture.Process `
                    -ConsoleLog $fixture.Console `
                    -TimeoutSeconds 1
            }

        Assert-TestCondition (
            -not (Test-Path -LiteralPath $fixture.Report)
        ) "Timeout unexpectedly created an exit report."

        Assert-TestCondition (
            -not $fixture.Process.HasExited
        ) "Test process terminated unexpectedly."

        Write-TestPass "Observation timeout creates no report"
    } finally {
        Remove-ExitTestFixture -Fixture $fixture
    }

    # Preserve preexisting evidence.
    $fixture = New-ExitTestFixture -Name "existing-report"

    try {
        [System.IO.File]::WriteAllText(
            $fixture.Report,
            "original report"
        )

        Assert-ExitRejected `
            -Expected "exit_report_already_exists" `
            -Action {
                Wait-ObservedHostExit `
                    -Process $fixture.Process `
                    -ConsoleLog $fixture.Console
            }

        Assert-TestCondition (
            [System.IO.File]::ReadAllText($fixture.Report) -eq
            "original report"
        ) "Existing report was modified."

        Write-TestPass "Preexisting exit report preserved"
    } finally {
        Remove-ExitTestFixture -Fixture $fixture
    }

    # Simulate another observer publishing a report between
    # initial validation and final report publication.
    $fixture = New-ExitTestFixture -Name "report-collision"

    try {
        $signalPath = $fixture.Signal
        $reportPath = $fixture.Report

        $release = {
            [System.IO.File]::WriteAllText(
                $reportPath,
                "competing report"
            )

            [System.IO.File]::WriteAllText(
                $signalPath,
                "release"
            )
        }.GetNewClosure()

        Assert-ExitRejected -Action {
            Wait-ObservedHostExit `
                -Process $fixture.Process `
                -ConsoleLog $fixture.Console `
                -TimeoutSeconds 30 `
                -OnReady $release
        }

        Assert-TestCondition (
            $fixture.Process.HasExited -and
            $fixture.Process.ExitCode -eq 0
        ) "Collision test process did not exit successfully."

        Assert-TestCondition (
            [System.IO.File]::ReadAllText($fixture.Report) -eq
            "competing report"
        ) "Competing report was modified."

        $temporaryFiles = @(
            Get-ChildItem `
                -LiteralPath (Split-Path $fixture.Report) `
                -Filter "*.tmp"
        )

        Assert-TestCondition (
            $temporaryFiles.Count -eq 0
        ) "Temporary report was not removed."

        Write-TestPass "Concurrent exit report preserved"
    } finally {
        Remove-ExitTestFixture -Fixture $fixture
    }

    # Exclusive ownership must prevent premature hashing.
    $lockedLog = Join-Path $directory "locked.log"

    [System.IO.File]::WriteAllText(
        $lockedLog,
        "locked console evidence"
    )

    $expectedHash = (
        Get-FileHash -LiteralPath $lockedLog -Algorithm SHA256
    ).Hash

    $lock = [System.IO.File]::Open(
        $lockedLog,
        [System.IO.FileMode]::Open,
        [System.IO.FileAccess]::ReadWrite,
        [System.IO.FileShare]::None
    )

    try {
        Assert-ExitRejected `
            -Expected "console_log_release_timeout" `
            -Action {
                Get-ClosedConsoleSHA256 `
                    -Path $lockedLog `
                    -TimeoutSeconds 1
            }

        Write-TestPass "Locked console file cannot be hashed"
    } finally {
        $lock.Dispose()
    }

    $actualHash = Get-ClosedConsoleSHA256 -Path $lockedLog

    Assert-TestCondition (
        $actualHash -eq $expectedHash
    ) "Hash after file release is incorrect."

    Write-TestPass "Released console file hashed successfully"

    $emptyLog = Join-Path $directory "empty.log"

    [System.IO.File]::WriteAllText($emptyLog, "")

    Assert-ExitRejected `
        -Expected "empty_console_log" `
        -Action {
            Get-ClosedConsoleSHA256 -Path $emptyLog
        }

    Write-TestPass "Empty console evidence rejected"

    Write-Host ""
    Write-Host "$script:passed exit evidence checks passed."
    Write-Host "PASS: Complete exit evidence regression."
} finally {
    Remove-Item -LiteralPath $directory -Recurse -Force
}
