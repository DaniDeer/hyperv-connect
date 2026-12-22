# Structured evidence for controlled native acceptance.
# This script is dot-sourced by acceptance orchestration.

function Read-HostEvidence {
    param(
        [Parameter(Mandatory = $true)]
        [string]$Path
    )

    if (-not (Test-Path -LiteralPath $Path -PathType Leaf)) {
        throw "evidence_file_missing"
    }

    $records = New-Object 'System.Collections.Generic.List[object]'

    $instanceID = $null
    $lineNumber = 0

    $resolvedPath = (Resolve-Path -LiteralPath $Path).Path
    $encoding = New-Object System.Text.UTF8Encoding($false, $true)

    $reader = [System.IO.StreamReader]::new(
        $resolvedPath,
        $encoding,
        $true
    )

    try {
        while ($null -ne ($line = $reader.ReadLine())) {
            $lineNumber++

            if ([string]::IsNullOrWhiteSpace($line)) {
                throw "empty_evidence_record at line $lineNumber"
            }

            if (-not $line.TrimStart().StartsWith('{')) {
                throw "invalid_evidence_record at line $lineNumber"
            }

            try {
                $record = ConvertFrom-Json `
                    -InputObject $line `
                    -ErrorAction Stop
            } catch {
                throw "invalid_evidence_json at line $lineNumber"
            }

            if ($record -isnot [PSCustomObject]) {
                throw "invalid_evidence_object at line $lineNumber"
            }

            if (
                $record.msg -isnot [string] -or
                [string]::IsNullOrWhiteSpace($record.msg)
            ) {
                throw "missing_event_name at line $lineNumber"
            }

            if (
                $record.'service.name' -isnot [string] -or
                $record.'service.name' -cne "hyperv-connect"
            ) {
                throw "invalid_service_identity at line $lineNumber"
            }

            # Independent post-cleanup diagnostics deliberately do
            # not require the managed logger's process identity.
            # Their presence invalidates successful acceptance.
            if ($record.msg -ceq "logging.diagnostics") {
                throw "logging_failure_reported at line $lineNumber"
            }

            if (
                $record.level -isnot [string] -or
                $record.level -cnotin @(
                    "DEBUG", "INFO", "WARN", "ERROR"
                )
            ) {
                throw "invalid_event_level at line $lineNumber"
            }

            $currentInstance = $record.'service.instance.id'

            if (
                $currentInstance -isnot [string] -or
                $currentInstance -cnotmatch '^[0-9a-f]{32}$'
            ) {
                throw "invalid_instance_identity at line $lineNumber"
            }

            if ($null -eq $instanceID) {
                $instanceID = $currentInstance
            } elseif ($instanceID -cne $currentInstance) {
                throw "mixed_process_instances at line $lineNumber"
            }

            $hasVM = $null -ne (
                $record.PSObject.Properties['vm.id']
            )

            $hasRuntime = $null -ne (
                $record.PSObject.Properties['runtime.id']
            )

            if ($hasVM -ne $hasRuntime) {
                throw "incomplete_runtime_identity at line $lineNumber"
            }

            if ($hasVM) {
                if (
                    $record.'vm.id' -isnot [string] -or
                    $record.'vm.id' -cnotmatch '^[0-9a-f]{32}$'
                ) {
                    throw "invalid_vm_reference at line $lineNumber"
                }

                $runtimeID = $record.'runtime.id'

                if (
                    (
                        $runtimeID -isnot [int] -and
                        $runtimeID -isnot [long] -and
                        $runtimeID -isnot [uint64]
                    ) -or
                    $runtimeID -le 0
                ) {
                    throw "invalid_runtime_identity at line $lineNumber"
                }
            }

            $records.Add($record)
        }
    } finally {
        $reader.Dispose()
    }

    if ($records.Count -eq 0) {
        throw "empty_evidence_file"
    }

    return $records.ToArray()
}

function Assert-EvidenceCondition {
    param(
        [bool]$Condition,
        [string]$Failure
    )

    if (-not $Condition) {
        throw $Failure
    }
}

function Test-EvidenceInteger {
    param($Value)

    return (
        $Value -is [int] -or
        $Value -is [long] -or
        $Value -is [uint64]
    )
}

function Get-EvidenceEventIndex {
    param(
        [object[]]$Records,
        [string]$Message
    )

    $position = -1

    for ($i = 0; $i -lt $Records.Count; $i++) {
        if ($Records[$i].msg -ceq $Message) {
            if ($position -ne -1) {
                throw "duplicate_required_event: $Message"
            }

            $position = $i
        }
    }

    if ($position -eq -1) {
        throw "missing_required_event: $Message"
    }

    return $position
}

