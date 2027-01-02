"""Independent granular gate cache profile regressions."""

import hashlib
import os
import tempfile
import unittest
from dataclasses import FrozenInstanceError
from pathlib import Path

from tools.qualification_cache.config import (
    CacheProfileError,
    decode_profile,
    load_profile,
)


ROOT = Path(__file__).resolve().parents[3]

VALID = b"""
schema_version = 2
artifact_prefix = "example"
cache_directory = "example-qualification-cache"
coverage_directory = "reports/coverage"
blocked_environment_prefixes = ["EXAMPLE_"]
retained_ignored_roots = []
distribution_roots = []

[[gates]]
id = "infrastructure-shell"
required_paths = ["flake.lock"]
excluded_roots = ["cmd", "internal"]
excluded_suffixes = [".go"]
runtime_tools = ["bash", "git", "python3", "shellcheck", "shfmt"]
"""

EMPTY = VALID.split(b"[[gates]]", 1)[0] + b"gates = []\n"
SCRIPT = "tools/quality_gates/infrastructure/shell/verify.sh"


class GateCacheConfigTests(unittest.TestCase):

    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)

        self.root = Path(temporary.name)
        self.path = self.root / "qualification-cache.toml"

    def decode(self, content=VALID):
        try:
            return decode_profile(content)
        except CacheProfileError as error:
            self.fail(f"Valid gate cache profile rejected: {error}")

    def test_valid_profile(self):
        config = self.decode()

        self.assertEqual(config.schema_version, 2)
        self.assertIsInstance(config.gates, tuple)
        self.assertEqual(len(config.gates), 1)

        declaration = config.gates[0]
        scope = declaration.scope_for(SCRIPT, config.identity)

        self.assertEqual(scope.gate_id, "infrastructure-shell")
        self.assertEqual(
            scope.script,
            "tools/quality_gates/infrastructure/shell/verify.sh",
        )
        self.assertEqual(scope.required_paths, ("flake.lock",))
        self.assertEqual(scope.excluded_roots, ("cmd", "internal"))
        self.assertEqual(scope.excluded_suffixes, (".go",))

        self.assertEqual(
            declaration.runtime_tools,
            ("bash", "git", "python3", "shellcheck", "shfmt"),
        )

    def test_exact_profile_identity(self):
        original = self.decode()

        changed_content = VALID + b"\n# Comment\n"
        changed = self.decode(changed_content)

        self.assertEqual(
            original.identity,
            hashlib.sha256(VALID).hexdigest(),
        )
        self.assertEqual(
            changed.identity,
            hashlib.sha256(changed_content).hexdigest(),
        )
        self.assertNotEqual(original.identity, changed.identity)

        self.assertEqual(
            original.gates[0].scope_for(SCRIPT, original.identity).profile_identity,
            original.identity,
        )

    def test_immutable_profile(self):
        config = self.decode()

        with self.assertRaises(FrozenInstanceError):
            config.schema_version = 2

        with self.assertRaises(FrozenInstanceError):
            config.gates[0].runtime_tools = ()

        with self.assertRaises(FrozenInstanceError):
            config.gates[0].excluded_roots = ()

    def test_empty_profile_disables_generic_cache(self):
        self.assertEqual(
            self.decode(EMPTY).gates,
            (),
        )

    def test_file_acquisition(self):
        self.path.write_bytes(VALID)

        try:
            acquired = load_profile(self.root)
        except CacheProfileError as error:
            self.fail(f"Valid profile acquisition rejected: {error}")

        self.assertEqual(acquired, self.decode())

    def test_repository_profile(self):
        try:
            acquired = load_profile(ROOT)
        except CacheProfileError as error:
            self.fail(f"Repository profile rejected: {error}")

        self.assertEqual(
            tuple(gate.gate_id for gate in acquired.gates),
            ("development-regressions", "tests"),
        )

        declaration = acquired.gates[0]

        self.assertEqual(
            declaration.excluded_roots,
            ("cmd", "internal"),
        )
        self.assertEqual(declaration.excluded_suffixes, (".go",))

    def test_invalid_schema_version(self):
        for version in (b"0", b"1", b"true", b'"2"'):
            with self.subTest(version=version):
                with self.assertRaises(CacheProfileError):
                    decode_profile(
                        VALID.replace(
                            b"schema_version = 2",
                            b"schema_version = " + version,
                        ),
                    )

    def test_duplicate_gate_identity(self):
        duplicate = VALID.split(b"[[gates]]", 1)[1]

        with self.assertRaises(CacheProfileError):
            decode_profile(
                VALID + b"\n[[gates]]" + duplicate,
            )

    def test_missing_and_unknown_fields(self):
        candidates = (
            VALID.replace(
                b'required_paths = ["flake.lock"]\n',
                b"",
            ),
            VALID + b"\nunknown = true\n",
            b"unknown = true\n" + VALID,
        )

        for content in candidates:
            with self.subTest(content=content):
                with self.assertRaises(CacheProfileError):
                    decode_profile(content)

    def test_invalid_runtime_tools(self):
        original = (
            b'["bash", "git", "python3", "shellcheck", "shfmt"]'
        )

        for tools in (
            b"[]",
            b'["bash", "git"]',
            b'["bash", "git", "python3", "bash"]',
            b'["bash", "git", "python3", "../shellcheck"]',
            b'["bash", "git", "python3", "tool argument"]',
        ):
            with self.subTest(tools=tools):
                with self.assertRaises(CacheProfileError):
                    decode_profile(
                        VALID.replace(original, tools),
                    )

    def test_invalid_scope(self):
        candidates = (
            VALID.replace(
                b'["cmd", "internal"]',
                b'["../outside"]',
            ),
            VALID.replace(b'[".go"]', b'["*"]'),
            VALID.replace(b'[".go"]', b"[]"),
            VALID.replace(
                b'["cmd", "internal"]',
                b"[]",
            ),
            VALID.replace(
                b'["flake.lock"]',
                b'[".git/config"]',
            ),
        )

        for content in candidates:
            with self.subTest(content=content):
                with self.assertRaises(CacheProfileError):
                    decode_profile(content)

    def test_invalid_source(self):
        for content in (
            None,
            "",
            b"",
            b"\xff",
            b"schema_version =",
            VALID + b"\n" + b"x" * 65536,
        ):
            with self.subTest(content=type(content).__name__):
                with self.assertRaises(CacheProfileError):
                    decode_profile(content)

    def test_missing_profile_rejected(self):
        with self.assertRaises(CacheProfileError):
            load_profile(self.root)

    def test_unsafe_profile_files_rejected(self):
        target = self.root / "target.toml"
        target.write_bytes(VALID)

        self.path.symlink_to(target)

        with self.assertRaises(CacheProfileError):
            load_profile(self.root)

        self.path.unlink()
        os.link(target, self.path)

        with self.assertRaises(CacheProfileError):
            load_profile(self.root)

        self.path.unlink()
        self.path.mkdir()

        with self.assertRaises(CacheProfileError):
            load_profile(self.root)


if __name__ == "__main__":
    unittest.main()
