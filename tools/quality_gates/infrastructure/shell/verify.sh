#!/usr/bin/env bash

set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../../../.." && pwd)"
cd "$ROOT"

shell_files=()

file_list="$(mktemp)"
trap 'rm -f -- "$file_list"' EXIT

git ls-files -z \
    --cached \
    --others \
    --exclude-standard \
    -- '*.sh' >"$file_list"

while IFS= read -r -d '' file; do
    [[ -f "$file" ]] || continue
    shell_files+=("$file")
done <"$file_list"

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
