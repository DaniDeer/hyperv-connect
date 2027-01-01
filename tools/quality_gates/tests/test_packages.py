"""Independent quality gate package ownership and delegation regressions."""

import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[3]

PACKAGES = (
    (
        "scripts/verify-formatting.sh",
        "tools/quality_gates/product/verify-formatting.sh",
    ),
    (
        "scripts/verify-code.sh",
        "tools/quality_gates/product/verify-code.sh",
    ),
    (
        "scripts/verify-tests.sh",
        "tools/quality_gates/product/verify-tests.sh",
    ),
    (
        "scripts/verify-native.sh",
        "tools/quality_gates/product/verify-native.sh",
    ),
    (
        "scripts/verify-go.sh",
        "tools/quality_gates/product/verify-go.sh",
    ),
    (
        "scripts/verify-security.sh",
        "tools/quality_gates/security/verify.sh",
    ),
    (
        "scripts/verify-documentation.sh",
        "tools/quality_gates/documentation/verify.sh",
    ),
)


class QualityGatePackageTests(unittest.TestCase):

    def test_module_ownership(self):
        for _, module in PACKAGES:
            with self.subTest(module=module):
                path = ROOT / module

                self.assertTrue(path.is_file())
                self.assertFalse(path.is_symlink())
                self.assertTrue(path.stat().st_mode & 0o111)

    def test_compatibility_wrapper_delegation(self):
        for original, module in PACKAGES:
            with self.subTest(wrapper=original):
                source = (ROOT / original).read_text()

                self.assertIn(
                    module,
                    source,
                    "Compatibility wrapper does not delegate",
                )

                with tempfile.TemporaryDirectory() as temporary:
                    base = Path(temporary)
                    root = base / "repository"

                    wrapper = root / original
                    wrapper.parent.mkdir(parents=True)

                    shutil.copy2(ROOT / original, wrapper)

                    implementation = root / module
                    implementation.parent.mkdir(parents=True)

                    for status in (0, 23):
                        implementation.write_text(
                            "#!/usr/bin/env bash\n"
                            "printf 'module-executed\\n'\n"
                            "printf 'module-diagnostic\\n' >&2\n"
                            f"exit {status}\n",
                        )

                        implementation.chmod(0o755)

                        result = subprocess.run(
                            ["bash", str(wrapper)],
                            cwd=base,
                            capture_output=True,
                            text=True,
                            timeout=5,
                        )

                        self.assertEqual(
                            result.returncode,
                            status,
                        )

                        self.assertEqual(
                            result.stdout,
                            "module-executed\n",
                        )

                        self.assertEqual(
                            result.stderr,
                            "module-diagnostic\n",
                        )


if __name__ == "__main__":
    unittest.main()
