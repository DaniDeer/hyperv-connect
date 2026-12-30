"""Supplementary cache profile acquisition boundaries."""

import os
import runpy
import tempfile
import unittest
from dataclasses import FrozenInstanceError
from pathlib import Path

from tools.qualification_cache.config import (
    CacheProfileError,
    MAX_PROFILE_BYTES,
    load_profile,
)


VALID_PROFILE = runpy.run_path(
    str(Path(__file__).with_name("test_config.py"))
)["VALID_PROFILE"]


class CacheProfileBoundaryTests(unittest.TestCase):

    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)

        self.root = Path(temporary.name)
        self.path = self.root / "qualification-cache.toml"

    def reject(self, content):
        self.path.write_bytes(content)

        with self.assertRaises(CacheProfileError):
            load_profile(self.root)

    def test_oversized_profile(self):
        self.reject(b" " * (MAX_PROFILE_BYTES + 1))

    def test_empty_profile(self):
        self.reject(b"")

    def test_invalid_utf8(self):
        self.reject(b"\xff\xfe")

    def test_invalid_retained_roots(self):
        for value in (
            '["../research"]',
            '[".git"]',
            '["research/*"]',
            '["research", "research"]',
            '["/tmp/research"]',
            '[17]',
        ):
            with self.subTest(value=value):
                self.reject(
                    VALID_PROFILE.replace(
                        '["research/previous"]',
                        value,
                    ).encode()
                )

    def test_invalid_artifact_prefix(self):
        for value in (
            "",
            "../project",
            "project.*",
            "project/package",
        ):
            with self.subTest(value=value):
                self.reject(
                    VALID_PROFILE.replace(
                        "example-project",
                        value,
                    ).encode()
                )

    def test_directory_profile(self):
        self.path.mkdir()

        with self.assertRaises(CacheProfileError):
            load_profile(self.root)

    def test_linked_profile(self):
        target = self.root / "other.toml"
        target.write_text(VALID_PROFILE)

        os.link(target, self.path)

        with self.assertRaises(CacheProfileError):
            load_profile(self.root)

    def test_fifo_profile(self):
        os.mkfifo(self.path)

        with self.assertRaises(CacheProfileError):
            load_profile(self.root)

    def test_immutable_profile(self):
        self.path.write_text(VALID_PROFILE)
        profile = load_profile(self.root)

        with self.assertRaises(FrozenInstanceError):
            profile.artifact_prefix = "changed"


if __name__ == "__main__":
    unittest.main()
