#!/usr/bin/env bash

set +x
set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd -P)"
TOOLCHAIN="$ROOT/.devcontainer/.toolchain"

cd "$ROOT"

echo "Initializing hyperv-connect development environment"

if [[ -n "${GITHUB_TOKEN:-}" ]]; then
    echo "Using authenticated GitHub API access"
    export NIX_CONFIG="${NIX_CONFIG:-}"$'\n'"access-tokens = github.com=${GITHUB_TOKEN}"
else
    echo "Using unauthenticated GitHub API access"
fi

if [[ ! -f flake.lock ]]; then
    echo "ERROR: flake.lock is missing"
    exit 1
fi

echo "Building pinned development toolchain"

nix build \
    --no-update-lock-file \
    --out-link "$TOOLCHAIN" \
    .#toolchain

echo "Validating development toolchain"

export PATH="$TOOLCHAIN/bin:$PATH"
export GOTOOLCHAIN=local

echo "Validating persistent toolchain garbage collection root"

toolchain_store_path="$(readlink -f -- "$TOOLCHAIN")"
toolchain_roots="$(nix-store --query --roots "$toolchain_store_path")"

if ! grep -Fxq -- "$TOOLCHAIN -> $toolchain_store_path" <<<"$toolchain_roots"; then
    echo "ERROR: Persistent development toolchain GC root missing" >&2
    exit 1
fi

"$TOOLCHAIN/bin/go" version
"$TOOLCHAIN/bin/gopls" version
"$TOOLCHAIN/bin/nixfmt" --version
"$TOOLCHAIN/bin/pwsh" --version
"$TOOLCHAIN/bin/golangci-lint" version
"$TOOLCHAIN/bin/just" --version
"$TOOLCHAIN/bin/python3" --version
"$TOOLCHAIN/bin/du" --version
"$TOOLCHAIN/bin/df" --version

# Zensical is qualified separately by verify-documentation.sh.

echo "Development environment initialized successfully"
