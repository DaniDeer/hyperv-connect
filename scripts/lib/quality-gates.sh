#!/usr/bin/env bash

# Shared canonical gate orchestration.
# The selected dispatcher owns execution of an individual gate.

execute_quality_gate() {
    local root="$1"
    local check="$2"
    local started_at=$SECONDS

    "$root/scripts/$check" || return "$?"

    printf '\nPASS: %s (%ds)\n' \
        "$check" "$((SECONDS - started_at))"
}

run_quality_gates() {
    local root="$1"
    local dispatcher="$2"
    local go_version
    local cgo_enabled
    local check

    export GOTOOLCHAIN=local

    go_version="$(go env GOVERSION)" || return "$?"
    cgo_enabled="$(go env CGO_ENABLED)" || return "$?"

    test "$go_version" = "go1.26.12" || return 1
    test "$cgo_enabled" = "1" || return 1

    local checks=(
        verify-infrastructure.sh
        verify-formatting.sh
        verify-code.sh
        verify-tests.sh
        verify-security.sh
        verify-documentation.sh
    )

    local started_at=$SECONDS

    for check in "${checks[@]}"; do
        printf '\n=== Running %s ===\n\n' "$check"

        "$dispatcher" "$root" "$check" || return "$?"
    done

    printf '\nAll %d quality gates passed in %ds.\n' \
        "${#checks[@]}" "$((SECONDS - started_at))"
}
