import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
import uuid


_SCRIPT = Path(__file__).resolve().parents[2] / "scripts/one-at-a-time.py"


class OneAtATimeTest(unittest.TestCase):
    def test_a_second_command_waits_for_the_first(self):
        with tempfile.TemporaryDirectory() as folder:
            log = Path(folder) / "log"
            name = f"test-{uuid.uuid4()}"
            self.addCleanup(Path(f"/tmp/tgc-{name}-{os.getuid()}.lock").unlink)
            command = [sys.executable, str(_SCRIPT), name, "sh", "-c", 'echo start >> "$0"; sleep 0.3; echo end >> "$0"', str(log)]

            processes = [subprocess.Popen(command) for _ in range(3)]
            codes = [process.wait(timeout=60) for process in processes]

            self.assertEqual(codes, [0, 0, 0])
            self.assertEqual(log.read_text(encoding="utf-8").split(), ["start", "end"] * 3)

    def test_the_exit_code_is_that_of_the_command(self):
        name = f"test-{uuid.uuid4()}"
        self.addCleanup(Path(f"/tmp/tgc-{name}-{os.getuid()}.lock").unlink)

        result = subprocess.run([sys.executable, str(_SCRIPT), name, "sh", "-c", "exit 7"], timeout=60)

        self.assertEqual(result.returncode, 7)


if __name__ == "__main__":
    unittest.main()
