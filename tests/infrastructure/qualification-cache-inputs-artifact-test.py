"""Retained local research and artifact cache input regressions."""

import runpy
import unittest
from pathlib import Path


NAMESPACE = runpy.run_path(
    str(
        Path(__file__).with_name(
            "qualification-cache-inputs-test.py"
        )
    )
)


class RetainedArtifactInputTests(unittest.TestCase):

    def setUp(self):
        fixture_class = NAMESPACE[
            "QualificationCacheInputsTests"
        ]

        self.fixture = fixture_class("test_valid_fingerprint")
        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.root = self.fixture.root
        self.write = self.fixture.write

        with (self.root / ".gitignore").open("a") as stream:
            stream.write("/experiments/controlled-connectivity/\n")

    def test_retained_research_inputs(self):
        original = self.fixture.key()

        path = "experiments/controlled-connectivity/sample.go"

        self.write(path, "package sample\n")

        added = self.fixture.key()

        self.assertNotEqual(original, added)

        self.write(path, "package sample\nconst Version = 2\n")

        self.assertNotEqual(added, self.fixture.key())

    def test_retained_diagnostic_artifact(self):
        original = self.fixture.key()

        path = "dist/hyperv-connect-host-diag-1234567.exe"

        self.write(path, "diagnostic artifact")

        added = self.fixture.key()

        self.assertNotEqual(original, added)

        self.write(path, "different diagnostic artifact")

        self.assertNotEqual(added, self.fixture.key())

    def test_unsafe_research_symlink(self):
        path = (
            self.root
            / "experiments/controlled-connectivity/external"
        )

        path.parent.mkdir(parents=True)
        path.symlink_to(self.root / "go.mod")

        self.assertIsNone(self.fixture.observe())

    def test_unknown_ignored_input_remains_ineligible(self):
        self.write("local-input.txt", "unknown")

        self.assertIsNone(self.fixture.observe())


if __name__ == "__main__":
    unittest.main()
