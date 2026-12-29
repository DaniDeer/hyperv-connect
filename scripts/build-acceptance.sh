#!/usr/bin/env bash

set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

echo "=== Verify source state ==="

if [[ -n "$(git status --porcelain)" ]]; then
    echo "ERROR: Acceptance requires a clean committed source state." >&2
    exit 1
fi

export GOTOOLCHAIN=local

test "$(go env GOVERSION)" = "go1.26.12"

go mod verify

revision="$(git rev-parse HEAD)"
short_revision="$(git rev-parse --short HEAD)"

mkdir -p dist

archive="$ROOT/dist/hyperv-connect-acceptance-$short_revision.tar.gz"

if [[ -e "$archive" ]]; then
    echo "ERROR: Acceptance archive already exists: $archive" >&2
    exit 1
fi

workdir="$(mktemp -d "$ROOT/dist/.acceptance.XXXXXXXX")"
trap 'rm -rf -- "$workdir"' EXIT

package="$workdir/package"
mkdir "$package"

echo "=== Build Windows host ==="

CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
    go build -mod=readonly -trimpath -buildvcs=true \
    -o "$package/hyperv-connect-host.exe" \
    ./cmd/host

echo "=== Build native acceptance executables ==="

CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
    go build -mod=readonly -trimpath -buildvcs=true -buildmode=exe \
    -o "$package/hyperv-connect-acceptance.exe" \
    ./cmd/acceptance

CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -mod=readonly -trimpath -buildvcs=true -buildmode=exe \
    -o "$package/hyperv-connect-acceptance" \
    ./cmd/acceptance

echo "=== Build Windows host tests ==="

CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
    go test -mod=readonly -trimpath -buildvcs=true -c \
    -o "$package/hyperv-connect-host.test.exe" \
    ./cmd/host

echo "=== Build Windows gateway tests ==="

CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
    go test -mod=readonly -trimpath -buildvcs=true -c \
    -o "$package/hyperv-connect-gateway.test.exe" \
    ./internal/gateway

echo "=== Build Windows dependency diagnostic tests ==="

CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
    go test -mod=readonly -trimpath -buildvcs=true -c \
    -o "$package/hyperv-connect-dependencylog.test.exe" \
    ./internal/dependencylog

echo "=== Copy acceptance tooling ==="

cp tests/acceptance/host.ps1 \
    tests/acceptance/evidence.ps1 \
    tests/acceptance/evidence-test.ps1 \
    tests/acceptance/exit-evidence.ps1 \
    tests/acceptance/exit-evidence-test.ps1 \
    tests/acceptance/watch-host-exit.ps1 \
    tests/acceptance/start-host.ps1 \
    tests/acceptance/guest.sh \
    tests/acceptance/recovery.sh \
    tests/acceptance/start-guest.sh \
    tests/acceptance/network-probes.py \
    tests/acceptance/network-probes-test.py \
    tests/acceptance/network-performance.py \
    tests/acceptance/network-performance-test.py \
    tests/acceptance/watch-host-performance.ps1 \
    tests/acceptance/host-performance-test.ps1 \
    tests/acceptance/recovery-test.py \
    tests/acceptance/run-guest.sh \
    tests/acceptance/run-guest-test.py \
    tests/acceptance/run-host.ps1 \
    tests/acceptance/run-host-test.ps1 \
    tests/acceptance/host-profile.example.yaml \
    tests/acceptance/guest-profile.example.yaml \
    tests/acceptance/verify-profile.example.yaml \
    tests/acceptance/guest-profile.example.env \
    tests/acceptance/host-telemetry.example.yaml \
    tests/acceptance/capacity-resources.example.yaml \
    tests/acceptance/README.md \
    "$package/"

echo "=== Record build metadata ==="

{
    echo "Source revision: $revision"
    echo "Source tree: $(git rev-parse 'HEAD^{tree}')"
    echo "Source state: clean"
    echo "Branch: $(git branch --show-current)"
    echo "Build timestamp: $(date -u +%FT%TZ)"
    echo "Target: windows/amd64"
    echo "CGO_ENABLED: 0"

    go version

    echo
    echo "=== Module graph ==="

    go list -mod=readonly -m all

    echo
    echo "=== Host binary metadata ==="

    go version -m "$package/hyperv-connect-host.exe"

} >"$package/build-info.txt"

echo "=== Generate and verify checksums ==="

(
    cd "$package"

    sha256sum \
        hyperv-connect-host.exe \
        hyperv-connect-acceptance.exe \
        hyperv-connect-acceptance \
        hyperv-connect-host.test.exe \
        hyperv-connect-gateway.test.exe \
        hyperv-connect-dependencylog.test.exe \
        host.ps1 \
        evidence.ps1 \
        evidence-test.ps1 \
        exit-evidence.ps1 \
        exit-evidence-test.ps1 \
        watch-host-exit.ps1 \
        start-host.ps1 \
        guest.sh \
        recovery.sh \
        start-guest.sh \
        network-probes.py \
        network-probes-test.py \
        network-performance.py \
        network-performance-test.py \
        watch-host-performance.ps1 \
        host-performance-test.ps1 \
        recovery-test.py \
        run-guest.sh \
        run-guest-test.py \
        run-host.ps1 \
        run-host-test.ps1 \
        host-profile.example.yaml \
        guest-profile.example.yaml \
        verify-profile.example.yaml \
        guest-profile.example.env \
        host-telemetry.example.yaml \
        capacity-resources.example.yaml \
        README.md \
        build-info.txt \
        >SHA256SUMS

    sha256sum -c SHA256SUMS
)

echo "=== Verify unchanged source state ==="

test "$(git rev-parse HEAD)" = "$revision"
test -z "$(git status --porcelain)"

echo "=== Package acceptance artifacts ==="

tar -czf "$workdir/archive.tar.gz" \
    -C "$package" .

mv "$workdir/archive.tar.gz" "$archive"

echo "=== Archive integrity ==="

sha256sum "$archive"
ls -lh "$archive"

echo "PASS: Native acceptance package prepared."
