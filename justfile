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
    python3 -B scripts/qualification/commit.py -- "$1" "$2"

# Publish exclusively an explicitly qualified milestone.
[positional-arguments]
push evidence:
    python3 -B scripts/qualification/push.py -- "$1"

# Establish a declarative qualification session.
[positional-arguments]
qualification-start manifest:
    python3 -B scripts/qualification/phases.py start -- "$1"

# Establish independent expected RED failures.
[positional-arguments]
qualification-red evidence:
    python3 -B scripts/qualification/phases.py red -- "$1"

# Verify unchanged independent regressions.
[positional-arguments]
qualification-green evidence:
    python3 -B scripts/qualification/phases.py green -- "$1"

# Execute supplementary boundary and repeated race regressions.
[positional-arguments]
qualification-boundary evidence:
    python3 -B scripts/qualification/phases.py boundary -- "$1"
