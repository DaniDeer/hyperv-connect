#!/usr/bin/env bash

set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../../../.." && pwd)"
cd "$ROOT"

echo "=== Nix formatting ==="

nix_files=()

file_list="$(mktemp)"
trap 'rm -f -- "$file_list"' EXIT

git ls-files -z \
    --cached \
    --others \
    --exclude-standard \
    -- '*.nix' >"$file_list"

while IFS= read -r -d '' file; do
    [[ -f "$file" ]] || continue
    nix_files+=("$file")
done <"$file_list"

if ((${#nix_files[@]} > 0)); then
    nixfmt --check "${nix_files[@]}"
fi

echo "=== Nix flake validation ==="

nix flake check \
    --no-build \
    --all-systems \
    --no-update-lock-file
