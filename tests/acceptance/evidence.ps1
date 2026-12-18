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
