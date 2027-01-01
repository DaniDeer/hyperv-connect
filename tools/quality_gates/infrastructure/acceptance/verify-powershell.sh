#!/usr/bin/env bash

set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../../../.." && pwd)"
cd "$ROOT"

echo "=== PowerShell syntax validation ==="

# PowerShell variables must not be expanded by Bash.
# shellcheck disable=SC2016
pwsh -NoLogo -NoProfile -NonInteractive -Command '
    $ErrorActionPreference = "Stop"

    $files = @(
        Get-ChildItem -LiteralPath "tests/acceptance" `
            -Filter "*.ps1" -File -Recurse
    )

    if ($files.Count -eq 0) {
        throw "No PowerShell acceptance scripts found."
    }

    foreach ($file in $files) {
        $tokens = $null
        $errors = $null

        $null = [System.Management.Automation.Language.Parser]::ParseFile(
            $file.FullName,
            [ref]$tokens,
            [ref]$errors
        )

        if ($errors.Count -gt 0) {
            $errors | Format-List
            throw "PowerShell syntax validation failed: $($file.Name)"
        }

        Write-Host "[PASS] $($file.Name)"
    }

    Write-Host "PASS: PowerShell syntax validation completed."
'

echo "=== Host preflight regression ==="

pwsh -NoLogo -NoProfile -NonInteractive \
    -File tests/acceptance/run-host-test.ps1

echo "=== Host performance regression ==="

pwsh -NoLogo -NoProfile -NonInteractive \
    -File tests/acceptance/host-performance-test.ps1
