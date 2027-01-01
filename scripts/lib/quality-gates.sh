#!/usr/bin/env bash

# Shared canonical gate orchestration.
# The selected dispatcher owns execution of an individual gate.

execute_quality_gate() {
    local root="$1"
    local check="$2"
    local script="$3"
    local started_at=$SECONDS

    "$root/$script" || return "$?"

    printf '\nPASS: %s (%ds)\n' \
        "$check" "$((SECONDS - started_at))"
}

run_quality_gates() {
    local root="$1"
    local dispatcher="$2"
    local baseline="${3:-}"
    local go_version
    local cgo_enabled
    local plan
    local gate
    local _package
    local script
    local policy
    local check
    local count=0

    if [[ -n "$baseline" ]]; then
        plan="$(python3 -B -m tools.quality_gates.plan "$root" --baseline "$baseline")" || return "$?"
    else
        plan="$(python3 -B -m tools.quality_gates.plan "$root")" || return "$?"
    fi

    export GOTOOLCHAIN=local

    go_version="$(go env GOVERSION)" || return "$?"
    cgo_enabled="$(go env CGO_ENABLED)" || return "$?"

    test "$go_version" = "go1.26.12" || return 1
    test "$cgo_enabled" = "1" || return 1

    local started_at=$SECONDS

    while IFS=$'\t' read -r gate _package script policy; do
        check="verify-$gate.sh"

        printf '\n=== Running %s ===\n\n' "$check"

        "$dispatcher" "$root" "$check" "$script" "$policy" || return "$?"

        count=$((count + 1))
    done <<<"$plan"

    printf '\nAll %d quality gates passed in %ds.\n' \
        "$count" "$((SECONDS - started_at))"
}
