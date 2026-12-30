"""Independent targeted Nix store maintenance regressions."""

import subprocess
import sys
import tempfile
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[2]

sys.path.insert(0, str(ROOT / "scripts"))

from nix_store_maintenance import (
    MaintenanceError,
    maintain,
    select_snapshots,
)


MODULE = "github.com/DaniDeer/hyperv-connect"


class NixStoreMaintenanceTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)

        self.root = Path(directory.name)

        self.store = self.root / "store"
        self.store.mkdir()

        self.evidence = self.root / "evidence"
        self.evidence.mkdir()

        self.calls = []
        self.inventory = []
        self.inventory_status = 0
        self.delete_status = 0

    def snapshot(self, identity, module=MODULE, suffix="source"):
        path = self.store / f"{identity * 32}-{suffix}"
        path.mkdir()

        (path / "go.mod").write_text(
            f"module {module}\n\ngo 1.26\n",
            encoding="utf-8",
        )

        return path

    def run_command(self, command, **_kwargs):
        self.calls.append(list(command))

        if command == ["nix-store", "--gc", "--print-dead"]:
            return subprocess.CompletedProcess(
                command,
                self.inventory_status,
                stdout="\n".join(map(str, self.inventory)),
                stderr="Inventory evidence\n",
            )

        if command[:2] == ["nix-store", "--delete"]:
            return subprocess.CompletedProcess(
                command,
                self.delete_status,
                stdout="Deletion evidence\n",
                stderr="",
            )

        self.fail(f"Unexpected maintenance command: {command}")

    def execute(self, action):
        try:
            return maintain(
                action,
                self.store,
                self.evidence,
                self.run_command,
            )
        except MaintenanceError as error:
            self.fail(f"Valid maintenance rejected: {error}")

    def test_select_exclusively_eligible_snapshots(self):
        eligible = self.snapshot("a")
        foreign = self.snapshot("b", module="example.org/foreign")
        live = self.snapshot("c")
        nonsource = self.snapshot("d", suffix="binary")

        redirected = self.store / f"{'f' * 32}-source"
        redirected.symlink_to(live, target_is_directory=True)

        try:
            selected = select_snapshots(
                self.store,
                [
                    str(eligible),
                    str(eligible),
                    str(foreign),
                    str(nonsource),
                    str(redirected),
                    str(self.root / "outside-source"),
                ],
            )
        except MaintenanceError as error:
            self.fail(f"Valid snapshot inventory rejected: {error}")

        self.assertEqual(selected, [eligible])

    def test_preview_never_deletes(self):
        eligible = self.snapshot("a")
        self.inventory = [eligible]

        self.assertEqual(self.execute("preview"), [eligible])

        self.assertEqual(
            self.calls,
            [["nix-store", "--gc", "--print-dead"]],
        )

        self.assertTrue(
            (self.evidence / "selected-paths.txt").is_file()
        )

    def test_clean_exclusively_selected_paths(self):
        eligible = self.snapshot("a")
        foreign = self.snapshot("b", module="example.org/foreign")

        self.inventory = [foreign, eligible]

        self.assertEqual(self.execute("clean"), [eligible])

        self.assertEqual(
            self.calls,
            [
                ["nix-store", "--gc", "--print-dead"],
                ["nix-store", "--delete", str(eligible)],
            ],
        )

    def test_empty_inventory_is_successful(self):
        self.assertEqual(self.execute("clean"), [])

        self.assertEqual(
            self.calls,
            [["nix-store", "--gc", "--print-dead"]],
        )

    def test_inventory_failure_prevents_deletion(self):
        self.inventory_status = 1

        with self.assertRaises(MaintenanceError):
            maintain(
                "clean",
                self.store,
                self.evidence,
                self.run_command,
            )

        self.assertFalse(
            any("--delete" in command for command in self.calls)
        )

    def test_deletion_failure_is_not_successful(self):
        self.inventory = [self.snapshot("a")]
        self.delete_status = 1

        with self.assertRaises(MaintenanceError):
            maintain(
                "clean",
                self.store,
                self.evidence,
                self.run_command,
            )

    def test_just_maintenance_recipes(self):
        for recipe, action in (
            ("nix-store-preview", "preview"),
            ("nix-store-clean", "clean"),
        ):
            result = subprocess.run(
                ["just", "--dry-run", recipe],
                cwd=ROOT,
                capture_output=True,
                text=True,
                check=False,
            )

            self.assertEqual(result.returncode, 0)

            self.assertEqual(
                result.stderr.strip(),
                f"python3 -B scripts/nix_store_maintenance.py {action}",
            )


if __name__ == "__main__":
    unittest.main()
