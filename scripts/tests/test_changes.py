import importlib.util
import json
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import unittest


_ROOT = Path(__file__).resolve().parents[2]
_SCRIPT = _ROOT / "scripts/ci/changes.py"
_SPEC = importlib.util.spec_from_file_location("changes", _SCRIPT)
changes = importlib.util.module_from_spec(_SPEC)
_SPEC.loader.exec_module(changes)
_GIT = ["git", "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null"]
_LINUX = '["ubuntu-latest"]'
_GO_CHECKS = [
    "L1: Static analysis (ubuntu-latest)",
    "L1: Static analysis (macos-latest)",
    "L2: Unit tests (ubuntu-latest)",
    "L2: Unit tests (macos-latest)",
    "L2: E2E tests (ubuntu-latest)",
    "L2: E2E tests (macos-latest)",
    "L2: Add-on check",
]
_GO_REPORTS = [
    {"check": "static", "name": "L1: Static analysis (macos-latest)"},
    {"check": "unit", "name": "L2: Unit tests (macos-latest)"},
    {"check": "e2e", "name": "L2: E2E tests (macos-latest)"},
    {"check": "addon", "name": "L2: Add-on check"},
]
_GO_ON_MACOS = ["static", "unit", "e2e", "addon"]


class ChangesTest(unittest.TestCase):
    def test_a_change_needs_only_the_jobs_that_use_its_files(self):
        cases = [
            ("root doc", {"guide.md": "new"}, [], set()),
            ("front page", {"README.md": "new"}, [], {"setup"}),
            ("nested docs", {"docs/a/one.md": "new", "docs/é two.md": "new"}, [], set()),
            ("issue template", {".github/ISSUE_TEMPLATE/ask.md": "new"}, [], set()),
            ("pull request template", {".github/PULL_REQUEST_TEMPLATE/ask.md": "new"}, [], {"setup"}),
            ("deleted doc", {}, ["docs/plain.md"], set()),
            ("agent guidelines", {"AGENTS.md": "new"}, [], {"kit"}),
            ("skill", {".claude/skills/x/SKILL.md": "new"}, [], {"kit"}),
            ("hook", {".claude/hooks/x.py": "new"}, [], {"kit", "setup"}),
            ("script", {"scripts/release/x.py": "new"}, [], {"kit", "setup"}),
            ("release workflow", {".github/workflows/release.yml": "new"}, [], {"setup"}),
            ("Go code", {"cmd/main.go": "new"}, [], {"go"}),
            ("installer", {"install.sh": "new"}, [], {"go"}),
            ("published plugin doc", {"plugin/README.md": "new"}, [], {"plugin"}),
            ("published plugin skill", {"plugin/skills/setup/SKILL.md": "new"}, [], {"plugin"}),
            ("marketplace file", {".claude-plugin/marketplace.json": "new"}, [], {"plugin"}),
            ("published plugin file that an e2e test reads", {"plugin/shared.md": "new"}, [], {"go", "plugin"}),
            ("deleted published plugin file", {}, ["plugin/old.md"], {"plugin"}),
            ("tests of the published plugin", {"mod/published_test.go": "new"}, [], {"static", "plugin"}),
            ("published plugin with its tests", {"plugin/x.json": "new", "mod/published_test.go": "new"}, [], {"static", "plugin"}),
            ("published plugin and Go code", {"plugin/x.json": "new", "cmd/main.go": "new"}, [], {"go", "plugin"}),
            ("doc that only the tests of the published plugin read", {"docs/install.md": "new"}, [], {"plugin"}),
            ("embedded add-on", {"mod/files/plugin.json": "new"}, [], {"go"}),
            ("other tests of the mod package", {"mod/mod_test.go": "new"}, [], {"go"}),
            ("doc in a code folder", {"mod/files/help.md": "new"}, [], {"go"}),
            ("doc that a Go test reads", {"docs/sample.md": "new"}, [], {"go"}),
            ("deleted doc that a Go test reads", {}, ["docs/sample.md"], {"go"}),
            ("skill that a Go test reads", {".claude/skills/read/SKILL.md": "new"}, [], {"go", "kit"}),
            ("doc that a script reads", {"docs/notes.md": "new"}, [], {"kit", "setup"}),
            ("doc and script", {"guide.md": "new", "scripts/x.py": "new"}, [], {"kit", "setup"}),
            ("Go code moved to the docs", {"docs/main.md": "package main\n"}, ["cmd/main.go"], {"go"}),
            ("CI workflow", {".github/workflows/ci.yml": "new"}, [], {"go", "kit", "setup"}),
            ("CI script", {"scripts/ci/x.py": "new"}, [], {"go", "kit", "setup"}),
            ("data file in the docs folder", {"docs/record.jsonl": "new"}, [], {"go", "kit", "setup"}),
            ("unknown file", {"Makefile": "new"}, [], {"go", "kit", "setup"}),
            ("no change", {}, [], {"go", "kit", "setup"}),
        ]
        for name, written, deleted, want in cases:
            with self.subTest(name), tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                for folder in ("docs", "cmd", "scripts", "mod", "plugin", "e2e"):
                    (root / folder).mkdir()
                (root / "cmd/main.go").write_text("package main\n", encoding="utf-8")
                (root / "cmd/main_test.go").write_text(
                    'const sample = "../docs/sample.md"\nconst skill = "../.claude/skills/read/SKILL.md"\n', encoding="utf-8"
                )
                (root / "scripts/read.py").write_text('NOTES = "docs/notes.md"\n', encoding="utf-8")
                (root / "mod/mod.go").write_text('const market = ".claude-plugin/marketplace.json"\n', encoding="utf-8")
                (root / "mod/published_test.go").write_text(
                    'const market = "../.claude-plugin/marketplace.json"\nconst install = "../docs/install.md"\n', encoding="utf-8"
                )
                (root / "e2e/shared_test.go").write_text('const shared = "../plugin/shared.md"\n', encoding="utf-8")
                (root / "plugin/old.md").write_text("old\n", encoding="utf-8")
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

                self.assertEqual(result.returncode, 0, result.stderr)
                outputs = dict(line.split("=", 1) for line in result.stdout.splitlines())
                go_stand_ins = [
                    check
                    for check in _GO_CHECKS
                    if not (check == "L2: Add-on check" and "plugin" in want)
                    and not (check == "L1: Static analysis (ubuntu-latest)" and "static" in want)
                ]
                addon = ["L2: Add-on check"] if "plugin" in want and "go" not in want else []
                self.assertEqual(outputs["static"], _LINUX if want & {"go", "static"} else "[]", result.stderr)
                self.assertEqual(json.loads(outputs["addon"]), addon, result.stderr)
                self.assertEqual(outputs["unit"], _LINUX if "go" in want else "[]", result.stderr)
                self.assertEqual(outputs["e2e"], _LINUX if "go" in want else "[]", result.stderr)
                self.assertEqual(json.loads(outputs["stand_ins"]), [] if "go" in want else go_stand_ins, result.stderr)
                self.assertEqual(json.loads(outputs["reports"]), _GO_REPORTS if "go" in want else [], result.stderr)
                self.assertEqual(
                    json.loads(outputs["macos"]),
                    (_GO_ON_MACOS if "go" in want else []) + (["setup"] if "setup" in want else []),
                    result.stderr,
                )
                self.assertEqual(outputs["setup"], "true" if "setup" in want else "false", result.stderr)
                self.assertEqual(outputs["kit"], "true" if "kit" in want else "false", result.stderr)

    def test_a_later_push_reuses_a_pass_only_while_the_files_of_the_check_stay_the_same(self):
        cases = [
            ("no file", {}, [], True, True),
            ("root doc", {"guide.md": "new"}, [], True, True),
            ("doc in the docs folder", {"docs/plain.md": "new"}, [], True, True),
            ("Go code", {"cmd/main.go": "package other\n"}, [], False, True),
            ("deleted Go file", {}, ["cmd/extra.go"], False, True),
            ("doc that a Go test reads", {"docs/sample.md": "new"}, [], False, True),
            ("script", {"scripts/read.py": "new"}, [], True, False),
            ("doc that a script reads", {"docs/notes.md": "new"}, [], True, False),
            ("CI workflow", {".github/workflows/ci.yml": "new"}, [], False, False),
            ("unknown file", {"Makefile": "new"}, [], False, False),
        ]
        for name, written, deleted, go_reused, kit_reused in cases:
            with self.subTest(name), tempfile.TemporaryDirectory() as directory:
                root = Path(directory) / "repo"
                for folder in ("docs", "cmd", "scripts"):
                    (root / folder).mkdir(parents=True)
                (root / "docs/sample.md").write_text("sample\n", encoding="utf-8")
                (root / "docs/plain.md").write_text("plain\n", encoding="utf-8")
                (root / "docs/notes.md").write_text("notes\n", encoding="utf-8")
                subprocess.run([*_GIT, "init", "-q"], cwd=root, check=True)
                subprocess.run([*_GIT, "add", "-A"], cwd=root, check=True)
                subprocess.run([*_GIT, "commit", "-qm", "base"], cwd=root, check=True)
                subprocess.run([*_GIT, "tag", "base"], cwd=root, check=True)
                (root / "cmd/main.go").write_text("package main\n", encoding="utf-8")
                (root / "cmd/extra.go").write_text("package main\n", encoding="utf-8")
                (root / "cmd/main_test.go").write_text('const sample = "../docs/sample.md"\n', encoding="utf-8")
                (root / "scripts/read.py").write_text('NOTES = "docs/notes.md"\n', encoding="utf-8")
                subprocess.run([*_GIT, "add", "-A"], cwd=root, check=True)
                subprocess.run([*_GIT, "commit", "-qm", "first push"], cwd=root, check=True)
                command = [sys.executable, str(_SCRIPT), "--repo", str(root), "--base", "base"]
                first = subprocess.run(command, check=True, capture_output=True, text=True).stdout
                keys = dict(line.split("=", 1) for line in first.splitlines())
                passed = Path(directory) / "passed.txt"
                passed.write_text(
                    f"passed-static-ubuntu-latest-{keys['static_key']}\n"
                    f"passed-static-macos-latest-{keys['static_key']}\n"
                    f"passed-unit-ubuntu-latest-{keys['go_key']}\n"
                    f"passed-unit-macos-latest-{keys['go_key']}\n"
                    f"passed-e2e-ubuntu-latest-{keys['go_key']}\n"
                    f"passed-e2e-macos-latest-{keys['go_key']}\n"
                    f"passed-addon-{keys['addon_key']}\n"
                    f"passed-kit-{keys['kit_key']}\n",
                    encoding="utf-8",
                )
                for path, text in written.items():
                    (root / path).parent.mkdir(parents=True, exist_ok=True)
                    (root / path).write_text(text, encoding="utf-8")
                for path in deleted:
                    (root / path).unlink()
                subprocess.run([*_GIT, "add", "-A"], cwd=root, check=True)
                subprocess.run([*_GIT, "commit", "-qm", "later push", "--allow-empty"], cwd=root, check=True)

                result = subprocess.run([*command, "--passed", str(passed)], capture_output=True, text=True)

                self.assertEqual(result.returncode, 0, result.stderr)
                outputs = dict(line.split("=", 1) for line in result.stdout.splitlines())
                self.assertEqual(outputs["static"], "[]" if go_reused else _LINUX)
                self.assertEqual(outputs["unit"], "[]" if go_reused else _LINUX)
                self.assertEqual(outputs["e2e"], "[]" if go_reused else _LINUX)
                self.assertEqual(json.loads(outputs["stand_ins"]), _GO_CHECKS if go_reused else [])
                self.assertEqual(json.loads(outputs["reports"]), [] if go_reused else _GO_REPORTS)
                self.assertEqual(
                    json.loads(outputs["macos"]), ([] if go_reused else _GO_ON_MACOS) + ([] if kit_reused else ["setup"])
                )
                self.assertEqual(outputs["setup"], "false" if kit_reused else "true")
                self.assertEqual(outputs["kit"], "false" if kit_reused else "true")

    def test_a_check_that_did_not_pass_runs_again_on_its_system_only(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory) / "repo"
            root.mkdir()
            subprocess.run([*_GIT, "init", "-q"], cwd=root, check=True)
            subprocess.run([*_GIT, "commit", "-qm", "base", "--allow-empty"], cwd=root, check=True)
            (root / "go.mod").write_text("module example\n", encoding="utf-8")
            subprocess.run([*_GIT, "add", "-A"], cwd=root, check=True)
            subprocess.run([*_GIT, "commit", "-qm", "push"], cwd=root, check=True)
            command = [sys.executable, str(_SCRIPT), "--repo", str(root), "--base", "HEAD^1"]
            first = subprocess.run(command, check=True, capture_output=True, text=True).stdout
            keys = dict(line.split("=", 1) for line in first.splitlines())
            passed = Path(directory) / "passed.txt"
            passed.write_text(
                f"passed-static-ubuntu-latest-{keys['static_key']}\n"
                f"passed-unit-ubuntu-latest-{keys['go_key']}\n"
                f"passed-unit-macos-latest-{keys['go_key']}\n",
                encoding="utf-8",
            )

            result = subprocess.run([*command, "--passed", str(passed)], capture_output=True, text=True)

            self.assertEqual(result.returncode, 0, result.stderr)
            outputs = dict(line.split("=", 1) for line in result.stdout.splitlines())
            self.assertEqual(outputs["static"], "[]")
            self.assertEqual(outputs["unit"], "[]")
            self.assertEqual(outputs["e2e"], _LINUX)
            self.assertEqual(json.loads(outputs["macos"]), ["static", "e2e", "addon"])
            self.assertEqual([report["check"] for report in json.loads(outputs["reports"])], ["static", "e2e", "addon"])
            self.assertEqual(
                json.loads(outputs["stand_ins"]),
                ["L1: Static analysis (ubuntu-latest)", "L2: Unit tests (ubuntu-latest)", "L2: Unit tests (macos-latest)"],
            )

    def test_a_later_push_of_the_published_plugin_repeats_only_the_checks_that_use_it(self):
        cases = [
            ("plugin file", "plugin/x.json", "[]", ["addon"], _GO_CHECKS[:-1]),
            ("tests of the plugin", "mod/published_test.go", _LINUX, ["static", "addon"], _GO_CHECKS[2:-1]),
        ]
        for name, path, static, macos, stand_ins in cases:
            with self.subTest(name), tempfile.TemporaryDirectory() as directory:
                root = Path(directory) / "repo"
                (root / Path(path).parent).mkdir(parents=True)
                subprocess.run([*_GIT, "init", "-q"], cwd=root, check=True)
                subprocess.run([*_GIT, "commit", "-qm", "base", "--allow-empty"], cwd=root, check=True)
                subprocess.run([*_GIT, "tag", "base"], cwd=root, check=True)
                (root / "go.mod").write_text("module example\n", encoding="utf-8")
                (root / path).write_text("old\n", encoding="utf-8")
                subprocess.run([*_GIT, "add", "-A"], cwd=root, check=True)
                subprocess.run([*_GIT, "commit", "-qm", "first push"], cwd=root, check=True)
                command = [sys.executable, str(_SCRIPT), "--repo", str(root), "--base", "base"]
                first = subprocess.run(command, check=True, capture_output=True, text=True).stdout
                keys = dict(line.split("=", 1) for line in first.splitlines())
                passed = Path(directory) / "passed.txt"
                passed.write_text(
                    f"passed-static-ubuntu-latest-{keys['static_key']}\n"
                    f"passed-static-macos-latest-{keys['static_key']}\n"
                    f"passed-unit-ubuntu-latest-{keys['go_key']}\n"
                    f"passed-unit-macos-latest-{keys['go_key']}\n"
                    f"passed-e2e-ubuntu-latest-{keys['go_key']}\n"
                    f"passed-e2e-macos-latest-{keys['go_key']}\n"
                    f"passed-addon-{keys['addon_key']}\n",
                    encoding="utf-8",
                )
                (root / path).write_text("new\n", encoding="utf-8")
                subprocess.run([*_GIT, "commit", "-qam", "later push"], cwd=root, check=True)

                result = subprocess.run([*command, "--passed", str(passed)], capture_output=True, text=True)

                self.assertEqual(result.returncode, 0, result.stderr)
                outputs = dict(line.split("=", 1) for line in result.stdout.splitlines())
                self.assertEqual(outputs["static"], static)
                self.assertEqual(outputs["unit"], "[]")
                self.assertEqual(outputs["e2e"], "[]")
                self.assertEqual(outputs["addon"], "[]")
                self.assertEqual(json.loads(outputs["macos"]), macos)
                self.assertEqual(json.loads(outputs["stand_ins"]), stand_ins)

    def test_a_pass_of_the_kit_check_alone_does_not_cover_the_setup_tests(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory) / "repo"
            (root / "scripts").mkdir(parents=True)
            subprocess.run([*_GIT, "init", "-q"], cwd=root, check=True)
            subprocess.run([*_GIT, "commit", "-qm", "base", "--allow-empty"], cwd=root, check=True)
            (root / "scripts/x.py").write_text("x = 1\n", encoding="utf-8")
            subprocess.run([*_GIT, "add", "-A"], cwd=root, check=True)
            subprocess.run([*_GIT, "commit", "-qm", "script"], cwd=root, check=True)
            (root / "AGENTS.md").write_text("guide\n", encoding="utf-8")
            subprocess.run([*_GIT, "add", "-A"], cwd=root, check=True)
            subprocess.run([*_GIT, "commit", "-qm", "guidelines"], cwd=root, check=True)
            command = [sys.executable, str(_SCRIPT), "--repo", str(root), "--base"]
            first = subprocess.run([*command, "HEAD^1"], check=True, capture_output=True, text=True).stdout
            kit_only = dict(line.split("=", 1) for line in first.splitlines())
            passed = Path(directory) / "passed.txt"
            passed.write_text(f"passed-kit-{kit_only['kit_key']}\n", encoding="utf-8")

            result = subprocess.run([*command, "HEAD~2", "--passed", str(passed)], capture_output=True, text=True)

            self.assertEqual(kit_only["setup"], "false")
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertIn("setup=true", result.stdout.splitlines())

    def test_each_file_that_a_setup_test_reads_needs_the_setup_tests(self):
        read = set()
        for path in (_ROOT / "scripts/tests").glob("test_*.py"):
            read.update(re.findall(r'(?:_ROOT|parents\[2\]) / "([^"]+)"', path.read_text(encoding="utf-8")))
        listed = subprocess.run(["git", "ls-files", "-z", "--", *read], cwd=_ROOT, check=True, capture_output=True, text=True)
        names = [name for name in listed.stdout.split("\0") if name]

        self.assertTrue(names)
        for name in names:
            with self.subTest(name):
                self.assertIn("setup", changes.jobs_by_place(name))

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
