from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


_SCRIPT = Path(__file__).resolve().parents[2] / "scripts/ci/changes.py"
_GIT = ["git", "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null"]


class ChangesTest(unittest.TestCase):
    def test_only_docs_that_no_code_names_skip_the_checks(self):
        cases = [
            ("root doc", {"guide.md": "new"}, [], "code=false\n"),
            ("nested docs", {"docs/a/one.md": "new", "docs/é two.md": "new"}, [], "code=false\n"),
            ("issue template", {".github/ISSUE_TEMPLATE/ask.md": "new"}, [], "code=false\n"),
            ("deleted doc", {}, ["docs/plain.md"], "code=false\n"),
            ("doc and code", {"guide.md": "new", "main.go": "new"}, [], "code=true\n"),
            ("doc that a test reads", {"docs/sample.md": "new"}, [], "code=true\n"),
            ("deleted doc that a test reads", {}, ["docs/sample.md"], "code=true\n"),
            ("data file in the docs folder", {"docs/record.jsonl": "new"}, [], "code=true\n"),
            ("doc in a code folder", {"mod/files/help.md": "new"}, [], "code=true\n"),
            ("agent file", {".claude/skills/x/SKILL.md": "new"}, [], "code=true\n"),
            ("code moved to the docs folder", {"docs/main.md": "package main\n"}, ["main.go"], "code=true\n"),
            ("no change", {}, [], "code=true\n"),
        ]
        for name, written, deleted, want in cases:
            with self.subTest(name), tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                (root / "docs").mkdir()
                (root / "main.go").write_text("package main\n", encoding="utf-8")
                (root / "main_test.go").write_text('const sample = "../docs/sample.md"\n', encoding="utf-8")
                (root / "docs/sample.md").write_text("sample\n", encoding="utf-8")
                (root / "docs/plain.md").write_text("plain\n", encoding="utf-8")
                subprocess.run([*_GIT, "init", "-q"], cwd=root, check=True)
                subprocess.run([*_GIT, "add", "-A"], cwd=root, check=True)
                subprocess.run([*_GIT, "commit", "-qm", "base"], cwd=root, check=True)
                for path, text in written.items():
                    (root / path).parent.mkdir(parents=True, exist_ok=True)
                    (root / path).write_text(text, encoding="utf-8")
                for path in deleted:
                    (root / path).unlink()
                subprocess.run([*_GIT, "add", "-A"], cwd=root, check=True)
                subprocess.run([*_GIT, "commit", "-qm", "change", "--allow-empty"], cwd=root, check=True)

                result = subprocess.run(
                    [sys.executable, str(_SCRIPT), "--repo", directory, "--base", "HEAD^1"], capture_output=True, text=True
                )

                self.assertEqual((result.returncode, result.stdout), (0, want), result.stderr)

    def test_an_unknown_base_fails(self):
        with tempfile.TemporaryDirectory() as directory:
            subprocess.run([*_GIT, "init", "-q"], cwd=directory, check=True)

            result = subprocess.run(
                [sys.executable, str(_SCRIPT), "--repo", directory, "--base", "HEAD^1"], capture_output=True, text=True
            )

            self.assertNotEqual(result.returncode, 0)
            self.assertEqual(result.stdout, "")


if __name__ == "__main__":
    unittest.main()
