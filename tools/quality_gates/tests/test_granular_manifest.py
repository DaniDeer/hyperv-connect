"""Independent granular gate composition contract."""

import unittest
from pathlib import Path

from tools.quality_gates.plan import load_plan


ROOT = Path(__file__).resolve().parents[3]

INFRASTRUCTURE = (
    ("infrastructure-nix", "infrastructure",
     "infrastructure/nix/verify.sh"),
    ("development-toolchain", "development-tooling",
     "development_tooling/verify-toolchain.sh"),
    ("development-regressions", "development-tooling",
     "development_tooling/verify-regressions.sh"),
    ("development-environment", "development-tooling",
     "development_tooling/verify-environment.sh"),
    ("infrastructure-shell", "infrastructure",
     "infrastructure/shell/verify.sh"),
    ("acceptance-python", "infrastructure",
     "infrastructure/acceptance/verify-python.sh"),
    ("acceptance-powershell", "infrastructure",
     "infrastructure/acceptance/verify-powershell.sh"),
    ("repository", "repository",
     "repository/verify.sh"),
)

EXPECTED = tuple(
    (
        gate,
        package,
        f"tools/quality_gates/{script}",
        "local" if gate == "development-regressions" else "never",
    )
    for gate, package, script in INFRASTRUCTURE
) + tuple(
    (gate, package, f"scripts/verify-{gate}.sh", cache)
    for gate, package, cache in (
        ("formatting", "product", "never"),
        ("code", "product", "never"),
        ("tests", "product", "local"),
        ("security", "security", "never"),
        ("documentation", "documentation", "never"),
    )
)


class GranularManifestTests(unittest.TestCase):
    def test_exact_granular_plan(self):
        plan = load_plan(ROOT)

        self.assertEqual(
            tuple(
                (gate.id, gate.package, gate.script, gate.cache)
                for gate in plan.gates
            ),
            EXPECTED,
        )