function Test-CorrelatedTransportDiagnostic {
    param(
        [object[]]$Records,
        [int]$Index,
        [bool]$ShutdownRequested
    )

    $record = $Records[$Index]

    if (
        $record.msg -cne "dependency.diagnostic" -or
        $record.level -cne "ERROR" -or
        $record.dependency -cne "gvisor-tap-vsock" -or
        $null -ne $record.'runtime.id' -or
        $null -ne $record.'vm.id' -or
        -not (Test-EvidenceInteger $record.suppressed_total) -or
        $record.suppressed_total -ne 0 -or
        $record.'diagnostic.category' -cnotin @(
            "transport_eof",
            "transport_closed"
        )
    ) {
        return $false
    }

    if ($null -eq $record.time) {
        return $false
    }

    try {
        $diagnosticTime = [DateTimeOffset]$record.time
    } catch {
        return $false
    }

    # A dependency diagnostic has no runtime.id of its own. Bind it to the
    # latest established runtime for this service instance at the diagnostic's
    # position in the event stream, so an older end event cannot match after a
    # replacement runtime has started.
    $diagnosticRuntimeID = $null
    for ($priorIndex = $Index; $priorIndex -ge 0; $priorIndex--) {
        $prior = $Records[$priorIndex]

        if (
            $prior.msg -ceq "runtime.transport.established" -and
            $prior.'service.instance.id' -ceq $record.'service.instance.id'
        ) {
            if (-not (Test-EvidenceInteger $prior.'runtime.id')) {
                return $false
            }

            $diagnosticRuntimeID = $prior.'runtime.id'
            break
        }
    }

    if ($null -eq $diagnosticRuntimeID) {
        return $false
    }

    $matches = 0

    for ($candidateIndex = 0; $candidateIndex -lt $Records.Count; $candidateIndex++) {
        $candidate = $Records[$candidateIndex]

        if (
            $candidate.msg -cne "runtime.transport.ended" -or
            $candidate.level -cne "INFO" -or
            $candidate.outcome -cne "interrupted" -or
            -not (Test-EvidenceInteger $candidate.'runtime.id') -or
            $candidate.'service.instance.id' -cne $record.'service.instance.id'
        ) {
            continue
        }

        $establishedRuntimeID = $null
        for ($priorIndex = $candidateIndex; $priorIndex -ge 0; $priorIndex--) {
            if (
                $Records[$priorIndex].msg -ceq "runtime.transport.established" -and
                $Records[$priorIndex].'service.instance.id' -ceq $record.'service.instance.id'
            ) {
                if (-not (Test-EvidenceInteger $Records[$priorIndex].'runtime.id')) {
                    break
                }

                $establishedRuntimeID = $Records[$priorIndex].'runtime.id'
                break
            }
        }

        if ($establishedRuntimeID -ne $candidate.'runtime.id') {
            continue
        }

        if ($candidate.'runtime.id' -ne $diagnosticRuntimeID) {
            continue
        }

        if ($record.'diagnostic.category' -ceq "transport_eof") {
            if ($candidate.reason -cne "peer_eof") {
                continue
            }
        } elseif (
            -not $ShutdownRequested -or
            $candidate.reason -cnotin @("shutdown_closed", "shutdown_cancelled")
        ) {
            continue
        }

        try {
            $elapsed = [Math]::Abs((
                ([DateTimeOffset]$candidate.time) - $diagnosticTime
            ).TotalMilliseconds)
        } catch {
            continue
        }

        if ($elapsed -le 1000) {
            $matches++
        }
    }

    return ($matches -eq 1)
}

