"""Declarative race package cache configuration."""

import unittest

from test_gate_config import VALID

from tools.qualification_cache.config import (
    CacheProfileError,
    decode_profile,
)


PACKAGE = "example.org/project/internal/package"

RACE = VALID.replace(
    b'id = "infrastructure-shell"',
    b'id = "tests"',
).replace(
    b'"shellcheck", "shfmt"',
    b'"go", "shfmt"',
)

DECLARED = RACE + f'\npackages = ["{PACKAGE}"]\n'.encode()


class RaceConfigTests(unittest.TestCase):

    def test_declared_packages(self):
        declaration = decode_profile(DECLARED).gates[0]
        self.assertEqual(declaration.packages, (PACKAGE,))

    def test_generic_gate_has_no_packages(self):
        self.assertEqual(
            decode_profile(VALID).gates[0].packages,
            (),
        )

    def test_packages_rejected_for_generic_gate(self):
        with self.assertRaises(CacheProfileError):
            decode_profile(
                VALID + f'\npackages = ["{PACKAGE}"]\n'.encode()
            )

    def test_invalid_packages(self):
        for packages in (
            '[]',
            '["../outside"]',
            '["./internal/package"]',
            '["package"]',
            '["example.org/package", "example.org/package"]',
            '["example.org/package;command"]',
            '"example.org/package"',
            '[42]',
        ):
            with self.subTest(packages=packages):
                with self.assertRaises(CacheProfileError):
                    decode_profile(
                        RACE + f"\npackages = {packages}\n".encode()
                    )

    def test_missing_go_runtime_rejected(self):
        with self.assertRaises(CacheProfileError):
            decode_profile(
                DECLARED.replace(b'"go", ', b"")
            )
