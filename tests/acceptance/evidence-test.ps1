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

function New-RuntimeLifecycleFixture {
    param(
        [int]$RuntimeID,
        [switch]$FinalRuntime
    )

    $identity = @{
        "vm.id" = $vmReference
        "runtime.id" = $RuntimeID
    }

    New-EventJSON -Message "vm.connected" -Fields $identity

    New-EventJSON `
        -Message "network.ipv4.gateway.enabled" `
        -Fields $identity

    New-EventJSON `
        -Message "dns.resolver.configured" `
        -Fields ($identity + @{ mode = "host" })

    $services = @(
        @{ "service.kind" = "dhcp"; protocol = "udp" },
        @{ "service.kind" = "dns"; protocol = "udp" },
        @{ "service.kind" = "dns"; protocol = "tcp" },
        @{ "service.kind" = "http"; protocol = "tcp" },
        @{ "service.kind" = "udp"; protocol = "udp" }
    )

    foreach ($service in $services) {
        New-EventJSON `
            -Message "service.started" `
            -Fields (
                $identity + $service + @{
                    component = "gateway.service"
                }
            )
    }

    New-EventJSON -Message "runtime.started" -Fields $identity

    New-EventJSON `
        -Message "runtime.transport.established" `
        -Fields $identity

    if ($FinalRuntime) {
        New-EventJSON -Message "host.shutdown.requested"
    }

    New-EventJSON `
        -Message "runtime.transport.ended" `
        -Fields ($identity + @{ outcome = "interrupted" })

    New-EventJSON `
        -Message "runtime.stopping" `
        -Fields ($identity + @{ active_handlers = 0 })

    $steps = @(
        "close transport",
        "stop internal services",
        "drain admitted handlers",
        "drain service workers",
        "destroy network stack"
    )

    foreach ($step in $steps) {
        New-EventJSON `
            -Message "runtime.shutdown.step.started" `
            -Fields ($identity + @{ step = $step })

        if ($step -eq "stop internal services") {
            foreach ($service in $services) {
                New-EventJSON `
                    -Message "service.stopped" `
                    -Fields (
                        $identity + $service + @{
                            component = "gateway.service"
                        }
                    )
            }
        }

        New-EventJSON `
            -Message "runtime.shutdown.step.completed" `
            -Fields (
                $identity + @{
                    step = $step
                    duration_ns = 100
                }
            )
    }

    New-EventJSON `
        -Message "metrics.snapshot" `
        -Fields (
            $identity + @{
                trigger = "shutdown"
                component = "observability"
                snapshot = @{
                    schemaVersion = 1
                    service = "hyperv-connect"
                    metrics = @()
                }
            }
        )

    New-EventJSON `
        -Message "runtime.stopped" `
        -Fields (
            $identity + @{
                active_handlers = 0
                duration_ns = 1000
            }
        )

    New-EventJSON `
        -Message "runtime.cleanup.completed" `
        -Fields $identity
}

function New-HostLifecycleFixture {
    New-EventJSON `
        -Message "host.started" `
        -Fields @{
            "configuration.mode" = "declarative"
            "forwarding.mode" = "authorized external test"
            authorized_vms = 1
            "external_tcp.enabled" = $true
            "external_udp.enabled" = $true
        }

    New-RuntimeLifecycleFixture -RuntimeID 1

    New-RuntimeLifecycleFixture `
        -RuntimeID 2 `
        -FinalRuntime

    New-EventJSON -Message "host.stopped"
}