function Assert-NoLifecycleFailures {
    param([object[]]$Records)

    $failureEvents = @(
        "host.failed",
        "runtime.initialization.failed",
        "runtime.shutdown.failed",
        "runtime.shutdown.step.failed",
        "runtime.telemetry.shutdown.failed",
        "service.failed",
        "service.shutdown.failed",
        "metrics.worker.failed",
        "metrics.collection.failed",
        "logging.diagnostics"
    )

    $shutdownRequested = $false

    for ($i = 0; $i -lt $Records.Count; $i++) {
        $record = $Records[$i]

        if ($record.msg -cin $failureEvents) {
            throw "unexpected_lifecycle_failure"
        }

        if ($record.msg -ceq "host.shutdown.requested") {
            $shutdownRequested = $true
        }

        if ($record.msg -ceq "runtime.transport.ended") {
            switch -CaseSensitive ($record.reason) {
                "completed" {
                    Assert-EvidenceCondition (
                        $record.outcome -ceq "completed"
                    ) "invalid_transport_end_reason"
                }

                "peer_eof" {
                    Assert-EvidenceCondition (
                        $record.outcome -ceq "interrupted"
                    ) "invalid_transport_end_reason"
                }

                { $_ -cin @("shutdown_closed", "shutdown_cancelled") } {
                    Assert-EvidenceCondition (
                        $shutdownRequested -and
                        $record.outcome -ceq "interrupted"
                    ) "invalid_transport_end_reason"
                }

                default {
                    throw "invalid_transport_end_reason"
                }
            }

        }

        if ($record.level -ceq "ERROR") {
            $correlated = Test-CorrelatedTransportDiagnostic `
                -Records $Records `
                -Index $i `
                -ShutdownRequested $shutdownRequested

            if (-not $correlated) {
                throw (
                    "unexpected_lifecycle_failure: " +
                    "uncorrelated_error_${i}_" +
                    "$($record.msg)_$($record.'diagnostic.category')"
                )
            }
        }

        $hasRuntime = $null -ne (
            $record.PSObject.Properties['runtime.id']
        )

        $requiresRuntime = (
            $record.msg -cmatch
                '^(runtime|network|service|dns|flow|metrics)\.' -or
            $record.msg -ceq "vm.connected"
        )

        if ($requiresRuntime -and -not $hasRuntime) {
            throw "missing_event_runtime_scope"
        }

        if ($record.msg -clike "host.*" -and $hasRuntime) {
            throw "invalid_host_runtime_scope"
        }
    }
}

function Assert-RuntimeShutdownEvidence {
    param([object[]]$Records)

    $transportEnded = Get-EvidenceEventIndex `
        -Records $Records `
        -Message "runtime.transport.ended"

    $stopping = Get-EvidenceEventIndex `
        -Records $Records `
        -Message "runtime.stopping"

    $stopped = Get-EvidenceEventIndex `
        -Records $Records `
        -Message "runtime.stopped"

    $cleanup = Get-EvidenceEventIndex `
        -Records $Records `
        -Message "runtime.cleanup.completed"

    Assert-EvidenceCondition (
        $transportEnded -lt $stopping -and
        $stopping -lt $stopped -and
        $stopped -lt $cleanup
    ) "invalid_runtime_shutdown_order"

    Assert-EvidenceCondition (
        $Records[$transportEnded].outcome -cin @(
            "interrupted",
            "completed"
        )
    ) "invalid_transport_outcome"

    Assert-EvidenceCondition (
        (Test-EvidenceInteger $Records[$stopping].active_handlers) -and
        $Records[$stopping].active_handlers -ge 0
    ) "invalid_initial_handler_count"

    Assert-EvidenceCondition (
        (Test-EvidenceInteger $Records[$stopped].active_handlers) -and
        $Records[$stopped].active_handlers -eq 0
    ) "remaining_active_handlers"

    Assert-EvidenceCondition (
        (Test-EvidenceInteger $Records[$stopped].duration_ns) -and
        $Records[$stopped].duration_ns -ge 0
    ) "invalid_runtime_shutdown_duration"

    $steps = @(
        "close transport",
        "stop internal services",
        "drain admitted handlers",
        "drain service workers",
        "destroy network stack"
    )

    $expectedEvents = @()

    foreach ($step in $steps) {
        $expectedEvents += @{
            Message = "runtime.shutdown.step.started"
            Step = $step
        }

        $expectedEvents += @{
            Message = "runtime.shutdown.step.completed"
            Step = $step
        }
    }

    $stepRecords = @(
        $Records | Where-Object {
            $_.msg -cin @(
                "runtime.shutdown.step.started",
                "runtime.shutdown.step.completed"
            )
        }
    )

    Assert-EvidenceCondition (
        $stepRecords.Count -eq $expectedEvents.Count
    ) "incomplete_runtime_shutdown_steps"

    for ($i = 0; $i -lt $expectedEvents.Count; $i++) {
        $actual = $stepRecords[$i]
        $expected = $expectedEvents[$i]

        Assert-EvidenceCondition (
            $actual.msg -ceq $expected.Message -and
            $actual.step -ceq $expected.Step
        ) "invalid_runtime_shutdown_step_order"

        if ($actual.msg -ceq "runtime.shutdown.step.completed") {
            Assert-EvidenceCondition (
                (Test-EvidenceInteger $actual.duration_ns) -and
                $actual.duration_ns -ge 0
            ) "invalid_shutdown_step_duration"
        }
    }

    $snapshots = @(
        $Records | Where-Object {
            $_.msg -ceq "metrics.snapshot" -and
            $_.trigger -ceq "shutdown"
        }
    )

    Assert-EvidenceCondition (
        $snapshots.Count -eq 1
    ) "missing_unique_shutdown_snapshot"

    $position = 0
    $finalStep = -1
    $finalSnapshot = -1

    for ($i = 0; $i -lt $Records.Count; $i++) {
        $record = $Records[$i]

        if ($record.msg -cin @(
            "runtime.shutdown.step.started",
            "runtime.shutdown.step.completed"
        )) {
            Assert-EvidenceCondition (
                $i -gt $stopping -and $i -lt $stopped
            ) "shutdown_step_outside_runtime_shutdown"

            $position++

            if ($position -eq $expectedEvents.Count) {
                $finalStep = $i
            }
        }

        if (
            $record.msg -ceq "metrics.snapshot" -and
            $record.trigger -ceq "shutdown"
        ) {
            $finalSnapshot = $i
        }
    }

    Assert-EvidenceCondition (
        $finalStep -ge 0 -and
        $finalStep -lt $finalSnapshot -and
        $finalSnapshot -lt $stopped
    ) "invalid_final_snapshot_order"
}

function Assert-RuntimeServiceEvidence {
    param([object[]]$Records)

    $gateway = Get-EvidenceEventIndex `
        -Records $Records `
        -Message "network.ipv4.gateway.enabled"

    $resolver = Get-EvidenceEventIndex `
        -Records $Records `
        -Message "dns.resolver.configured"

    $started = Get-EvidenceEventIndex `
        -Records $Records `
        -Message "runtime.started"

    $transport = Get-EvidenceEventIndex `
        -Records $Records `
        -Message "runtime.transport.established"

    $ended = Get-EvidenceEventIndex `
        -Records $Records `
        -Message "runtime.transport.ended"

    Assert-EvidenceCondition (
        $gateway -lt $started -and
        $resolver -lt $started -and
        $started -lt $transport -and
        $transport -lt $ended
    ) "invalid_runtime_startup_order"

    Assert-EvidenceCondition (
        $Records[$resolver].mode -ceq "host"
    ) "native_dns_not_configured"

    $expectedServices = @(
        "dhcp/udp",
        "dns/udp",
        "dns/tcp",
        "http/tcp",
        "udp/udp"
    )

    $starts = @{}
    $stops = @{}

    $shutdownSnapshotObserved = $false
    $drainCompleted = -1

    for ($i = 0; $i -lt $Records.Count; $i++) {
        if (
            $Records[$i].msg -ceq "runtime.shutdown.step.completed" -and
            $Records[$i].step -ceq "drain service workers"
        ) {
            $drainCompleted = $i
        }
    }

    Assert-EvidenceCondition (
        $drainCompleted -gt $transport
    ) "incomplete_runtime_shutdown_steps"

    for ($i = 0; $i -lt $Records.Count; $i++) {
        $record = $Records[$i]
        if (
            $record.msg -ceq "metrics.snapshot" -and
            $record.trigger -ceq "shutdown"
        ) {
            $shutdownSnapshotObserved = $true
        }

        if (
            $record.msg -cnotin @(
                "service.started",
                "service.stopped"
            )
        ) {
            continue
        }

        Assert-EvidenceCondition (
            -not $shutdownSnapshotObserved
        ) "service_event_after_final_snapshot"

        Assert-EvidenceCondition (
            $record.component -ceq "gateway.service"
        ) "invalid_service_component"

        $key = "$($record.'service.kind')/$($record.protocol)"

        Assert-EvidenceCondition (
            $key -cin $expectedServices
        ) "unexpected_runtime_service"

        if ($record.msg -ceq "service.started") {
            Assert-EvidenceCondition (
                $i -lt $started
            ) "service_started_outside_startup"

            Assert-EvidenceCondition (
                -not $starts.ContainsKey($key)
            ) "duplicate_service_start"

            $starts[$key] = $true
        } else {
            Assert-EvidenceCondition (
                $i -gt $transport -and
                $i -lt $drainCompleted
            ) "service_stopped_outside_shutdown"

            Assert-EvidenceCondition (
                $starts.ContainsKey($key) -and
                -not $stops.ContainsKey($key)
            ) "invalid_service_stop"

            $stops[$key] = $true
        }
    }

    foreach ($service in $expectedServices) {
        Assert-EvidenceCondition (
            $starts.ContainsKey($service) -and
            $stops.ContainsKey($service)
        ) "incomplete_service_lifecycle"
    }
}

function Assert-HostLifecycleEvidence {
    param(
        [object[]]$Records,
        [switch]$RequireRecovery
    )

    Assert-NoLifecycleFailures -Records $Records

    $hostStarted = Get-EvidenceEventIndex `
        -Records $Records `
        -Message "host.started"

    $hostStopped = Get-EvidenceEventIndex `
        -Records $Records `
        -Message "host.stopped"

    $shutdownRequested = Get-EvidenceEventIndex `
        -Records $Records `
        -Message "host.shutdown.requested"

    $hostEvent = $Records[$hostStarted]

    Assert-EvidenceCondition (
        $hostEvent.'configuration.mode' -ceq "declarative" -and
        $hostEvent.'forwarding.mode' -ceq "authorized external test"
    ) "unexpected_host_configuration"

    Assert-EvidenceCondition (
        (Test-EvidenceInteger $hostEvent.authorized_vms) -and
        $hostEvent.authorized_vms -eq 1
    ) "unexpected_authorized_vm_count"

    Assert-EvidenceCondition (
        $hostEvent.'external_tcp.enabled' -is [bool] -and
        $hostEvent.'external_tcp.enabled' -and
        $hostEvent.'external_udp.enabled' -is [bool] -and
        $hostEvent.'external_udp.enabled'
    ) "external_forwarding_not_enabled"

    Assert-EvidenceCondition (
        $hostStarted -lt $shutdownRequested -and
        $shutdownRequested -lt $hostStopped -and
        $hostStopped -eq ($Records.Count - 1)
    ) "invalid_host_lifecycle_order"

    $connections = @(
        $Records | Where-Object {
            $_.msg -ceq "vm.connected"
        }
    )

    Assert-EvidenceCondition (
        $connections.Count -ge 1
    ) "missing_authorized_runtime"

    if ($RequireRecovery) {
        Assert-EvidenceCondition (
            $connections.Count -ge 2
        ) "missing_runtime_recovery"
    }

    $vmReference = $connections[0].'vm.id'
    $runtimeIDs = @(
        $connections | ForEach-Object {
            $_.'runtime.id'
        }
    )

    foreach ($record in $Records) {
        $hasRuntime = $null -ne (
            $record.PSObject.Properties['runtime.id']
        )

        if ($hasRuntime) {
            Assert-EvidenceCondition (
                $record.'vm.id' -ceq $vmReference
            ) "mixed_vm_references"

            Assert-EvidenceCondition (
                $record.'runtime.id' -in $runtimeIDs
            ) "unknown_runtime_reference"
        }
    }

    $previousID = 0
    $previousCleanup = $hostStarted
    $runtimePosition = 0

    foreach ($connection in $connections) {
        $runtimeID = $connection.'runtime.id'
        $runtimePosition++

        Assert-EvidenceCondition (
            $runtimeID -gt $previousID
        ) "nonincreasing_runtime_identity"

        $runtimeRecords = @(
            $Records | Where-Object {
                $_.'runtime.id' -eq $runtimeID
            }
        )

        $connected = Get-EvidenceEventIndex `
            -Records $runtimeRecords `
            -Message "vm.connected"

        $cleanup = Get-EvidenceEventIndex `
            -Records $runtimeRecords `
            -Message "runtime.cleanup.completed"

        Assert-EvidenceCondition (
            $connected -eq 0 -and
            $cleanup -eq ($runtimeRecords.Count - 1)
        ) "invalid_runtime_event_boundary"

        $globalConnection = -1
        $globalTransportEnd = -1
        $globalCleanup = -1

        for ($i = 0; $i -lt $Records.Count; $i++) {
            $record = $Records[$i]

            if ($record.'runtime.id' -ne $runtimeID) {
                continue
            }

            if ($record.msg -ceq "vm.connected") {
                $globalConnection = $i
            }

            if ($record.msg -ceq "runtime.transport.ended") {
                $globalTransportEnd = $i
            }

            if ($record.msg -ceq "runtime.cleanup.completed") {
                $globalCleanup = $i
            }
        }

        Assert-EvidenceCondition (
            $globalConnection -gt $previousCleanup -and
            $globalCleanup -gt $globalConnection -and
            $globalCleanup -lt $hostStopped
        ) "runtime_replaced_before_cleanup"

        Assert-RuntimeServiceEvidence `
            -Records $runtimeRecords

        Assert-RuntimeShutdownEvidence `
            -Records $runtimeRecords

        if ($runtimePosition -lt $connections.Count) {
            $transportEnd = Get-EvidenceEventIndex `
                -Records $runtimeRecords `
                -Message "runtime.transport.ended"

            Assert-EvidenceCondition (
                $runtimeRecords[$transportEnd].outcome -ceq
                    "interrupted"
            ) "missing_transport_interruption"
        } else {
            Assert-EvidenceCondition (
                $globalConnection -lt $shutdownRequested
            ) "shutdown_precedes_final_runtime"

            Assert-EvidenceCondition (
                $shutdownRequested -lt $globalTransportEnd
            ) "shutdown_after_final_transport_end"
        }

        $previousID = $runtimeID
        $previousCleanup = $globalCleanup
    }
}

function Assert-EvidenceSnapshot {
    param($Snapshot)

    Assert-EvidenceCondition (
        $null -ne $Snapshot -and
        (Test-EvidenceInteger $Snapshot.schemaVersion) -and
        $Snapshot.schemaVersion -eq 1 -and
        $Snapshot.service -ceq "hyperv-connect" -and
        $Snapshot.metrics -is [array] -and
        $Snapshot.metrics.Count -le 128
    ) "invalid_metric_snapshot"
}

function Get-EvidenceMetricSum {
    param(
        $Snapshot,
        [string]$Metric,
        [string]$Protocol,
        [string]$Dimension = "",
        [string]$DimensionValue = "",
        [bool]$Monotonic = $true
    )

    Assert-EvidenceSnapshot -Snapshot $Snapshot

    $points = @(
        $Snapshot.metrics | Where-Object {
            $_.name -ceq "hyperv_connect.$Metric" -and
            $_.attributes.protocol -ceq $Protocol -and
            (
                $Dimension -eq "" -or
                $_.attributes.$Dimension -ceq $DimensionValue
            )
        }
    )

    Assert-EvidenceCondition (
        $points.Count -eq 1
    ) "missing_unique_metric_point"

    $point = $points[0]

    $expectedKeys = 1

    if ($Dimension -ne "") {
        $expectedKeys++
    }

    Assert-EvidenceCondition (
        $point.type -ceq "sum" -and
        $point.temporality -ceq "cumulative" -and
        $point.monotonic -is [bool] -and
        $point.monotonic -eq $Monotonic -and
        @($point.attributes.PSObject.Properties).Count -eq
            $expectedKeys -and
        (Test-EvidenceInteger $point.value) -and
        $point.value -ge 0
    ) "invalid_metric_point"

    return $point.value
}

function Assert-RuntimeFlowEvidence {
    param(
        [object[]]$Records,
        [switch]$RequirePolicyRejections,
        [switch]$RequireUDPIdleTimeout,
        [switch]$RequireActiveUDPShutdown,
        [int]$ShutdownBoundary = -1
    )

    $transport = Get-EvidenceEventIndex `
        -Records $Records `
        -Message "runtime.transport.established"

    $shutdownSnapshot = @(
        $Records | Where-Object {
            $_.msg -ceq "metrics.snapshot" -and
            $_.trigger -ceq "shutdown"
        }
    )

    Assert-EvidenceCondition (
        $shutdownSnapshot.Count -eq 1
    ) "missing_unique_shutdown_snapshot"

    $snapshot = $shutdownSnapshot[0].snapshot

    Assert-EvidenceSnapshot -Snapshot $snapshot

    $snapshotObserved = $false

    for ($i = 0; $i -lt $Records.Count; $i++) {
        $record = $Records[$i]

        if (
            $record.msg -ceq "metrics.snapshot" -and
            $record.trigger -ceq "shutdown"
        ) {
            $snapshotObserved = $true
        }

        if ($record.msg -cin @("flow.closed", "flow.rejected")) {
            Assert-EvidenceCondition (
                $i -gt $transport -and
                -not $snapshotObserved -and
                $record.component -ceq "forwarder" -and
                $record.protocol -cin @("tcp", "udp")
            ) "invalid_flow_event_scope"

            if ($record.msg -ceq "flow.closed") {
                Assert-EvidenceCondition (
                    $record.mode -ceq "authorized external test" -and
                    $record.outcome -cin @(
                        "success", "cancelled", "idle_timeout"
                    )
                ) "unexpected_flow_outcome"
            }
        }
    }

    $tcpSuccess = @(
        $Records | Where-Object {
            $_.msg -ceq "flow.closed" -and
            $_.protocol -ceq "tcp" -and
            $_.outcome -ceq "success"
        }
    )

    Assert-EvidenceCondition (
        $tcpSuccess.Count -ge 2
    ) "insufficient_successful_tcp_flows"

    $tcpCompleted = Get-EvidenceMetricSum `
        -Snapshot $snapshot `
        -Metric "flow.completed" `
        -Protocol "tcp" `
        -Dimension "outcome" `
        -DimensionValue "success"

    Assert-EvidenceCondition (
        $tcpCompleted -ge $tcpSuccess.Count
    ) "inconsistent_tcp_completion_evidence"

    $udpTransfers = @(
        $Records | Where-Object {
            $_.msg -ceq "flow.closed" -and
            $_.protocol -ceq "udp" -and
            (Test-EvidenceInteger $_.sent_datagrams) -and
            (Test-EvidenceInteger $_.received_datagrams) -and
            (Test-EvidenceInteger $_.sent_bytes) -and
            (Test-EvidenceInteger $_.received_bytes) -and
            $_.sent_datagrams -gt 0 -and
            $_.received_datagrams -gt 0 -and
            $_.sent_bytes -gt 0 -and
            $_.received_bytes -gt 0
        }
    )

    Assert-EvidenceCondition (
        $udpTransfers.Count -ge 1
    ) "missing_bidirectional_udp_transfer"

    foreach ($direction in @("outbound", "inbound")) {
        foreach ($metric in @("flow.datagrams", "flow.bytes")) {
            $value = Get-EvidenceMetricSum `
                -Snapshot $snapshot `
                -Metric $metric `
                -Protocol "udp" `
                -Dimension "direction" `
                -DimensionValue $direction

            $field = "sent_"

            if ($direction -ceq "inbound") {
                $field = "received_"
            }

            if ($metric -ceq "flow.datagrams") {
                $field += "datagrams"
            } else {
                $field += "bytes"
            }

            [decimal]$observed = 0

            foreach ($transfer in $udpTransfers) {
                $observed += [decimal]$transfer.$field
            }

            Assert-EvidenceCondition (
                $value -gt 0
            ) "missing_udp_transfer_metrics"

            Assert-EvidenceCondition (
                [decimal]$value -ge $observed
            ) "inconsistent_udp_transfer_evidence"
        }
    }

    foreach ($protocol in @("tcp", "udp")) {
        $active = Get-EvidenceMetricSum `
            -Snapshot $snapshot `
            -Metric "flow.active" `
            -Protocol $protocol `
            -Monotonic $false

        Assert-EvidenceCondition (
            $active -eq 0
        ) "remaining_active_flows"

        if ($RequirePolicyRejections) {
            $rejections = @(
                $Records | Where-Object {
                    $_.msg -ceq "flow.rejected" -and
                    $_.protocol -ceq $protocol -and
                    $_.reason -ceq "policy"
                }
            )

            Assert-EvidenceCondition (
                $rejections.Count -ge 1
            ) "missing_policy_rejection"

            $rejectionCount = Get-EvidenceMetricSum `
                -Snapshot $snapshot `
                -Metric "flow.rejections" `
                -Protocol $protocol `
                -Dimension "reason" `
                -DimensionValue "policy"

            Assert-EvidenceCondition (
                $rejectionCount -ge $rejections.Count
            ) "inconsistent_policy_rejection_evidence"
        }
    }

    if ($RequireUDPIdleTimeout) {
        $idle = @(
            $udpTransfers | Where-Object {
                $_.outcome -ceq "idle_timeout" -and
                $_.sent_datagrams -ge 3 -and
                $_.received_datagrams -ge 3
            }
        )

        Assert-EvidenceCondition (
            $idle.Count -ge 1
        ) "missing_udp_idle_timeout"

        $completed = Get-EvidenceMetricSum `
            -Snapshot $snapshot `
            -Metric "flow.completed" `
            -Protocol "udp" `
            -Dimension "outcome" `
            -DimensionValue "idle_timeout"

        Assert-EvidenceCondition (
            $completed -ge $idle.Count
        ) "inconsistent_udp_idle_evidence"
    }

    if ($RequireActiveUDPShutdown) {
        Assert-EvidenceCondition (
            $ShutdownBoundary -gt $transport -and
            $ShutdownBoundary -lt $Records.Count
        ) "invalid_udp_shutdown_boundary"

        $periodicActive = $false

        for ($i = 0; $i -lt $ShutdownBoundary; $i++) {
            $record = $Records[$i]
            if (
                $record.msg -ne "metrics.snapshot" -or
                $record.trigger -ne "periodic"
            ) {
                continue
            }

            Assert-EvidenceSnapshot -Snapshot $record.snapshot

            $points = @(
                $record.snapshot.metrics | Where-Object {
                    $_.name -ceq "hyperv_connect.flow.active" -and
                    $_.attributes.protocol -ceq "udp"
                }
            )

            if ($points.Count -eq 0) {
                continue
            }

            $active = Get-EvidenceMetricSum `
                -Snapshot $record.snapshot `
                -Metric "flow.active" `
                -Protocol "udp" `
                -Monotonic $false

            if ($active -gt 0) {
                $periodicActive = $true
            }
        }

        Assert-EvidenceCondition (
            $periodicActive
        ) "missing_active_udp_snapshot"

        $cancelled = @(
            $udpTransfers | Where-Object {
                $_.outcome -ceq "cancelled" -and
                [array]::IndexOf($Records, $_) -ge $ShutdownBoundary
            }
        )

        Assert-EvidenceCondition (
            $cancelled.Count -ge 1
        ) "missing_udp_shutdown_cancellation"

        $completed = Get-EvidenceMetricSum `
            -Snapshot $snapshot `
            -Metric "flow.completed" `
            -Protocol "udp" `
            -Dimension "outcome" `
            -DimensionValue "cancelled"

        Assert-EvidenceCondition (
            $completed -ge $cancelled.Count
        ) "inconsistent_udp_cancellation_evidence"
    }
}

function Assert-HostFlowEvidence {
    param([object[]]$Records)

    $connections = @(
        $Records | Where-Object {
            $_.msg -ceq "vm.connected"
        }
    )

    Assert-EvidenceCondition (
        $connections.Count -ge 2
    ) "missing_runtime_recovery"

    $shutdownRequested = Get-EvidenceEventIndex `
        -Records $Records `
        -Message "host.shutdown.requested"

    for ($i = 0; $i -lt $connections.Count; $i++) {
        $runtimeID = $connections[$i].'runtime.id'

        $runtimeRecords = @(
            $Records | Where-Object {
                $_.'runtime.id' -eq $runtimeID
            }
        )

        $shutdownBoundary = -1

        if ($i -eq ($connections.Count - 1)) {
            $shutdownBoundary = 0

            for ($j = 0; $j -lt $shutdownRequested; $j++) {
                if ($Records[$j].'runtime.id' -eq $runtimeID) {
                    $shutdownBoundary++
                }
            }
        }

        Assert-RuntimeFlowEvidence `
            -Records $runtimeRecords `
            -ShutdownBoundary $shutdownBoundary `
            -RequirePolicyRejections:($i -eq 0) `
            -RequireUDPIdleTimeout:($i -eq 0) `
            -RequireActiveUDPShutdown:(
                $i -eq ($connections.Count - 1)
            )
    }
}

function Get-CriticalEvidenceSignatures {
    param([object[]]$Records)

    foreach ($record in $Records) {
        $dependencyError = (
            $record.msg -ceq "dependency.diagnostic" -and
            $record.level -ceq "ERROR"
        )

        if (
            -not $dependencyError -and
            $record.msg -cnotmatch
                '^(host|vm|runtime|network|service|dns|flow|metrics)\.'
        ) {
            continue
        }

        if ($record.level -ceq "DEBUG") {
            continue
        }

        $signature = [ordered]@{}

        foreach ($property in @(
            $record.PSObject.Properties |
                Sort-Object -Property Name -CaseSensitive
        )) {
            if ($property.Name -ceq "time") {
                continue
            }

            $signature[$property.Name] = $property.Value
        }

        $signature | ConvertTo-Json -Compress -Depth 30
    }
}

function Assert-MatchingHostEvidence {
    param(
        [object[]]$ConsoleRecords,
        [object[]]$FileRecords
    )

    Assert-EvidenceCondition (
        $ConsoleRecords.Count -gt 0 -and
        $FileRecords.Count -gt 0
    ) "missing_logging_sink_evidence"

    Assert-EvidenceCondition (
        $ConsoleRecords[0].'service.instance.id' -ceq
            $FileRecords[0].'service.instance.id'
    ) "logging_sink_instance_mismatch"

    $console = @(
        Get-CriticalEvidenceSignatures -Records $ConsoleRecords
    )

    $file = @(
        Get-CriticalEvidenceSignatures -Records $FileRecords
    )

    Assert-EvidenceCondition (
        $console.Count -gt 0 -and
        $console.Count -eq $file.Count
    ) "logging_sink_event_count_mismatch"

    $comparison = @(
        Compare-Object `
            -ReferenceObject $console `
            -DifferenceObject $file `
            -CaseSensitive
    )

    Assert-EvidenceCondition (
        $comparison.Count -eq 0
    ) "logging_sink_event_content_mismatch"
}

function Assert-HostExitEvidence {
    param(
        [string]$Path,
        [string]$ConsoleLog
    )

    Assert-EvidenceCondition (
        Test-Path -LiteralPath $Path -PathType Leaf
    ) "missing_host_exit_report"

    try {
        $report = Get-Content `
            -LiteralPath $Path `
            -Raw | ConvertFrom-Json -ErrorAction Stop
    } catch {
        throw "invalid_host_exit_report"
    }

    Assert-EvidenceCondition (
        $report -is [PSCustomObject] -and
        (Test-EvidenceInteger $report.schemaVersion) -and
        $report.schemaVersion -eq 1 -and
        (Test-EvidenceInteger $report.exitCode) -and
        $report.consoleSHA256 -is [string] -and
        $report.consoleSHA256 -match '^[0-9a-fA-F]{64}$'
    ) "invalid_host_exit_report"

    Assert-EvidenceCondition (
        $report.exitCode -eq 0
    ) "unsuccessful_host_exit"

    $actualHash = (
        Get-FileHash `
            -LiteralPath $ConsoleLog `
            -Algorithm SHA256
    ).Hash

    Assert-EvidenceCondition (
        $actualHash -eq $report.consoleSHA256
    ) "host_exit_evidence_hash_mismatch"
}
