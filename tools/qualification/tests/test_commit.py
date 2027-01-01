"""Independent controlled milestone commit regressions."""

import hashlib
import subprocess
import tempfile
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[3]


from tools.qualification.commit import CommitError, commit_qualified


GATES = (
    "infrastructure",
    "formatting",
    "code",
    "tests",
    "security",
    "documentation",
)


class QualificationCommitTests(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)

        self.root = Path(directory.name)

        self.git("init", "--quiet", "--initial-branch=main")

        self.git("config", "user.name", "Qualification")
        self.git("config", "user.email", "qualification@example.invalid")
        self.git("config", "commit.gpgsign", "false")
        self.git("config", "core.hooksPath", "/dev/null")

        self.write("README.md", "Baseline\n")

        profile = (ROOT / "qualification.toml").read_bytes()
        (self.root / "qualification.toml").write_bytes(profile)

        manifest = (ROOT / "tools/quality_gates/tests/fixtures/six-gate-manifest.toml").read_bytes()
        (self.root / "quality-gates.toml").write_bytes(manifest)

        self.git("add", "README.md", "qualification.toml", "quality-gates.toml")
        self.git("commit", "--quiet", "-m", "Initial fixture")

        self.baseline = self.git("rev-parse", "HEAD")

        self.write("README.md", "Qualified modification\n")
        self.write("new.go", "Qualified addition\n")

        self.evidence = self.root / ".git/hvc-qualification/milestone"
        self.evidence.mkdir(parents=True)

        self.relative_evidence = str(
            self.evidence.relative_to(self.root)
        )

        self.message = "feat(qualification): controlled commit"

        (self.evidence / "source-revision.txt").write_text(
            self.baseline + "\n"
        )

        (self.evidence / "profile.sha256").write_text(
            hashlib.sha256(
                b"qualification-profile-v2\0"
                + hashlib.sha256(profile).digest()
                + hashlib.sha256(manifest).digest()
            ).hexdigest() + "\n"
        )

        identities = []

        for name in ("README.md", "new.go"):
            digest = hashlib.sha256(
                (self.root / name).read_bytes()
            ).hexdigest()

            identities.append(f"{digest}  {name}\n")

        (self.evidence / "milestone.sha256").write_text(
            "".join(identities)
        )

        canonical = "".join(
            f"PASS: verify-{gate}.sh (1s)\n"
            for gate in GATES
        )

        canonical += "All 6 quality gates passed in 6s.\n"

        (self.evidence / "canonical.log").write_text(canonical)

    def git(self, *arguments):
        return subprocess.check_output(
            ["git", *arguments],
            cwd=self.root,
            stderr=subprocess.PIPE,
            text=True,
        ).strip()

    def write(self, name, content):
        path = self.root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(content, encoding="utf-8")

    def reject(self):
        before = self.git("status", "--porcelain")

        with self.assertRaises(CommitError):
            commit_qualified(
                self.root,
                self.relative_evidence,
                self.message,
            )

        self.assertEqual(self.git("rev-parse", "HEAD"), self.baseline)

        self.assertEqual(
            self.git("status", "--porcelain"),
            before,
        )

    def test_valid_commit(self):
        try:
            revision = commit_qualified(
                self.root,
                self.relative_evidence,
                self.message,
            )
        except CommitError as error:
            self.fail(f"Valid qualified commit rejected: {error}")

        self.assertNotEqual(revision, self.baseline)
        self.assertEqual(self.git("rev-parse", "HEAD"), revision)
        self.assertEqual(self.git("rev-parse", "HEAD^"), self.baseline)
        self.assertEqual(self.git("log", "-1", "--format=%s"), self.message)
        self.assertEqual(self.git("status", "--porcelain"), "")

        self.assertEqual(
            (self.evidence / "committed-revision.txt").read_text().strip(),
            revision,
        )

        self.assertEqual(
            set(self.git(
                "diff-tree",
                "--no-commit-id",
                "--name-only",
                "-r",
                "HEAD",
            ).splitlines()),
            {"README.md", "new.go"},
        )

    def test_wrong_baseline(self):
        (self.evidence / "source-revision.txt").write_text("0" * 40)
        self.reject()

    def test_changed_qualified_file(self):
        self.write("README.md", "Changed after qualification\n")
        self.reject()

    def test_unauthorized_addition(self):
        self.write("unexpected.go", "Unauthorized\n")
        self.reject()

    def test_preexisting_staged_change(self):
        self.git("add", "README.md")
        self.reject()

    def test_missing_qualification_evidence(self):
        (self.evidence / "canonical.log").unlink()
        self.reject()

    def test_incomplete_qualification(self):
        (self.evidence / "canonical.log").write_text(
            "PASS: verify-infrastructure.sh (1s)\n"
        )
        self.reject()

    def test_duplicate_identity(self):
        path = self.evidence / "milestone.sha256"
        content = path.read_text()

        path.write_text(content + content.splitlines()[0] + "\n")
        self.reject()

    def test_invalid_identity_path(self):
        path = self.evidence / "milestone.sha256"

        with path.open("a") as stream:
            stream.write("a" * 64 + "  ../outside\n")

        self.reject()

    def test_invalid_commit_message(self):
        self.message = "invalid\nmessage"
        self.reject()

    def test_evidence_outside_qualification_directory(self):
        self.relative_evidence = "../outside"
        self.reject()

    def test_just_commit_recipe(self):
        result = subprocess.run(
            [
                "just",
                "--dry-run",
                "qualification-commit",
                self.relative_evidence,
                self.message,
            ],
            cwd=ROOT,
            capture_output=True,
            text=True,
            check=False,
        )

        self.assertEqual(result.returncode, 0)

        self.assertIn(
            "tools.qualification.commit",
            result.stdout + result.stderr,
        )


if __name__ == "__main__":
    unittest.main()
