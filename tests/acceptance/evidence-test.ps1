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

function Assert-EvidenceFileReleased {
    param([string]$Path)

    $stream = $null

    try {
        $stream = [System.IO.File]::Open(
            $Path,
            [System.IO.FileMode]::Open,
            [System.IO.FileAccess]::Read,
            [System.IO.FileShare]::None
        )
    } catch {
        throw "evidence_file_handle_not_released"
    } finally {
        if ($null -ne $stream) {
            $stream.Dispose()
        }
    }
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

    Assert-EvidenceFileReleased -Path $path

    Write-Host "[PASS] $Name"
    $script:Passed++
}

function New-MetricFixture {
    param(
        [string]$Metric,
        [string]$Protocol,
        [long]$Value,
        [string]$Dimension = "",
        [string]$DimensionValue = "",
        [bool]$Monotonic = $true
    )

    $attributes = @{
        protocol = $Protocol
    }

    if ($Dimension -ne "") {
        $attributes[$Dimension] = $DimensionValue
    }

    return @{
        name = "hyperv_connect.$Metric"
        type = "sum"
        temporality = "cumulative"
        monotonic = $Monotonic
        attributes = $attributes
        value = $Value
    }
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

    $forwarder = $identity + @{
        component = "forwarder"
    }

    for ($i = 0; $i -lt 2; $i++) {
        New-EventJSON `
            -Message "flow.closed" `
            -Fields (
                $forwarder + @{
                    protocol = "tcp"
                    mode = "authorized external test"
                    outcome = "success"
                    sent_bytes = 0
                    received_bytes = 0
                }
            )
    }

    $datagrams = 3
    $udpOutcome = "idle_timeout"

    if ($FinalRuntime) {
        $datagrams = 1
        $udpOutcome = "cancelled"

        New-EventJSON `
            -Message "metrics.snapshot" `
            -Fields (
                $identity + @{
                    component = "observability"
                    trigger = "periodic"
                    snapshot = @{
                        schemaVersion = 1
                        service = "hyperv-connect"
                        metrics = @(
                            New-MetricFixture `
                                -Metric "flow.active" `
                                -Protocol "udp" `
                                -Value 1 `
                                -Monotonic $false
                        )
                    }
                }
            )

        New-EventJSON -Message "host.shutdown.requested"
    } else {
        foreach ($protocol in @("tcp", "udp")) {
            New-EventJSON `
                -Message "flow.rejected" `
                -Fields (
                    $forwarder + @{
                        protocol = $protocol
                        reason = "policy"
                    }
                )
        }
    }

    New-EventJSON `
        -Message "flow.closed" `
        -Fields (
            $forwarder + @{
                protocol = "udp"
                mode = "authorized external test"
                outcome = $udpOutcome
                sent_datagrams = $datagrams
                received_datagrams = $datagrams
                sent_bytes = 29 * $datagrams
                received_bytes = 120 * $datagrams
            }
        )

    $metrics = @(
        New-MetricFixture `
            -Metric "flow.active" `
            -Protocol "tcp" `
            -Value 0 `
            -Monotonic $false

        New-MetricFixture `
            -Metric "flow.active" `
            -Protocol "udp" `
            -Value 0 `
            -Monotonic $false

        New-MetricFixture `
            -Metric "flow.completed" `
            -Protocol "tcp" `
            -Value 2 `
            -Dimension "outcome" `
            -DimensionValue "success"

        New-MetricFixture `
            -Metric "flow.completed" `
            -Protocol "udp" `
            -Value 1 `
            -Dimension "outcome" `
            -DimensionValue $udpOutcome

        foreach ($direction in @("outbound", "inbound")) {
            New-MetricFixture `
                -Metric "flow.datagrams" `
                -Protocol "udp" `
                -Value $datagrams `
                -Dimension "direction" `
                -DimensionValue $direction

            $bytes = 29 * $datagrams

            if ($direction -eq "inbound") {
                $bytes = 120 * $datagrams
            }

            New-MetricFixture `
                -Metric "flow.bytes" `
                -Protocol "udp" `
                -Value $bytes `
                -Dimension "direction" `
                -DimensionValue $direction
        }

        if (-not $FinalRuntime) {
            foreach ($protocol in @("tcp", "udp")) {
                New-MetricFixture `
                    -Metric "flow.rejections" `
                    -Protocol $protocol `
                    -Value 1 `
                    -Dimension "reason" `
                    -DimensionValue "policy"
            }
        }
    )

    $transportEndReason = "peer_eof"

    if ($FinalRuntime) {
        $transportEndReason = "shutdown_closed"
    }

    New-EventJSON `
        -Message "runtime.transport.ended" `
        -Fields (
            $identity + @{
                outcome = "interrupted"
                reason = $transportEndReason
            }
        )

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
                    metrics = $metrics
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

function Assert-ValidationRejected {
    param(
        [string]$Name,
        [scriptblock]$Action,
        [string]$ExpectedFailure
    )

    $failure = $null

    try {
        & $Action
    } catch {
        $failure = $_.Exception.Message
    }

    if (
        $null -eq $failure -or
        -not $failure.StartsWith($ExpectedFailure)
    ) {
        throw "Evidence validation regression failed: $Name"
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

    Assert-EvidenceFileReleased -Path $path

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


    $invalidServiceTypes = @(
        @{ Name = "Empty array"; Value = @() }
        @{ Name = "Single-element array"; Value = @("hyperv-connect") }
        @{ Name = "Mixed array"; Value = @("hyperv-connect", "other") }
        @{ Name = "Numeric value"; Value = 1 }
        @{ Name = "Null value"; Value = $null }
    )

    foreach ($case in $invalidServiceTypes) {
        $invalidServiceType = New-EventJSON `
            -Message "host.started" `
            -Fields @{
                "service.name" = $case.Value
            }

        Assert-EvidenceRejected `
            -Name "Non-string service identity: $($case.Name)" `
            -Lines @($invalidServiceType) `
            -ExpectedFailure "invalid_service_identity"
    }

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

    $completeRecords = @(Read-HostEvidence -Path $path)

    Assert-HostLifecycleEvidence `
        -Records $completeRecords `
        -RequireRecovery

    Assert-HostFlowEvidence -Records $completeRecords

    Write-Host "[PASS] Complete native flow and metric evidence"
    $script:Passed++

    $missingTCP = @(
        $completeRecords | Where-Object {
            -not (
                $_.msg -ceq "flow.closed" -and
                $_.protocol -ceq "tcp" -and
                $_."runtime.id" -eq 1
            )
        }
    )

    Assert-ValidationRejected `
        -Name "Missing successful TCP flows" `
        -ExpectedFailure "insufficient_successful_tcp_flows" `
        -Action {
            Assert-HostFlowEvidence -Records $missingTCP
        }

    $missingPolicy = @(
        $completeRecords | Where-Object {
            -not (
                $_.msg -ceq "flow.rejected" -and
                $_.protocol -ceq "udp"
            )
        }
    )

    Assert-ValidationRejected `
        -Name "Missing UDP policy rejection" `
        -ExpectedFailure "missing_policy_rejection" `
        -Action {
            Assert-HostFlowEvidence -Records $missingPolicy
        }

    $missingTransfer = @(Read-HostEvidence -Path $path)

    foreach ($event in $missingTransfer) {
        if (
            $event.msg -ceq "flow.closed" -and
            $event.protocol -ceq "udp" -and
            $event."runtime.id" -eq 1
        ) {
            $event.received_datagrams = 0
        }
    }

    Assert-ValidationRejected `
        -Name "Missing bidirectional UDP transfer" `
        -ExpectedFailure "missing_bidirectional_udp_transfer" `
        -Action {
            Assert-HostFlowEvidence -Records $missingTransfer
        }

    $activeFlows = @(Read-HostEvidence -Path $path)

    foreach ($event in $activeFlows) {
        if (
            $event.msg -ceq "metrics.snapshot" -and
            $event.trigger -ceq "shutdown"
        ) {
            foreach ($point in $event.snapshot.metrics) {
                if (
                    $point.name -ceq "hyperv_connect.flow.active" -and
                    $point.attributes.protocol -ceq "udp"
                ) {
                    $point.value = 1
                }
            }
        }
    }

    Assert-ValidationRejected `
        -Name "Remaining active UDP flow metrics" `
        -ExpectedFailure "remaining_active_flows" `
        -Action {
            Assert-HostFlowEvidence -Records $activeFlows
        }

    $missingMetric = @(Read-HostEvidence -Path $path)

    foreach ($event in $missingMetric) {
        if (
            $event.msg -ceq "metrics.snapshot" -and
            $event.trigger -ceq "shutdown"
        ) {
            $event.snapshot.metrics = @(
                $event.snapshot.metrics | Where-Object {
                    $_.name -cne "hyperv_connect.flow.active"
                }
            )
        }
    }

    Assert-ValidationRejected `
        -Name "Missing final active flow metrics" `
        -ExpectedFailure "missing_unique_metric_point" `
        -Action {
            Assert-HostFlowEvidence -Records $missingMetric
        }

    $inconsistentTransfer = @(Read-HostEvidence -Path $path)

    foreach ($event in $inconsistentTransfer) {
        if (
            $event.msg -ceq "metrics.snapshot" -and
            $event.trigger -ceq "shutdown" -and
            $event."runtime.id" -eq 1
        ) {
            foreach ($point in $event.snapshot.metrics) {
                if (
                    $point.name -ceq "hyperv_connect.flow.datagrams" -and
                    $point.attributes.direction -ceq "inbound"
                ) {
                    $point.value = 1
                }
            }
        }
    }

    Assert-ValidationRejected `
        -Name "UDP audit and metric counter mismatch" `
        -ExpectedFailure "inconsistent_udp_transfer_evidence" `
        -Action {
            Assert-HostFlowEvidence -Records $inconsistentTransfer
        }

    $missingPeriodic = @(
        $completeRecords | Where-Object {
            -not (
                $_.msg -ceq "metrics.snapshot" -and
                $_.trigger -ceq "periodic"
            )
        }
    )

    Assert-ValidationRejected `
        -Name "Missing active UDP snapshot" `
        -ExpectedFailure "missing_active_udp_snapshot" `
        -Action {
            Assert-HostFlowEvidence -Records $missingPeriodic
        }

    $missingIdle = @(Read-HostEvidence -Path $path)

    foreach ($event in $missingIdle) {
        if (
            $event.msg -ceq "flow.closed" -and
            $event.protocol -ceq "udp" -and
            $event."runtime.id" -eq 1
        ) {
            $event.outcome = "cancelled"
        }
    }

    Assert-ValidationRejected `
        -Name "Missing UDP idle timeout" `
        -ExpectedFailure "missing_udp_idle_timeout" `
        -Action {
            Assert-HostFlowEvidence -Records $missingIdle
        }

    $missingCancellation = @(Read-HostEvidence -Path $path)

    foreach ($event in $missingCancellation) {
        if (
            $event.msg -ceq "flow.closed" -and
            $event.protocol -ceq "udp" -and
            $event."runtime.id" -eq 2
        ) {
            $event.outcome = "idle_timeout"
        }
    }

    Assert-ValidationRejected `
        -Name "Missing UDP shutdown cancellation" `
        -ExpectedFailure "missing_udp_shutdown_cancellation" `
        -Action {
            Assert-HostFlowEvidence -Records $missingCancellation
        }


    function Move-EvidenceEventAfter {
        param(
            [object[]]$Records,
            [scriptblock]$Moving,
            [scriptblock]$Anchor
        )

        $selected = @($Records | Where-Object $Moving)
        $anchors = @($Records | Where-Object $Anchor)

        if ($selected.Count -ne 1 -or $anchors.Count -ne 1) {
            throw "Unexpected evidence fixture event selection"
        }

        foreach ($record in $Records) {
            if ([object]::ReferenceEquals($record, $selected[0])) {
                continue
            }

            $record

            if ([object]::ReferenceEquals($record, $anchors[0])) {
                $selected[0]
            }
        }
    }

    $lateRequestSource = @(Read-HostEvidence -Path $path)

    foreach ($event in $lateRequestSource) {
        if (
            $event.msg -ceq "runtime.transport.ended" -and
            $event.'runtime.id' -eq 2
        ) {
            $event.reason = "peer_eof"
        }
    }

    $lateRequest = @(
        Move-EvidenceEventAfter `
            -Records $lateRequestSource `
            -Moving {
                $_.msg -ceq "host.shutdown.requested"
            } `
            -Anchor {
                $_.msg -ceq "runtime.cleanup.completed" -and
                $_.'runtime.id' -eq 2
            }
    )

    Assert-LifecycleRejected `
        -Name "Shutdown requested after final runtime cleanup" `
        -Records $lateRequest `
        -ExpectedFailure "shutdown_after_final_transport_end"

    $earlyCancellation = @(
        Move-EvidenceEventAfter `
            -Records $completeRecords `
            -Moving {
                $_.msg -ceq "flow.closed" -and
                $_.protocol -ceq "udp" -and
                $_.outcome -ceq "cancelled" -and
                $_.'runtime.id' -eq 2
            } `
            -Anchor {
                $_.msg -ceq "metrics.snapshot" -and
                $_.trigger -ceq "periodic" -and
                $_.'runtime.id' -eq 2
            }
    )

    Assert-ValidationRejected `
        -Name "UDP cancellation before host shutdown request" `
        -ExpectedFailure "missing_udp_shutdown_cancellation" `
        -Action {
            Assert-HostFlowEvidence -Records $earlyCancellation
        }

    $lateActiveSnapshot = @(
        Move-EvidenceEventAfter `
            -Records $completeRecords `
            -Moving {
                $_.msg -ceq "metrics.snapshot" -and
                $_.trigger -ceq "periodic" -and
                $_.'runtime.id' -eq 2
            } `
            -Anchor {
                $_.msg -ceq "host.shutdown.requested"
            }
    )

    Assert-ValidationRejected `
        -Name "Active UDP snapshot after shutdown request" `
        -ExpectedFailure "missing_active_udp_snapshot" `
        -Action {
            Assert-HostFlowEvidence -Records $lateActiveSnapshot
        }

    $lateServiceStart = @(
        Move-EvidenceEventAfter `
            -Records $completeRecords `
            -Moving {
                $_.msg -ceq "service.started" -and
                $_.'service.kind' -ceq "dns" -and
                $_.protocol -ceq "tcp" -and
                $_.'runtime.id' -eq 1
            } `
            -Anchor {
                $_.msg -ceq "runtime.started" -and
                $_.'runtime.id' -eq 1
            }
    )

    Assert-LifecycleRejected `
        -Name "DNS service started after runtime startup" `
        -Records $lateServiceStart `
        -ExpectedFailure "service_started_outside_startup"

    $lateServiceStop = @(
        Move-EvidenceEventAfter `
            -Records $completeRecords `
            -Moving {
                $_.msg -ceq "service.stopped" -and
                $_.'service.kind' -ceq "dns" -and
                $_.protocol -ceq "tcp" -and
                $_.'runtime.id' -eq 1
            } `
            -Anchor {
                $_.msg -ceq "runtime.shutdown.step.completed" -and
                $_.step -ceq "drain service workers" -and
                $_.'runtime.id' -eq 1
            }
    )

    Assert-LifecycleRejected `
        -Name "DNS service stopped after worker drain" `
        -Records $lateServiceStop `
        -ExpectedFailure "service_stopped_outside_shutdown"

    $asyncServiceStop = @(
        Move-EvidenceEventAfter `
            -Records $completeRecords `
            -Moving {
                $_.msg -ceq "service.stopped" -and
                $_.'service.kind' -ceq "dns" -and
                $_.protocol -ceq "tcp" -and
                $_.'runtime.id' -eq 1
            } `
            -Anchor {
                $_.msg -ceq "runtime.shutdown.step.started" -and
                $_.step -ceq "drain service workers" -and
                $_.'runtime.id' -eq 1
            }
    )

    Assert-HostLifecycleEvidence `
        -Records $asyncServiceStop `
        -RequireRecovery

    Write-Host "[PASS] Asynchronous service stop before worker drain completion"
    $script:Passed++

    $fileRecords = @(Read-HostEvidence -Path $path)

    Assert-MatchingHostEvidence `
        -ConsoleRecords $completeRecords `
        -FileRecords $fileRecords

    Write-Host "[PASS] Matching console and file evidence"
    $script:Passed++

    $missingFileEvent = @(
        $fileRecords | Where-Object {
            $_.msg -cne "host.stopped"
        }
    )

    Assert-ValidationRejected `
        -Name "Logging sink lost a critical event" `
        -ExpectedFailure "logging_sink_event_count_mismatch" `
        -Action {
            Assert-MatchingHostEvidence `
                -ConsoleRecords $completeRecords `
                -FileRecords $missingFileEvent
        }

    foreach ($event in $fileRecords) {
        if ($event.msg -ceq "flow.closed") {
            $event.sent_bytes = 123456
            break
        }
    }

    Assert-ValidationRejected `
        -Name "Logging sink contains different event attributes" `
        -ExpectedFailure "logging_sink_event_content_mismatch" `
        -Action {
            Assert-MatchingHostEvidence `
                -ConsoleRecords $completeRecords `
                -FileRecords $fileRecords
        }

    $exitPath = Join-Path $directory "host.exit.json"

    $hash = (
        Get-FileHash -LiteralPath $path -Algorithm SHA256
    ).Hash

    $exitFixture = @{
        schemaVersion = 1
        exitCode = 0
        consoleSHA256 = $hash
    }

    $exitFixture | ConvertTo-Json -Compress |
        Set-Content -LiteralPath $exitPath -Encoding ASCII

    Assert-HostExitEvidence `
        -Path $exitPath `
        -ConsoleLog $path

    Write-Host "[PASS] Valid host exit evidence"
    $script:Passed++

    $exitFixture.exitCode = 1

    $exitFixture | ConvertTo-Json -Compress |
        Set-Content -LiteralPath $exitPath -Encoding ASCII

    Assert-ValidationRejected `
        -Name "Unsuccessful host process exit" `
        -ExpectedFailure "unsuccessful_host_exit" `
        -Action {
            Assert-HostExitEvidence `
                -Path $exitPath `
                -ConsoleLog $path
        }

    $exitFixture.exitCode = 0
    $exitFixture.consoleSHA256 = "0" * 64

    $exitFixture | ConvertTo-Json -Compress |
        Set-Content -LiteralPath $exitPath -Encoding ASCII

    Assert-ValidationRejected `
        -Name "Exit report bound to different console evidence" `
        -ExpectedFailure "host_exit_evidence_hash_mismatch" `
        -Action {
            Assert-HostExitEvidence `
                -Path $exitPath `
                -ConsoleLog $path
        }

    Write-Host ""

    function New-TransportDiagnosticFixture {
        param([string]$Variant = "valid")

        foreach ($line in @(New-HostLifecycleFixture)) {
            $event = ConvertFrom-Json -InputObject $line

            if (
                $Variant -ceq "shutdown_without_request" -and
                $event.msg -ceq "host.shutdown.requested"
            ) {
                continue
            }

            $fields = @{
                level = "ERROR"
                dependency = "gvisor-tap-vsock"
                suppressed_total = 0
            }

            if ($event.msg -ceq "runtime.transport.ended") {
                $fields["diagnostic.category"] = if (
                    $event.reason -ceq "peer_eof"
                ) {
                    "transport_eof"
                } else {
                    "transport_closed"
                }
            }

            if (
                $Variant -ceq "early" -and
                $event.msg -ceq "runtime.transport.established" -and
                $event.'runtime.id' -eq 1
            ) {
                New-EventJSON `
                    -Message "dependency.diagnostic" `
                    -Fields $fields
            }

            if ($event.msg -cne "runtime.transport.ended") {
                if (
                    $Variant -ceq "cross_runtime" -and
                    $event.msg -ceq "runtime.transport.established" -and
                    $event.'runtime.id' -eq 2
                ) {
                    $line
                    $fields["diagnostic.category"] = "transport_eof"
                    New-EventJSON `
                        -Message "dependency.diagnostic" `
                        -Fields $fields
                    continue
                }

                $line
                continue
            }

            if ($Variant -ceq "cross_runtime") {
                $line
                continue
            }

            if ($event.'runtime.id' -eq 1) {
                switch -CaseSensitive ($Variant) {
                    "unknown_dependency" {
                        $fields.dependency = "opentelemetry"
                    }

                    "suppressed" {
                        $fields.suppressed_total = 1
                    }

                    "outside_window" {
                        $fields.time = "2025-12-31T23:59:58Z"
                    }

                    "negative_elapsed" {
                        $fields.time = "2026-01-01T00:00:02Z"
                    }

                    "window_boundary" {
                        $fields.time = "2025-12-31T23:59:59Z"
                    }

                    "missing_reason" {
                        $event.PSObject.Properties.Remove("reason")
                    }

                    "unexpected_transport_error" {
                        $event.reason = "transport_error"
                        $event.outcome = "failed"
                        $event.level = "ERROR"
                    }

                    "shutdown_without_request" {
                        $event.reason = "shutdown_closed"
                    }

                    "wrong_runtime" {
                        $event.'runtime.id' = 2
                    }

                    "runtime_scoped_diagnostic" {
                        $fields["runtime.id"] = 1
                        $fields["vm.id"] = $vmReference
                    }

                    "completed_transport" {
                        $event.reason = "completed"
                        $event.outcome = "completed"
                    }
                }

                if ($Variant -ceq "early") {
                    $line
                    continue
                }

                if ($Variant -ceq "unclassified_dependency") {
                    $fields["diagnostic.category"] = "unrecognized"
                }

                if ($Variant -ceq "after_end") {
                    $line

                    New-EventJSON `
                        -Message "dependency.diagnostic" `
                        -Fields $fields

                    continue
                }

                if ($Variant -ceq "repeated_interleaved") {
                    New-EventJSON `
                        -Message "dependency.diagnostic" `
                        -Fields $fields

                    New-EventJSON `
                        -Message "runtime.metrics.updated" `
                        -Fields @{ "runtime.id" = $event.'runtime.id'; "vm.id" = $vmReference }
                }
            }

            New-EventJSON `
                -Message "dependency.diagnostic" `
                -Fields $fields

            if (
                $Variant -ceq "nonadjacent" -and
                $event.'runtime.id' -eq 1
            ) {
                New-EventJSON `
                    -Message "dependency.diagnostic" `
                    -Fields @{
                        level = "ERROR"
                        dependency = "gvisor-tap-vsock"
                        suppressed_total = 0
                        "diagnostic.category" = "unrecognized"
                    }
            }

            $event | ConvertTo-Json -Compress -Depth 30
        }
    }

    $diagnosticPath = Write-EvidenceFixture `
        -Lines @(New-TransportDiagnosticFixture)

    $correlatedRecords = @(
        Read-HostEvidence -Path $diagnosticPath
    )

    Assert-HostLifecycleEvidence `
        -Records $correlatedRecords `
        -RequireRecovery

    Assert-HostFlowEvidence -Records $correlatedRecords

    Write-Host "[PASS] Expected transport diagnostic correlation"
    $script:Passed++

    $boundaryPath = Write-EvidenceFixture `
        -Lines @(New-TransportDiagnosticFixture -Variant "window_boundary")

    Assert-HostLifecycleEvidence `
        -Records @(Read-HostEvidence -Path $boundaryPath) `
        -RequireRecovery

    Write-Host "[PASS] Transport diagnostic correlation time boundary"
    $script:Passed++

    $variants = @(
        "unknown_dependency",
        "suppressed",
        "unclassified_dependency",
        "outside_window",
        "negative_elapsed",
        "missing_reason",
        "unexpected_transport_error",
        "shutdown_without_request",
        "wrong_runtime",
        "cross_runtime",
        "runtime_scoped_diagnostic",
        "completed_transport",
        "early",
        "nonadjacent"
    )

    foreach ($variant in $variants) {
        $invalidPath = Write-EvidenceFixture `
            -Lines @(New-TransportDiagnosticFixture -Variant $variant)

        $expectedFailure = if ($variant -ceq "shutdown_without_request") {
            "invalid_transport_end_reason"
        } else {
            "unexpected_lifecycle_failure"
        }

        Assert-LifecycleRejected `
            -Name "Transport diagnostic rejection: $variant" `
            -Records @(Read-HostEvidence -Path $invalidPath) `
            -ExpectedFailure $expectedFailure
    }

    $repeatedPath = Write-EvidenceFixture `
        -Lines @(New-TransportDiagnosticFixture -Variant "repeated_interleaved")

    Assert-HostLifecycleEvidence `
        -Records @(Read-HostEvidence -Path $repeatedPath) `
        -RequireRecovery

    Write-Host "[PASS] Repeated transport diagnostics with concurrent event interleaving"
    $script:Passed++

    $afterEndPath = Write-EvidenceFixture `
        -Lines @(New-TransportDiagnosticFixture -Variant "after_end")

    Assert-HostLifecycleEvidence `
        -Records @(Read-HostEvidence -Path $afterEndPath) `
        -RequireRecovery

    Write-Host "[PASS] Transport diagnostic interleaved after matching end event"
    $script:Passed++

    $diagnosticPath = Write-EvidenceFixture `
        -Lines @(New-TransportDiagnosticFixture)

    $fileDiagnostics = @(
        Read-HostEvidence -Path $diagnosticPath
    )

    Assert-MatchingHostEvidence `
        -ConsoleRecords $correlatedRecords `
        -FileRecords $fileDiagnostics

    Write-Host "[PASS] Matching transport diagnostics across sinks"
    $script:Passed++

    $missingDiagnostics = @(
        $fileDiagnostics | Where-Object {
            -not (
                $_.msg -ceq "dependency.diagnostic" -and
                $_.level -ceq "ERROR"
            )
        }
    )

    Assert-ValidationRejected `
        -Name "Logging sink lost transport diagnostics" `
        -ExpectedFailure "logging_sink_event_count_mismatch" `
        -Action {
            Assert-MatchingHostEvidence `
                -ConsoleRecords $correlatedRecords `
                -FileRecords $missingDiagnostics
        }

    foreach ($event in $fileDiagnostics) {
        if (
            $event.msg -ceq "dependency.diagnostic" -and
            $event.level -ceq "ERROR"
        ) {
            $event.dependency = "opentelemetry"
            break
        }
    }

    Assert-ValidationRejected `
        -Name "Logging sink contains different transport diagnostics" `
        -ExpectedFailure "logging_sink_event_content_mismatch" `
        -Action {
            Assert-MatchingHostEvidence `
                -ConsoleRecords $correlatedRecords `
                -FileRecords $fileDiagnostics
        }

    Write-Host "$script:Passed evidence checks passed."
    Write-Host "PASS: Complete structured evidence regression."
} finally {
    Remove-Item -LiteralPath $directory -Recurse -Force
}
