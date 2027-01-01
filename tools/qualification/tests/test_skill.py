"""Repository qualification skill and manifest template contracts."""

import json
import subprocess
import tempfile
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[3]


from tools.qualification.contract import load_manifest
from tools.qualification.phases import start_qualification
from tools.qualification.repository import RepositoryError, verify_baseline


SKILL = ROOT / ".agents/skills/hvc-qualification"
TEMPLATE = SKILL / "assets/milestone.example.json"


class QualificationSkillTests(unittest.TestCase):

    def template(self):
        self.assertTrue(TEMPLATE.is_file())
        return load_manifest(TEMPLATE)

    def repository(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)

        root = Path(temporary.name)

        def git(*arguments):
            return subprocess.run(
                ["git", "-C", str(root), *arguments],
                capture_output=True,
                check=True,
                text=True,
            ).stdout.strip()

        git("init", "-q")

        (root / "docs").mkdir()
        (root / "docs/architecture.md").write_text(
            "# Architecture\n"
        )

        (root / "qualification.toml").write_bytes(
            (ROOT / "qualification.toml").read_bytes()
        )

        (root / "quality-gates.toml").write_bytes(
            (ROOT / "quality-gates.toml").read_bytes()
        )

        git("add", "--all")

        git(
            "-c", "user.name=Qualification Test",
            "-c", "user.email=qualification@example.test",
            "-c", "commit.gpgsign=false",
            "-c", "core.hooksPath=/dev/null",
            "commit", "-qm", "Initial fixture",
        )

        return root, git("rev-parse", "HEAD")

    def test_skill_metadata(self):
        path = SKILL / "SKILL.md"

        self.assertTrue(path.is_file())

        lines = path.read_text().splitlines()

        self.assertEqual(lines[0], "---")

        end = lines.index("---", 1)
        metadata = lines[1:end]

        self.assertIn("name: hvc-qualification", metadata)

        self.assertTrue(
            any(
                line.startswith("description: ")
                and len(line.split(":", 1)[1].strip()) > 10
                for line in metadata
            )
        )

    def test_template_contract(self):
        manifest = self.template()

        self.assertEqual(manifest["schemaVersion"], 1)
        self.assertEqual(manifest["baseline"], "0" * 40)

        self.assertEqual(
            {entry["role"] for entry in manifest["files"]},
            {
                "implementation",
                "regression",
                "boundary",
                "documentation",
            },
        )

        self.assertTrue(manifest["suites"][0]["controls"])

    def test_unbound_template_rejected_as_baseline(self):
        manifest = self.template()
        root, _ = self.repository()

        with self.assertRaises(RepositoryError):
            verify_baseline(root, manifest)

    def test_bound_template_starts_actual_session(self):
        manifest = self.template()
        root, revision = self.repository()

        manifest["baseline"] = revision

        path = root / ".git/milestone.json"
        path.write_text(json.dumps(manifest))

        evidence = start_qualification(
            root,
            ".git/milestone.json",
        )

        directory = root / evidence

        self.assertTrue(
            evidence.startswith(
                ".git/hvc-qualification/example-milestone."
            )
        )

        self.assertEqual(
            load_manifest(directory / "manifest.json"),
            manifest,
        )


if __name__ == "__main__":
    unittest.main()
