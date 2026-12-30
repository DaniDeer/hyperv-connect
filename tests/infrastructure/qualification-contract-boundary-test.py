"""Boundary regressions for declarative milestone contracts."""

import json
import sys
import tempfile
import unittest
from pathlib import Path


sys.path.insert(
    0,
    str(Path(__file__).resolve().parents[2] / "scripts/qualification"),
)

from contract import ContractError, MAX_MANIFEST_BYTES, load_manifest


def manifest():
    return {
        "schemaVersion": 1,
        "id": "framework-plan",
        "baseline": "a" * 40,
        "commitMessage": "feat(acceptance): validate plans",
        "repetitions": 50,
        "files": [
            {
                "path": "internal/framework/plan.go",
                "operation": "add",
                "role": "implementation",
            },
            {
                "path": "internal/framework/plan_test.go",
                "operation": "add",
                "role": "regression",
            },
            {
                "path": "internal/framework/plan_boundary_test.go",
                "operation": "add",
                "role": "boundary",
            },
        ],
        "suites": [
            {
                "package": "./internal/framework",
                "red": ["TestPlanValid"],
                "controls": ["TestPlanInvalid"],
                "boundary": ["TestPlanBoundary"],
            }
        ],
    }


class MilestoneContractBoundaryTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.path = Path(directory.name) / "milestone.json"

    def read(self, value):
        self.path.write_text(json.dumps(value), encoding="utf-8")
        return load_manifest(self.path)

    def reject(self, value):
        with self.assertRaises(ContractError):
            self.read(value)

    def reject_bytes(self, payload):
        self.path.write_bytes(payload)

        with self.assertRaises(ContractError):
            load_manifest(self.path)

    def test_exact_repetition_boundaries(self):
        for count in (1, 100):
            with self.subTest(count=count):
                value = manifest()
                value["repetitions"] = count
                self.assertEqual(self.read(value), value)

    def test_optional_controls_and_documentation(self):
        value = manifest()
        value["suites"][0]["controls"] = []
        value["files"].append({
            "path": "docs/architecture.md",
            "operation": "modify",
            "role": "documentation",
        })

        self.assertEqual(self.read(value), value)

    def test_exact_manifest_size(self):
        value = manifest()
        payload = json.dumps(value).encode("utf-8")
        payload += b" " * (MAX_MANIFEST_BYTES - len(payload))

        self.path.write_bytes(payload)
        self.assertEqual(load_manifest(self.path), value)

        self.reject_bytes(payload + b" ")

    def test_duplicate_valid_json_key(self):
        payload = json.dumps(manifest()).replace(
            '"schemaVersion": 1',
            '"schemaVersion": 1, "schemaVersion": 1',
            1,
        )

        self.reject_bytes(payload.encode("utf-8"))

    def test_invalid_encodings_and_json(self):
        for payload in (
            b"",
            b"\xff",
            b"{",
            b"null",
            b"[]",
            b"true",
            b"NaN",
            b"Infinity",
            b"-Infinity",
        ):
            with self.subTest(payload=payload):
                self.reject_bytes(payload)

    def test_oversized_integer(self):
        payload = json.dumps(manifest()).replace(
            '"repetitions": 50',
            '"repetitions": ' + "9" * 5000,
            1,
        )

        self.reject_bytes(payload.encode("utf-8"))

    def test_unavailable_manifest(self):
        with self.assertRaises(ContractError):
            load_manifest(self.path)

    def test_unknown_nested_fields(self):
        value = manifest()
        value["files"][0]["command"] = "unexpected"
        self.reject(value)

        value = manifest()
        value["suites"][0]["arguments"] = ["-run", ".*"]
        self.reject(value)

    def test_noncanonical_path_aliases(self):
        for path in (
            ".git/config",
            ".GIT/config",
            "internal/.git/config",
            "internal/./plan.go",
            "internal//plan.go",
            "internal/-plan.go",
        ):
            with self.subTest(path=path):
                value = manifest()
                value["files"][0]["path"] = path
                self.reject(value)

    def test_case_alias_collision(self):
        value = manifest()

        value["files"].append({
            "path": "internal/framework/PLAN.go",
            "operation": "add",
            "role": "implementation",
        })

        self.reject(value)

    def test_unowned_test_file(self):
        value = manifest()

        value["files"].append({
            "path": "internal/foreign/foreign_test.go",
            "operation": "add",
            "role": "regression",
        })

        self.reject(value)

    def test_invalid_test_file(self):
        value = manifest()
        value["files"][1]["path"] = "internal/framework/plan.txt"

        self.reject(value)

    def test_recursive_package_selection(self):
        value = manifest()
        value["suites"][0]["package"] = "./internal/.../framework"

        self.reject(value)

    def test_invalid_container_types(self):
        for key in ("operation", "role"):
            with self.subTest(key=key):
                value = manifest()
                value["files"][0][key] = []
                self.reject(value)

        value = manifest()
        value["suites"][0]["red"] = [{}]
        self.reject(value)

    def test_commit_message_control_characters(self):
        for character in ("\x00", "\x1b", "\r", "\u202e"):
            with self.subTest(character=repr(character)):
                value = manifest()
                value["commitMessage"] += character
                self.reject(value)


if __name__ == "__main__":
    unittest.main()
