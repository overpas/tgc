import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


_SCRIPT = Path(__file__).resolve().parents[2] / "scripts/release/embed_app_id.py"


class EmbedAppIdTest(unittest.TestCase):
    def test_scrambles_the_id_as_the_go_decoder_expects(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        env = {**os.environ, "TGC_API_ID": "271828182", "TGC_API_HASH": "c0ffee5a1dbeefcafe0ddba11facade5"}
        command = [sys.executable, str(_SCRIPT), "--repo", "/repo", "--out", directory.name, "--key", "a1b2c3"]

        result = subprocess.run(command, env=env, capture_output=True, text=True)

        source = (Path(directory.name) / "embedded_values.go").read_text(encoding="utf-8")
        self.assertEqual(result.returncode, 0)
        self.assertIn('scrambleKey = "a1b2c3"', source)
        self.assertIn('appIDScrambled = "9385f29980fb908af1"', source)

    def test_points_the_overlay_at_the_values_file_of_the_repo(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        env = {**os.environ, "TGC_API_ID": "271828182", "TGC_API_HASH": "c0ffee5a1dbeefcafe0ddba11facade5"}
        command = [sys.executable, str(_SCRIPT), "--repo", "/repo", "--out", directory.name, "--key", "a1b2c3"]

        result = subprocess.run(command, env=env, capture_output=True, text=True)

        overlay = json.loads((Path(directory.name) / "overlay.json").read_text(encoding="utf-8"))
        self.assertEqual(result.returncode, 0)
        self.assertEqual(
            overlay, {"Replace": {"/repo/cmd/tgc/embedded_values.go": f"{directory.name}/embedded_values.go"}}
        )

    def test_keeps_the_plain_values_out_of_the_output(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        env = {**os.environ, "TGC_API_ID": "271828182", "TGC_API_HASH": "c0ffee5a1dbeefcafe0ddba11facade5"}
        command = [sys.executable, str(_SCRIPT), "--repo", "/repo", "--out", directory.name]

        result = subprocess.run(command, env=env, capture_output=True, text=True)

        source = (Path(directory.name) / "embedded_values.go").read_text(encoding="utf-8")
        self.assertNotIn("271828182", source + result.stdout + result.stderr)
        self.assertNotIn("c0ffee5a1dbeefcafe0ddba11facade5", source + result.stdout + result.stderr)

    def test_fails_when_a_value_is_missing(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        env = {**os.environ, "TGC_API_ID": "271828182", "TGC_API_HASH": ""}
        command = [sys.executable, str(_SCRIPT), "--repo", "/repo", "--out", directory.name]

        result = subprocess.run(command, env=env, capture_output=True, text=True)

        self.assertEqual(result.returncode, 1)
        self.assertIn("::error::", result.stdout)

    def test_fails_when_the_id_is_not_digits(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        env = {**os.environ, "TGC_API_ID": "27x", "TGC_API_HASH": "c0ffee5a1dbeefcafe0ddba11facade5"}
        command = [sys.executable, str(_SCRIPT), "--repo", "/repo", "--out", directory.name]

        result = subprocess.run(command, env=env, capture_output=True, text=True)

        self.assertEqual(result.returncode, 1)
        self.assertIn("digits only", result.stdout)

    def test_fails_when_the_id_has_a_leading_zero(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        env = {**os.environ, "TGC_API_ID": "0123", "TGC_API_HASH": "c0ffee5a1dbeefcafe0ddba11facade5"}
        command = [sys.executable, str(_SCRIPT), "--repo", "/repo", "--out", directory.name]

        result = subprocess.run(command, env=env, capture_output=True, text=True)

        self.assertEqual(result.returncode, 1)
        self.assertIn("::error::", result.stdout)
        self.assertNotIn("0123", result.stdout + result.stderr)

    def test_fails_when_the_hash_is_not_32_lowercase_hex_characters(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        env = {**os.environ, "TGC_API_ID": "271828182", "TGC_API_HASH": "C0FFEE5A1DBEEFCAFE0DDBA11FACADE5 "}
        command = [sys.executable, str(_SCRIPT), "--repo", "/repo", "--out", directory.name]

        result = subprocess.run(command, env=env, capture_output=True, text=True)

        self.assertEqual(result.returncode, 1)
        self.assertIn("::error::", result.stdout)
        self.assertNotIn("C0FFEE5A1DBEEFCAFE0DDBA11FACADE5", result.stdout + result.stderr)

    def test_writes_the_scrambled_hash_to_its_own_file(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        env = {**os.environ, "TGC_API_ID": "271828182", "TGC_API_HASH": "c0ffee5a1dbeefcafe0ddba11facade5"}
        command = [sys.executable, str(_SCRIPT), "--repo", "/repo", "--out", directory.name, "--key", "a1b2c3"]

        result = subprocess.run(command, env=env, capture_output=True, text=True)

        scrambled = (Path(directory.name) / "app_hash_scrambled.txt").read_text(encoding="utf-8")
        source = (Path(directory.name) / "embedded_values.go").read_text(encoding="utf-8")
        self.assertEqual(result.returncode, 0)
        self.assertEqual(len(scrambled), 64)
        self.assertIn(f'appHashScrambled = "{scrambled}"', source)


if __name__ == "__main__":
    unittest.main()
