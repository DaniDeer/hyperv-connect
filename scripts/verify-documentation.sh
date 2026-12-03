#!/usr/bin/env bash

set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

echo "=== Markdown lint ==="
markdownlint-cli2

echo "=== Link validation ==="
lychee \
    --offline \
    --include-fragments=anchor-only \
    --no-progress \
    --root-dir "$ROOT" \
    README.md \
    AGENTS.md \
    CONTRIBUTING.md \
    SECURITY.md \
    'docs/**/*.md' \
    'experiments/**/*.md' \
    'patches/**/*.md'

echo "=== Documentation build ==="
zensical build \
    --config-file zensical.toml \
    --clean \
    --strict

test -s site/index.html

echo "All documentation checks passed."
