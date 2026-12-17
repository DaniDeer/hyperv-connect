#!/usr/bin/env bash

set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

echo "=== Markdown linting ==="
markdownlint-cli2

echo "=== Local documentation links ==="
files=()
file_list="$(mktemp)"
trap 'rm -f -- "$file_list"' EXIT

git ls-files -z \
    --cached \
    --others \
    --exclude-standard \
    -- '*.md' >"$file_list"

while IFS= read -r -d '' file; do
    if [[ -f "$file" ]]; then
        files+=("$file")
    fi
done <"$file_list"

if ((${#files[@]} == 0)); then
    echo "ERROR: No Markdown files found."
    exit 1
fi

lychee \
    --offline \
    --include-fragments=anchor-only \
    --no-progress \
    --root-dir "$ROOT" \
    "${files[@]}"

echo "=== Strict Zensical site build ==="
nix run --no-update-lock-file "path:$ROOT#zensical" -- build --clean --strict

echo "=== Verify bundled Mermaid runtime and notices ==="
runtime="$(nix build --no-update-lock-file --no-link --print-out-paths \
    "path:$ROOT#mermaid-runtime")"
site_runtime="$ROOT/site/assets/javascripts/mermaid-12.4.1.min.js"
test -s "$site_runtime"
cmp "$runtime/share/mermaid/mermaid-12.4.1.min.js" "$site_runtime"
cmp "$runtime/share/mermaid/LICENSE" \
    "$ROOT/site/third-party/mermaid-LICENSE.txt"
cmp "$runtime/share/mermaid/THIRD_PARTY_NOTICES" \
    "$ROOT/site/third-party/mermaid-THIRD_PARTY_NOTICES.txt"

bundle="$(find "$ROOT/site/assets/javascripts" -maxdepth 1 \
    -type f -name 'bundle.*.min.js' -print -quit)"
test -n "$bundle"
grep -Fq \
    'lt(new URL("assets/javascripts/mermaid-12.4.1.min.js",__md_scope))' \
    "$bundle"
if grep -Fq 'https://unpkg.com/mermaid@12/dist/mermaid.min.js' "$bundle"; then
    echo "ERROR: Generated UI bundle still points Mermaid at unpkg." >&2
    exit 1
fi

source_diagram_count="$(grep -Rho '^```mermaid[[:space:]]*$' "$ROOT/docs" \
    --include='*.md' | wc -l | tr -d ' ')"
diagram_count="$(grep -Rho '<pre class="mermaid"><code>' "$ROOT/site" \
    --include='*.html' | wc -l | tr -d ' ')"
if [[ "$source_diagram_count" -eq 0 || "$diagram_count" -ne "$source_diagram_count" ]]; then
    echo "ERROR: Mermaid source/generated diagram counts differ ($source_diagram_count source, $diagram_count generated)." >&2
    exit 1
fi

test -s "$ROOT/site/index.html"

for page in \
    requirements architecture evaluation adr roadmap; do
    test -s "$ROOT/site/$page/index.html"
done

echo "=== Generated-site links ==="

html_files=()
while IFS= read -r -d '' page; do
    html_files+=("$page")
done < <(find "$ROOT/site" -type f -name '*.html' -print0)

if ((${#html_files[@]} == 0)); then
    echo "ERROR: Zensical generated no HTML pages." >&2
    exit 1
fi

(
    cd "$ROOT/site"

    if [[ -e hyperv-connect || -L hyperv-connect ]]; then
        echo "ERROR: Unexpected path at the Pages base URL test location." >&2
        exit 1
    fi

    mkdir hyperv-connect
    trap 'rm -rf -- hyperv-connect' EXIT

    for entry in *; do
        if [[ "$entry" != "hyperv-connect" ]]; then
            ln -s "../$entry" "hyperv-connect/$entry"
        fi
    done

    lychee \
        --offline \
        --include-fragments=anchor-only \
        --no-progress \
        --root-dir "$ROOT/site" \
        "${html_files[@]}"
)

echo "All documentation checks passed."
