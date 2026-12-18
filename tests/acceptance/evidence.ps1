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

    foreach ($line in [System.IO.File]::ReadLines(
        $resolvedPath,
        $encoding
    )) {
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

        if ($record.'service.name' -cne "hyperv-connect") {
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

    foreach ($record in $Records) {
        if (
            $record.msg -cin $failureEvents -or
            $record.level -ceq "ERROR"
        ) {
            throw "unexpected_lifecycle_failure"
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

    foreach ($record in $Records) {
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
                -not $starts.ContainsKey($key)
            ) "duplicate_service_start"

            $starts[$key] = $true
        } else {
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
        $globalCleanup = -1

        for ($i = 0; $i -lt $Records.Count; $i++) {
            $record = $Records[$i]

            if ($record.'runtime.id' -ne $runtimeID) {
                continue
            }

            if ($record.msg -ceq "vm.connected") {
                $globalConnection = $i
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
        }

        $previousID = $runtimeID
        $previousCleanup = $globalCleanup
    }
}
