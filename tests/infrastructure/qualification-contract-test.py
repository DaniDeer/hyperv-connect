import copy
import json
from pathlib import Path
import sys
import tempfile
import unittest

sys.path.insert(
    0,
    str(Path(__file__).resolve().parents[2] / "scripts" / "qualification"),
)

from contract import ContractError, load_manifest


def valid_manifest():
    return {
        "schemaVersion": 1,
        "id": "framework-plan-validation",
        "baseline": "a" * 40,
        "commitMessage": "feat(acceptance): validate declarative plans",
        "repetitions": 50,
        "files": [
            {
                "path": "internal/acceptance/framework/plan.go",
                "operation": "add",
                "role": "implementation",
            },
            {
                "path": "internal/acceptance/framework/plan_test.go",
                "operation": "add",
                "role": "regression",
            },
            {
                "path": "internal/acceptance/framework/plan_boundary_test.go",
                "operation": "add",
                "role": "boundary",
            },
        ],
        "suites": [
            {
                "package": "./internal/acceptance/framework",
                "red": ["TestValidatePlanValid"],
                "controls": ["TestValidatePlanMissing"],
                "boundary": ["TestValidatePlanBoundary"],
            },
        ],
    }


class MilestoneContractTests(unittest.TestCase):

    def load(self, value):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "milestone.json"
            path.write_text(json.dumps(value), encoding="utf-8")
            return load_manifest(path)

    def test_valid(self):
        manifest = valid_manifest()

        try:
            actual = self.load(manifest)
        except ContractError as error:
            self.fail(f"Valid milestone rejected: {error}")

        self.assertEqual(actual, manifest)

    def test_multiple_suites(self):
        manifest = valid_manifest()

        manifest["suites"].append({
            "package": "./internal/acceptance/framework/console",
            "red": ["TestConsoleReporting"],
            "controls": [],
            "boundary": ["TestConsoleBoundary"],
        })

        manifest["files"].extend([
            {
                "path": "internal/acceptance/framework/console/reporter.go",
                "operation": "add",
                "role": "implementation",
            },
            {
                "path": "internal/acceptance/framework/console/reporter_test.go",
                "operation": "add",
                "role": "regression",
            },
            {
                "path": "internal/acceptance/framework/console/reporter_boundary_test.go",
                "operation": "add",
                "role": "boundary",
            },
        ])

        try:
            actual = self.load(manifest)
        except ContractError as error:
            self.fail(f"Valid multi-package milestone rejected: {error}")

        self.assertEqual(actual, manifest)

    def test_invalid_common_fields(self):
        fields = {
            "schemaVersion": [0, 2, True, "1"],
            "id": ["", "../escape", "-option", "two words", "a" * 65],
            "baseline": ["HEAD", "1234", "z" * 40],
            "commitMessage": ["", "invalid\nmessage", "a" * 161],
            "repetitions": [0, 101, True, "50"],
            "files": [[], None],
            "suites": [[], None],
        }

        for field, values in fields.items():
            for value in values:
                with self.subTest(field=field, value=value):
                    manifest = valid_manifest()
                    manifest[field] = value

                    with self.assertRaises(ContractError):
                        self.load(manifest)

    def test_missing_and_unknown_fields(self):
        for name in valid_manifest():
            with self.subTest(missing=name):
                manifest = valid_manifest()
                del manifest[name]

                with self.assertRaises(ContractError):
                    self.load(manifest)

        manifest = valid_manifest()
        manifest["command"] = "anything"

        with self.assertRaises(ContractError):
            self.load(manifest)

    def test_invalid_file_contract(self):
        values = [
            ("path", "/etc/passwd"),
            ("path", "../escape"),
            ("path", "internal/../escape"),
            ("path", ".git/config"),
            ("path", "internal//plan.go"),
            ("path", "internal\\plan.go"),
            ("path", "internal/plan go"),
            ("operation", "delete"),
            ("operation", "execute"),
            ("role", "unknown"),
        ]

        for field, value in values:
            with self.subTest(field=field, value=value):
                manifest = valid_manifest()
                manifest["files"][0][field] = value

                with self.assertRaises(ContractError):
                    self.load(manifest)

    def test_duplicate_file(self):
        manifest = valid_manifest()
        manifest["files"].append(copy.deepcopy(manifest["files"][0]))

        with self.assertRaises(ContractError):
            self.load(manifest)

    def test_missing_file_roles(self):
        for role in ["implementation", "regression", "boundary"]:
            manifest = valid_manifest()
            manifest["files"] = [
                entry for entry in manifest["files"]
                if entry["role"] != role
            ]

            with self.subTest(role=role):
                with self.assertRaises(ContractError):
                    self.load(manifest)

    def test_invalid_suite(self):
        values = [
            ("package", "./..."),
            ("package", "../outside"),
            ("package", "./internal/../outside"),
            ("package", "-run"),
            ("red", []),
            ("red", ["Test.*"]),
            ("red", ["TestValid", "TestValid"]),
            ("controls", ["TestValidatePlanValid"]),
            ("boundary", []),
            ("boundary", ["TestValidatePlanMissing"]),
        ]

        for field, value in values:
            with self.subTest(field=field, value=value):
                manifest = valid_manifest()
                manifest["suites"][0][field] = value

                with self.assertRaises(ContractError):
                    self.load(manifest)

    def test_duplicate_suite(self):
        manifest = valid_manifest()

        manifest["suites"].append(
            copy.deepcopy(manifest["suites"][0])
        )

        with self.assertRaises(ContractError):
            self.load(manifest)

    def test_duplicate_json_key(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "milestone.json"
            path.write_text(
                '{"schemaVersion": 1, "schemaVersion": 2}',
                encoding="utf-8",
            )

            with self.assertRaises(ContractError):
                load_manifest(path)


if __name__ == "__main__":
    unittest.main()
