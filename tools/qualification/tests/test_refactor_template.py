"""Contract coverage for the reusable refactoring template."""

import unittest
from pathlib import Path

from tools.qualification.contract import load_manifest


ROOT = Path(__file__).resolve().parents[3]

TEMPLATE = (
    ROOT
    / ".agents/skills/hvc-qualification/assets"
    / "milestone-refactor.example.json"
)


class RefactoringTemplateTests(unittest.TestCase):

    def test_refactoring_manifest_contract(self):
        manifest = load_manifest(TEMPLATE)

        self.assertEqual(
            manifest["schemaVersion"],
            1,
        )

        self.assertEqual(
            {entry["operation"] for entry in manifest["files"]},
            {"add", "modify", "delete"},
        )

        deleted = [
            entry
            for entry in manifest["files"]
            if entry["operation"] == "delete"
        ]

        self.assertEqual(len(deleted), 1)

        self.assertEqual(
            deleted[0]["role"],
            "implementation",
        )

        self.assertTrue(
            all(suite["controls"] for suite in manifest["suites"])
        )


if __name__ == "__main__":
    unittest.main()
