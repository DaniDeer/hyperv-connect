#!/usr/bin/env bash

set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)"

fixture="$(mktemp -d)"
trap 'rm -rf -- "$fixture"' EXIT

cp "$ROOT/justfile" "$fixture/justfile"

mkdir "$fixture/bin"

cat >"$fixture/bin/go" <<'GO'
#!/usr/bin/env bash
printf '%s\n' "$GOTOOLCHAIN" "$@"
exit "${TEST_GO_EXIT:-0}"
GO

chmod +x "$fixture/bin/go"

cd "$fixture"

export PATH="$fixture/bin:$PATH"

expected="$(printf '%s\n' \
    local test -mod=readonly -race -timeout=180s ./...)"

actual="$(just test-dev)"

test "$actual" = "$expected"

expected="$(printf '%s\n' \
    local test -mod=readonly -race -timeout=180s \
    ./internal/host ./internal/guest)"

actual="$(just test-dev ./internal/host ./internal/guest)"

test "$actual" = "$expected"

if TEST_GO_EXIT=7 just test-dev >/dev/null 2>&1; then
    echo "FAIL: Development test failure not propagated"
    exit 1
fi

echo "PASS: Native development test recipe"
