"""Boundary regressions for targeted store maintenance."""

import os
import runpy
import unittest
from pathlib import Path


fixtures = runpy.run_path(
    str(Path(__file__).with_name("nix-store-maintenance-test.py"))
)

from nix_store_maintenance import (
    MaintenanceError,
    maintain,
    select_snapshots,
)


class NixStoreMaintenanceBoundaryTests(unittest.TestCase):
    def setUp(self):
        self.fixture = fixtures["NixStoreMaintenanceTests"](
            "test_preview_never_deletes"
        )

        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.store = self.fixture.store
        self.evidence = self.fixture.evidence

    def test_exact_module_identity(self):
        path = self.fixture.snapshot(
            "a",
            module="github.com/DaniDeer/hyperv-connect-other",
        )

        self.assertEqual(
            select_snapshots(self.store, [str(path)]),
            [],
        )

    def test_symbolic_module_file(self):
        path = self.fixture.snapshot("a")
        original = self.fixture.snapshot("b")

        module = path / "go.mod"
        module.unlink()
        module.symlink_to(original / "go.mod")

        self.assertEqual(
            select_snapshots(self.store, [str(path)]),
            [],
        )

    def test_nonregular_module_file(self):
        path = self.fixture.snapshot("a")

        module = path / "go.mod"
        module.unlink()
        os.mkfifo(module)

        self.assertEqual(
            select_snapshots(self.store, [str(path)]),
            [],
        )

    def test_oversized_module_file(self):
        path = self.fixture.snapshot("a")
        module = path / "go.mod"

        with module.open("ab") as stream:
            stream.write(b"\n" * 65536)

        self.assertEqual(
            select_snapshots(self.store, [str(path)]),
            [],
        )

    def test_noncanonical_store_paths(self):
        path = self.fixture.snapshot("a")
        invalid = self.fixture.snapshot("e")

        self.assertEqual(
            select_snapshots(
                self.store,
                [
                    str(path) + "/",
                    str(self.store) + "/./" + path.name,
                    str(self.store) + "/../store/" + path.name,
                    str(invalid),
                ],
            ),
            [],
        )

    def test_deterministic_snapshot_selection(self):
        first = self.fixture.snapshot("a")
        second = self.fixture.snapshot("b")

        self.assertEqual(
            select_snapshots(
                self.store,
                [str(second), str(first), str(second)],
            ),
            [first, second],
        )

    def test_invalid_operation_never_executes(self):
        with self.assertRaises(MaintenanceError):
            maintain(
                "force",
                self.store,
                self.evidence,
                self.fixture.run_command,
            )

        self.assertEqual(self.fixture.calls, [])

    def test_inventory_failure_preserves_evidence(self):
        self.fixture.inventory_status = 1

        with self.assertRaises(MaintenanceError):
            maintain(
                "clean",
                self.store,
                self.evidence,
                self.fixture.run_command,
            )

        self.assertTrue((self.evidence / "inventory.log").is_file())
        self.assertEqual(len(self.fixture.calls), 1)

    def test_deletion_failure_preserves_evidence(self):
        path = self.fixture.snapshot("a")
        self.fixture.inventory = [path]
        self.fixture.delete_status = 1

        with self.assertRaises(MaintenanceError):
            maintain(
                "clean",
                self.store,
                self.evidence,
                self.fixture.run_command,
            )

        self.assertTrue((self.evidence / "cleanup.log").is_file())

        self.assertEqual(
            self.fixture.calls[-1],
            ["nix-store", "--delete", str(path)],
        )

    def test_selection_report_precedes_deletion(self):
        path = self.fixture.snapshot("a")
        self.fixture.inventory = [path]

        reported = []

        def report(selected):
            self.assertEqual(len(self.fixture.calls), 1)
            reported.extend(selected)

        maintain(
            "clean",
            self.store,
            self.evidence,
            self.fixture.run_command,
            report=report,
        )

        self.assertEqual(reported, [path])
        self.assertEqual(len(self.fixture.calls), 2)


if __name__ == "__main__":
    unittest.main()
