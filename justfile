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
