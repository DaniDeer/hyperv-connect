"""Independent console progress rendering contracts."""

import importlib
import importlib.util
import io
import unittest


class Terminal(io.StringIO):

    def __init__(self, interactive):
        super().__init__()
        self.interactive = interactive

    def isatty(self):
        return self.interactive


class ConsoleProgressTests(unittest.TestCase):

    def setUp(self):
        self.now = 0

    def progress(self, interactive=True, columns=100):
        name = "tools.development_support.progress"

        self.assertIsNotNone(importlib.util.find_spec(name))

        module = importlib.import_module(name)

        stream = Terminal(interactive)

        progress = module.ConsoleProgress(
            stream,
            "verify-tests.sh",
            clock=lambda: self.now,
            columns=columns,
        )

        return progress, stream

    def test_terminal_animation_reuses_line(self):
        progress, stream = self.progress()

        for elapsed in range(4):
            self.now = elapsed
            progress.tick()

        output = stream.getvalue()

        self.assertNotIn("\n", output)

        for frame, elapsed in zip(
            ("|", "/", "-", "\\"),
            range(4),
        ):
            self.assertIn(
                f"\r{frame} verify-tests.sh ({elapsed}s elapsed)",
                output,
            )

    def test_nonterminal_periodic_output(self):
        progress, stream = self.progress(interactive=False)

        for elapsed in (0, 5, 10, 14):
            self.now = elapsed
            progress.tick()

        self.assertEqual(stream.getvalue(), "")

        for elapsed in (15, 16, 20, 29, 30):
            self.now = elapsed
            progress.tick()

        self.assertEqual(
            stream.getvalue(),
            "RUNNING: verify-tests.sh (15s elapsed)\n"
            "RUNNING: verify-tests.sh (30s elapsed)\n",
        )

    def test_persistent_message(self):
        progress, stream = self.progress()

        progress.tick()

        progress.message("PASS: verify-tests.sh (3s)")

        self.assertTrue(
            stream.getvalue().endswith(
                "PASS: verify-tests.sh (3s)\n"
            )
        )

    def test_task_restart_resets_elapsed(self):
        progress, stream = self.progress()

        self.now = 20
        progress.tick()

        progress.set_task("verify-security.sh")

        self.now = 23
        progress.tick()

        self.assertIn(
            "verify-security.sh (3s elapsed)",
            stream.getvalue(),
        )

    def test_close_clears_and_stops_animation(self):
        progress, stream = self.progress()

        progress.tick()
        progress.close()

        closed_output = stream.getvalue()

        self.assertTrue(closed_output.endswith("\r"))

        self.now = 30

        progress.tick()
        progress.close()

        self.assertEqual(
            stream.getvalue(),
            closed_output,
        )

    def test_terminal_width_boundary(self):
        progress, stream = self.progress(columns=20)

        progress.set_task("x" * 100)
        progress.tick()

        for line in stream.getvalue().split("\r"):
            self.assertLessEqual(len(line), 19)


if __name__ == "__main__":
    unittest.main()