function Assert-LifecycleRejected {
    param(
        [string]$Name,
        [object[]]$Records,
        [string]$ExpectedFailure
    )

    $failure = $null

    try {
        Assert-HostLifecycleEvidence `
            -Records $Records `
            -RequireRecovery
    } catch {
        $failure = $_.Exception.Message
    }

    if (
        $null -eq $failure -or
        -not $failure.StartsWith($ExpectedFailure)
    ) {
        throw "Lifecycle rejection failed: $Name"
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

    $fixture = @(New-HostLifecycleFixture)

    $path = Write-EvidenceFixture -Lines $fixture

    $lifecycleRecords = @(Read-HostEvidence -Path $path)

    Assert-HostLifecycleEvidence `
        -Records $lifecycleRecords `
        -RequireRecovery

    Write-Host "[PASS] Complete runtime recovery and shutdown"
    $script:Passed++

    $missingCleanup = @(
        $lifecycleRecords | Where-Object {
            -not (
                $_.msg -ceq "runtime.cleanup.completed" -and
                $_.'runtime.id' -eq 1
            )
        }
    )

    Assert-LifecycleRejected `
        -Name "Missing previous runtime cleanup" `
        -Records $missingCleanup `
        -ExpectedFailure "missing_required_event"

    $missingSnapshot = @(
        $lifecycleRecords | Where-Object {
            -not (
                $_.msg -ceq "metrics.snapshot" -and
                $_.'runtime.id' -eq 2
            )
        }
    )

    Assert-LifecycleRejected `
        -Name "Missing shutdown snapshot" `
        -Records $missingSnapshot `
        -ExpectedFailure "missing_unique_shutdown_snapshot"

    $missingService = @(
        $lifecycleRecords | Where-Object {
            -not (
                $_.msg -ceq "service.stopped" -and
                $_.'service.kind' -ceq "dns" -and
                $_.protocol -ceq "tcp" -and
                $_.'runtime.id' -eq 1
            )
        }
    )

    Assert-LifecycleRejected `
        -Name "Incomplete DNS service shutdown" `
        -Records $missingService `
        -ExpectedFailure "incomplete_service_lifecycle"

    $missingStep = @(
        $lifecycleRecords | Where-Object {
            -not (
                $_.msg -ceq "runtime.shutdown.step.completed" -and
                $_.step -ceq "destroy network stack" -and
                $_.'runtime.id' -eq 1
            )
        }
    )

    Assert-LifecycleRejected `
        -Name "Incomplete shutdown steps" `
        -Records $missingStep `
        -ExpectedFailure "incomplete_runtime_shutdown_steps"

    $missingRecovery = @(
        $lifecycleRecords | Where-Object {
            $_.'runtime.id' -ne 2
        }
    )

    Assert-LifecycleRejected `
        -Name "Missing recovered runtime" `
        -Records $missingRecovery `
        -ExpectedFailure "missing_runtime_recovery"

    $activeHandlers = @(Read-HostEvidence -Path $path)

    foreach ($event in $activeHandlers) {
        if (
            $event.msg -ceq "runtime.stopped" -and
            $event.'runtime.id' -eq 2
        ) {
            $event.active_handlers = 1
        }
    }

    Assert-LifecycleRejected `
        -Name "Remaining active runtime handlers" `
        -Records $activeHandlers `
        -ExpectedFailure "remaining_active_handlers"

    $mixedVM = @(Read-HostEvidence -Path $path)

    foreach ($event in $mixedVM) {
        if ($event.'runtime.id' -eq 2) {
            $event.'vm.id' = "ffffffffffffffffffffffffffffffff"
        }
    }

    Assert-LifecycleRejected `
        -Name "Recovery connected a different VM" `
        -Records $mixedVM `
        -ExpectedFailure "mixed_vm_references"

    $invalidOrder = @(Read-HostEvidence -Path $path)

    foreach ($event in $invalidOrder) {
        if (
            $event.msg -ceq "runtime.shutdown.step.completed" -and
            $event.step -ceq "close transport" -and
            $event.'runtime.id' -eq 1
        ) {
            $event.step = "destroy network stack"
        }
    }

    Assert-LifecycleRejected `
        -Name "Unexpected shutdown step order" `
        -Records $invalidOrder `
        -ExpectedFailure "invalid_runtime_shutdown_step_order"

    $runtimeFailure = @(Read-HostEvidence -Path $path)

    foreach ($event in $runtimeFailure) {
        if ($event.msg -ceq "runtime.stopped") {
            $event.msg = "runtime.shutdown.failed"
            $event.level = "ERROR"
            break
        }
    }

    Assert-LifecycleRejected `
        -Name "Unexpected runtime shutdown failure" `
        -Records $runtimeFailure `
        -ExpectedFailure "unexpected_lifecycle_failure"

    Write-Host ""
    Write-Host "$script:Passed evidence checks passed."
    Write-Host "PASS: Structured evidence parser regression."
} finally {
    Remove-Item -LiteralPath $directory -Recurse -Force
}
