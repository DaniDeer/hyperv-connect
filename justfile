default:
    @just --list

verify-infrastructure:
    bash scripts/verify-infrastructure.sh

verify-formatting:
    bash scripts/verify-formatting.sh

verify-code:
    bash scripts/verify-code.sh

verify-tests:
    bash scripts/verify-tests.sh

verify-security:
    bash scripts/verify-security.sh

verify-documentation:
    bash scripts/verify-documentation.sh

verify-all:
    bash scripts/verify-all.sh

# Preview unreferenced project source snapshots.
nix-store-preview:
    python3 -B scripts/nix_store_maintenance.py preview

# Delete exclusively unreferenced project source snapshots.
nix-store-clean:
    python3 -B scripts/nix_store_maintenance.py clean

# Commit exclusively qualified milestone changes.
[positional-arguments]
qualification-commit evidence message:
    python3 -B -m tools.qualification.commit -- "$1" "$2"

# Publish exclusively an explicitly qualified milestone.
[positional-arguments]
push evidence:
    python3 -B -m tools.qualification.push -- "$1"

# Establish a declarative qualification session.
[positional-arguments]
qualification-start manifest:
    python3 -B -m tools.qualification.phases start -- "$1"

# Establish independent expected RED failures.
[positional-arguments]
qualification-red evidence:
    python3 -B -m tools.qualification.phases red -- "$1"

# Verify unchanged independent regressions.
[positional-arguments]
qualification-green evidence:
    python3 -B -m tools.qualification.phases green -- "$1"

# Execute supplementary boundary and repeated race regressions.
[positional-arguments]
qualification-boundary evidence:
    python3 -B -m tools.qualification.phases boundary -- "$1"

# Execute complete canonical milestone qualification.
[positional-arguments]
qualification-final evidence:
    python3 -B -m tools.qualification.finalize -- "$1"

# Execute all quality gates with an explicitly enabled local test cache.
verify-all-cached:
    bash tools/qualification_cache/verify-all.sh

# Execute only the canonical Go test gate with a local result cache.
[positional-arguments]
verify-tests-cached *options:
    GOTOOLCHAIN=local python3 -B -m tools.qualification_cache.gate "$@"

# Finalize a qualified milestone using validated local test cache evidence.
[positional-arguments]
qualification-final-cached evidence:
    python3 -B -m tools.qualification.finalize --cached -- "$1"

# Execute focused race-enabled development tests with native Go caching.
[positional-arguments]
test-dev *packages:
    if (($# == 0)); then set -- ./...; fi; GOTOOLCHAIN=local go test -mod=readonly -race -timeout=180s "$@"
