import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


_SCRIPT = Path(__file__).resolve().parents[2] / "scripts/release/embed_app_id.py"


def _run(app_id, app_hash, key="a1b2c3"):
    directory = tempfile.TemporaryDirectory()
    env = {**os.environ, "TGC_API_ID": app_id, "TGC_API_HASH": app_hash}
    command = [sys.executable, str(_SCRIPT), "--repo", "/repo", "--out", directory.name]
    if key:
        command += ["--key", key]
    result = subprocess.run(command, env=env, capture_output=True, text=True)
    return directory, result


class EmbedAppIdTest(unittest.TestCase):
    def test_scrambles_the_id_as_the_go_decoder_expects(self):
        directory, result = _run("271828182", "abc")
        self.addCleanup(directory.cleanup)

        source = (Path(directory.name) / "embedded_values.go").read_text(encoding="utf-8")

        self.assertEqual(result.returncode, 0)
        self.assertIn('scrambleKey = "a1b2c3"', source)
        self.assertIn('appIDScrambled = "9385f29980fb908af1"', source)

    def test_points_the_overlay_at_the_values_file_of_the_repo(self):
        directory, result = _run("271828182", "abc")
        self.addCleanup(directory.cleanup)

        overlay = json.loads((Path(directory.name) / "overlay.json").read_text(encoding="utf-8"))

        self.assertEqual(result.returncode, 0)
        self.assertEqual(
            overlay, {"Replace": {"/repo/cmd/tgc/embedded_values.go": f"{directory.name}/embedded_values.go"}}
        )

    def test_keeps_the_plain_values_out_of_the_output(self):
        directory, result = _run("271828182", "c0ffee5a1dbeefcafe0ddba11facade5", key=None)
        self.addCleanup(directory.cleanup)

        source = (Path(directory.name) / "embedded_values.go").read_text(encoding="utf-8")

        self.assertNotIn("271828182", source + result.stdout + result.stderr)
        self.assertNotIn("c0ffee5a1dbeefcafe0ddba11facade5", source + result.stdout + result.stderr)

    def test_fails_when_a_value_is_missing(self):
        directory, result = _run("271828182", "")
        self.addCleanup(directory.cleanup)

        self.assertEqual(result.returncode, 1)
        self.assertIn("::error::", result.stdout)

    def test_fails_when_the_id_is_not_digits(self):
        directory, result = _run("27x", "abc")
        self.addCleanup(directory.cleanup)

        self.assertEqual(result.returncode, 1)
        self.assertIn("digits only", result.stdout)


if __name__ == "__main__":
    unittest.main()
