"""Boundary regressions for controlled milestone commits."""

import hashlib
import runpy
import unittest
from pathlib import Path


fixtures = runpy.run_path(
    str(Path(__file__).with_name("qualification-commit-test.py"))
)


class QualificationCommitBoundaryTests(unittest.TestCase):
    def setUp(self):
        self.fixture = fixtures["QualificationCommitTests"](
            "test_valid_commit"
        )

        self.addCleanup(self.fixture.doCleanups)
        self.fixture.setUp()

        self.root = self.fixture.root
        self.evidence = self.fixture.evidence

    def test_summary_without_individual_gates(self):
        (self.evidence / "canonical.log").write_text(
            "All 6 quality gates passed in 10s.\n"
        )

        self.fixture.reject()

    def test_repeated_gate_result(self):
        path = self.evidence / "canonical.log"

        path.write_text(
            "PASS: verify-infrastructure.sh (1s)\n"
            + path.read_text()
        )

        self.fixture.reject()

    def test_symbolic_evidence_file(self):
        path = self.evidence / "milestone.sha256"
        target = self.evidence / "redirected.sha256"

        path.rename(target)
        path.symlink_to(target)

        self.fixture.reject()

    def test_existing_commit_receipt(self):
        (self.evidence / "committed-revision.txt").write_text(
            self.fixture.baseline + "\n"
        )

        self.fixture.reject()

    def test_git_content_normalization(self):
        self.fixture.git("config", "core.autocrlf", "true")

        content = b"Qualified content\r\n"

        (self.root / "new.go").write_bytes(content)

        digest = hashlib.sha256(content).hexdigest()

        path = self.evidence / "milestone.sha256"

        lines = [
            line
            for line in path.read_text().splitlines()
            if not line.endswith("  new.go")
        ]

        lines.append(f"{digest}  new.go")

        path.write_text("\n".join(lines) + "\n")

        self.fixture.reject()

    def test_deleted_qualified_file(self):
        (self.root / "README.md").unlink()
        self.fixture.reject()

    def test_case_aliased_identity_record(self):
        path = self.evidence / "milestone.sha256"

        with path.open("a") as stream:
            stream.write("a" * 64 + "  readme.md\n")

        self.fixture.reject()

    def test_unauthorized_permission_change(self):
        path = self.root / "README.md"
        path.chmod(path.stat().st_mode | 0o100)

        self.fixture.reject()

    def test_oversized_identity_evidence(self):
        (self.evidence / "milestone.sha256").write_text(
            "a" * 200000
        )

        self.fixture.reject()


if __name__ == "__main__":
    unittest.main()
