#!/usr/bin/env bash

set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"

command -v just >/dev/null

just --list >/dev/null

for gate in \
    infrastructure \
    formatting \
    code \
    tests \
    security \
    documentation \
    all; do

    expected="bash scripts/verify-${gate}.sh"

    test -f "scripts/verify-${gate}.sh"

    actual="$(just --dry-run "verify-${gate}" 2>&1)"

    if [[ "$actual" != "$expected" ]]; then
        printf 'FAIL: Unexpected recipe: %s\n' "$gate" >&2
        printf 'Expected: %s\nActual: %s\n' "$expected" "$actual" >&2
        exit 1
    fi

    printf 'PASS: Canonical recipe verify-%s\n' "$gate"
done

for system in x86_64-linux aarch64-linux; do
    present="$(nix eval \
        --no-update-lock-file \
        --json \
        --apply 'shell: builtins.any (package: (package.pname or "") == "just") shell.nativeBuildInputs' \
        ".#devShells.${system}.security")"

    if [[ "$present" != "false" ]]; then
        printf 'FAIL: Security shell scope changed: %s\n' "$system" >&2
        exit 1
    fi

    printf 'PASS: Security shell isolated: %s\n' "$system"
done
