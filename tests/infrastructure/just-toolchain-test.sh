#!/usr/bin/env bash

set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"

failed=0

for system in x86_64-linux aarch64-linux; do
    for shell in default docs; do
        if ! present="$(nix eval \
            --no-update-lock-file \
            --json \
            --apply 'shell: builtins.any (package: (package.pname or "") == "just") shell.nativeBuildInputs' \
            ".#devShells.${system}.${shell}")"; then
            echo "ERROR: Flake evaluation failed: $system/$shell" >&2
            exit 2
        fi

        case "$present" in
            true)
                echo "PASS: Just available in $system/$shell"
                ;;
            false)
                echo "FAIL: Just missing from $system/$shell"
                failed=1
                ;;
            *)
                echo "ERROR: Unexpected evaluation result: $present" >&2
                exit 2
                ;;
        esac
    done
done

exit "$failed"
