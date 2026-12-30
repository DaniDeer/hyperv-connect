"""Thread-safe terminal progress independent of execution and evidence."""

import os
import threading
import time


class ConsoleProgress:
    """Render transient terminal progress or periodic plain messages."""

    FRAMES = ("|", "/", "-", "\\")
    REPORT_INTERVAL = 15
    FRAME_INTERVAL = 0.15

    def __init__(
        self,
        stream,
        label,
        *,
        clock=time.monotonic,
        columns=None,
    ):
        self._stream = stream
        self._clock = clock
        self._columns = columns
        self._interactive = bool(stream.isatty())
        self._lock = threading.RLock()
        self._closed = False
        self._previous_width = 0
        self._frame = 0
        self._label = ""
        self._started = clock()
        self._last_report = 0

        self.set_task(label)

    @property
    def interval(self):
        """Return the recommended progress update interval."""
        return self.FRAME_INTERVAL if self._interactive else 1.0

    def _available_width(self):
        if self._columns is not None:
            return max(0, self._columns - 1)

        try:
            columns = os.get_terminal_size(
                self._stream.fileno()
            ).columns

        except (OSError, ValueError, AttributeError):
            columns = 80

        return max(0, columns - 1)

    def _clear(self):
        if self._interactive and self._previous_width:
            self._stream.write(
                "\r" + " " * self._previous_width + "\r"
            )

            self._previous_width = 0
            self._stream.flush()

    def set_task(self, label):
        """Begin a new task with an independent elapsed time."""
        if (
            not isinstance(label, str)
            or not label.strip()
            or not label.isprintable()
        ):
            raise ValueError("Invalid progress task label")

        with self._lock:
            if self._closed:
                return

            self._clear()
            self._label = label
            self._started = self._clock()
            self._last_report = 0
            self._frame = 0

    def tick(self):
        """Refresh progress without appending terminal lines."""
        with self._lock:
            if self._closed:
                return

            elapsed = max(
                0,
                int(self._clock() - self._started),
            )

            if not self._interactive:
                if elapsed - self._last_report >= self.REPORT_INTERVAL:
                    self._stream.write(
                        f"RUNNING: {self._label} "
                        f"({elapsed}s elapsed)\n"
                    )

                    self._last_report = elapsed
                    self._stream.flush()

                return

            frame = self.FRAMES[self._frame % len(self.FRAMES)]
            self._frame += 1

            text = (
                f"{frame} {self._label} "
                f"({elapsed}s elapsed)"
            )

            text = text[:self._available_width()]

            self._clear()

            self._stream.write("\r" + text)
            self._stream.flush()

            self._previous_width = len(text)

    def message(self, text):
        """Publish a persistent message outside transient progress."""
        with self._lock:
            if self._closed:
                return

            self._clear()
            self._stream.write(text + "\n")
            self._stream.flush()

    def close(self):
        """Clear progress and prevent additional rendering."""
        with self._lock:
            if self._closed:
                return

            self._clear()
            self._closed = True
