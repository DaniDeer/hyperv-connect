$ErrorActionPreference = "Stop"

. "$PSScriptRoot\evidence.ps1"

$script:Passed = 0

$instance = "0123456789abcdef0123456789abcdef"
$vmReference = "abcdef0123456789abcdef0123456789"

$directory = Join-Path `
    ([System.IO.Path]::GetTempPath()) `
    ("hyperv-connect-evidence-" + [Guid]::NewGuid().ToString("N"))

$null = New-Item -ItemType Directory -Path $directory

function Assert-Equal {
    param($Actual, $Expected)

    if ($Actual -cne $Expected) {
        throw "unexpected_assertion_result"
    }
}

function New-EventJSON {
    param(
        [string]$Message,
        [hashtable]$Fields = @{}
    )

    $event = [ordered]@{
        time = "2026-01-01T00:00:00Z"
        level = "INFO"
        msg = $Message
        "service.name" = "hyperv-connect"
        "service.instance.id" = $instance
    }

    foreach ($key in $Fields.Keys) {
        $event[$key] = $Fields[$key]
    }

    return ($event | ConvertTo-Json -Compress -Depth 10)
}

function Write-EvidenceFixture {
    param([string[]]$Lines)

    $path = Join-Path $directory "evidence.jsonl"

    $encoding = New-Object System.Text.UTF8Encoding($false)

    [System.IO.File]::WriteAllLines(
        $path,
        $Lines,
        $encoding
    )

    return $path
}

function Assert-EvidenceRejected {
    param(
        [string]$Name,
        [string[]]$Lines,
        [string]$ExpectedFailure
    )

    $path = Write-EvidenceFixture -Lines $Lines
    $failure = $null

    try {
        $null = @(Read-HostEvidence -Path $path)
    } catch {
        $failure = $_.Exception.Message
    }

    if (
        $null -eq $failure -or
        -not $failure.StartsWith($ExpectedFailure)
    ) {
        throw "Evidence rejection failed: $Name"
    }

    if ($failure.Contains("private-diagnostic-canary")) {
        throw "Sensitive evidence content exposed"
    }

    Write-Host "[PASS] $Name"
    $script:Passed++
}

try {
    $hostEvent = New-EventJSON -Message "host.started"

    $runtimeEvent = New-EventJSON `
        -Message "runtime.started" `
        -Fields @{
            "vm.id" = $vmReference
            "runtime.id" = 1
        }

    $path = Write-EvidenceFixture -Lines @(
        $hostEvent,
        $runtimeEvent
    )

    $records = @(Read-HostEvidence -Path $path)

    Assert-Equal $records.Count 2
    Assert-Equal $records[0].msg "host.started"
    Assert-Equal $records[1].msg "runtime.started"
    Assert-Equal $records[1].'runtime.id' 1
    Assert-Equal $records[1].'vm.id' $vmReference

    Write-Host "[PASS] Valid structured evidence"
    $script:Passed++

    Assert-EvidenceRejected `
        -Name "Malformed JSON" `
        -Lines @('{"msg":"private-diagnostic-canary"') `
        -ExpectedFailure "invalid_evidence_json"

    Assert-EvidenceRejected `
        -Name "Unstructured diagnostic" `
        -Lines @("private-diagnostic-canary") `
        -ExpectedFailure "invalid_evidence_record"

    Assert-EvidenceRejected `
        -Name "JSON array instead of object" `
        -Lines @('[]') `
        -ExpectedFailure "invalid_evidence_record"

    Assert-EvidenceRejected `
        -Name "Empty record" `
        -Lines @($hostEvent, "") `
        -ExpectedFailure "empty_evidence_record"

    $foreignInstance = New-EventJSON `
        -Message "host.stopped" `
        -Fields @{
            "service.instance.id" =
                "ffffffffffffffffffffffffffffffff"
        }

    Assert-EvidenceRejected `
        -Name "Mixed process instances" `
        -Lines @($hostEvent, $foreignInstance) `
        -ExpectedFailure "mixed_process_instances"

    $invalidService = New-EventJSON `
        -Message "host.started" `
        -Fields @{
            "service.name" = "unexpected-service"
        }

    Assert-EvidenceRejected `
        -Name "Invalid service identity" `
        -Lines @($invalidService) `
        -ExpectedFailure "invalid_service_identity"

    $invalidInstance = New-EventJSON `
        -Message "host.started" `
        -Fields @{
            "service.instance.id" = "invalid"
        }

    Assert-EvidenceRejected `
        -Name "Invalid process reference" `
        -Lines @($invalidInstance) `
        -ExpectedFailure "invalid_instance_identity"

    $partialIdentity = New-EventJSON `
        -Message "runtime.started" `
        -Fields @{
            "vm.id" = $vmReference
        }

    Assert-EvidenceRejected `
        -Name "Incomplete runtime identity" `
        -Lines @($partialIdentity) `
        -ExpectedFailure "incomplete_runtime_identity"

    $rawVM = New-EventJSON `
        -Message "runtime.started" `
        -Fields @{
            "vm.id" = "00000000-0000-4000-8000-000000000001"
            "runtime.id" = 1
        }

    Assert-EvidenceRejected `
        -Name "Raw VM identifier" `
        -Lines @($rawVM) `
        -ExpectedFailure "invalid_vm_reference"

    foreach ($invalidID in @(0, -1, "1", 1.5)) {
        $invalidRuntime = New-EventJSON `
            -Message "runtime.started" `
            -Fields @{
                "vm.id" = $vmReference
                "runtime.id" = $invalidID
            }

        Assert-EvidenceRejected `
            -Name "Invalid runtime identifier" `
            -Lines @($invalidRuntime) `
            -ExpectedFailure "invalid_runtime_identity"
    }

    $independentFailure = (
        @{
            msg = "logging.diagnostics"
            level = "ERROR"
            "service.name" = "hyperv-connect"
            "file.delivery.failures" = 1
        } | ConvertTo-Json -Compress
    )

    Assert-EvidenceRejected `
        -Name "Independent logging failure" `
        -Lines @($hostEvent, $independentFailure) `
        -ExpectedFailure "logging_failure_reported"

    Write-Host ""
    Write-Host "$script:Passed evidence parser checks passed."
    Write-Host "PASS: Structured evidence parser regression."
} finally {
    Remove-Item -LiteralPath $directory -Recurse -Force
}
