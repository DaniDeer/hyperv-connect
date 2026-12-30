#!/usr/bin/env bash

set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

echo "=== Nix formatting ==="

nix_files=()
shell_files=()

file_list="$(mktemp)"
trap 'rm -f -- "$file_list"' EXIT

git ls-files -z \
    --cached \
    --others \
    --exclude-standard \
    -- '*.nix' '*.sh' >"$file_list"

while IFS= read -r -d '' file; do
    [[ -f "$file" ]] || continue

    case "$file" in
        *.nix)
            nix_files+=("$file")
            ;;
        *.sh)
            shell_files+=("$file")
            ;;
    esac
done <"$file_list"

if ((${#nix_files[@]} > 0)); then
    nixfmt --check "${nix_files[@]}"
fi

echo "=== Nix flake validation ==="

nix flake check \
    --no-build \
    --all-systems \
    --no-update-lock-file

echo "=== Qualification toolchain regression ==="

bash tests/infrastructure/just-toolchain-test.sh

echo "=== Canonical Just recipe regression ==="

bash tests/infrastructure/just-recipes-test.sh

echo "=== Declarative qualification contracts ==="
python3 -B tests/infrastructure/qualification-contract-test.py
python3 -B tests/infrastructure/qualification-contract-boundary-test.py

echo "=== Repository qualification guards ==="
python3 -B tests/infrastructure/qualification-repository-test.py
python3 -B tests/infrastructure/qualification-repository-boundary-test.py

echo "=== Controlled milestone integration ==="
python3 -B tests/infrastructure/qualification-commit-test.py
python3 -B tests/infrastructure/qualification-commit-boundary-test.py
python3 -B tests/infrastructure/qualification-push-test.py
python3 -B tests/infrastructure/qualification-push-boundary-test.py

echo "=== Structured qualification runner ==="
python3 -B tests/infrastructure/qualification-test-runner-test.py
python3 -B tests/infrastructure/qualification-test-runner-boundary-test.py
python3 -B tests/infrastructure/qualification-phases-test.py
python3 -B tests/infrastructure/qualification-phases-boundary-test.py

echo "=== Final qualification and local test cache ==="
python3 -B tests/infrastructure/qualification-finalize-test.py
python3 -B tests/infrastructure/qualification-finalize-boundary-test.py
python3 -B tests/infrastructure/qualification-cache-inputs-test.py
python3 -B tests/infrastructure/qualification-cache-inputs-boundary-test.py
python3 -B tests/infrastructure/qualification-cache-inputs-artifact-test.py
python3 -B tests/infrastructure/qualification-cache-storage-test.py
python3 -B tests/infrastructure/qualification-cache-storage-boundary-test.py
python3 -B tests/infrastructure/qualification-cache-execution-test.py
python3 -B tests/infrastructure/qualification-cache-execution-boundary-test.py
python3 -B tests/infrastructure/qualification-cache-runtime-test.py
python3 -B tests/infrastructure/qualification-cache-runtime-boundary-test.py
python3 -B tests/infrastructure/qualification-cache-integration-test.py
python3 -B tests/infrastructure/qualification-cache-integration-boundary-test.py
python3 -B tests/infrastructure/qualification-cache-replay-test.py
python3 -B tests/infrastructure/qualification-skill-test.py

echo "=== Targeted Nix store maintenance ==="
python3 -B tests/infrastructure/nix-store-maintenance-test.py
python3 -B tests/infrastructure/nix-store-maintenance-boundary-test.py

echo "=== Development environment contracts ==="
python3 -B tests/infrastructure/development-environment-test.py
python3 -B tests/infrastructure/development-environment-boundary-test.py

echo "=== Bash syntax ==="

for file in "${shell_files[@]}"; do
    bash -n "$file"
done

echo "=== ShellCheck ==="

if ((${#shell_files[@]} > 0)); then
    shellcheck "${shell_files[@]}"
fi

echo "=== Shell formatting ==="

if ((${#shell_files[@]} > 0)); then
    shfmt -i 4 -ci -d "${shell_files[@]}"
fi

echo "=== Acceptance network probe regression ==="

python3 -B tests/acceptance/network-probes-test.py

echo "=== Network performance regression ==="

python3 -B tests/acceptance/network-performance-test.py

echo "=== Managed recovery regression ==="

python3 -B tests/acceptance/recovery-test.py

echo "=== Guest orchestrator regression ==="

python3 -B tests/acceptance/run-guest-test.py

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

echo "=== GitHub Actions validation ==="

if [[ -d .github/workflows ]] &&
    [[ -n "$(find .github/workflows -maxdepth 1 -type f \
        \( -name '*.yml' -o -name '*.yaml' \) -print -quit)" ]]; then
    actionlint
else
    echo "SKIP: No GitHub Actions workflows found."
fi

echo "All infrastructure checks passed."
