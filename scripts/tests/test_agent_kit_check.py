import importlib.util
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest


_ROOT = Path(__file__).resolve().parents[2]
_SPEC = importlib.util.spec_from_file_location("check", _ROOT / ".agent-kit/check.py")
check = importlib.util.module_from_spec(_SPEC)
_SPEC.loader.exec_module(check)

_AGENTS = "# Project\n\n<!-- agent-kit:begin -->\n## Kit rules\n<!-- agent-kit:end -->\n\n## Project rules\n"
_SETTINGS = {"permissions": {"allow": ["Workflow(feature-build)"]}, "worktree": {"baseRef": "head"}}


def _write(root, name, text):
    path = Path(root) / name
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(text, encoding="utf-8")
    return path


def _template(root):
    _write(root, ".claude/agents/coder.md", "coder\n")
    _write(root, "scripts/feature-factory/gates.py", "gates\n")
    _write(root, ".agent-kit/config.json", "{}\n")
    _write(root, ".agent-kit/demo.md", "demo\n")
    _write(root, ".claude/skills/code-conventions/SKILL.md", "conventions\n")
    _write(root, "{{_copier_conf.answers_file}}.jinja", "answers\n")
    _write(root, "scripts/feature-factory/__pycache__/gates.pyc", "cache")
    _write(root, "AGENTS.md", _AGENTS)
    os.symlink("AGENTS.md", Path(root) / "CLAUDE.md")
    _write(root, ".claude/settings.json", json.dumps(_SETTINGS))
    _write(root, ".gitignore", "# kit\nbuild/\n.demos/\n")


class DriftTest(unittest.TestCase):
    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self._tmp.cleanup)
        self.template = Path(self._tmp.name) / "template"
        _template(self.template)
        self.project = Path(self._tmp.name) / "project"
        shutil.copytree(self.template, self.project, symlinks=True)
        _write(self.project, "AGENTS.md", _AGENTS.replace("## Project rules\n", "## Project rules\n- Use the project rule.\n"))
        _write(self.project, ".claude/settings.json", json.dumps({
            "permissions": {"allow": ["Bash(make:*)", "Workflow(feature-build)"]}, "worktree": {"baseRef": "head"}, "model": "opus",
        }))
        _write(self.project, ".gitignore", "node_modules/\nbuild/\n.demos/\n")
        _write(self.project, ".agent-kit/config.json", '{"gates": []}\n')
        self.manifest = check.manifest(self.template)

    def test_manifest_lists_only_kit_owned_files(self):
        self.assertEqual([".claude/agents/coder.md", "CLAUDE.md", "scripts/feature-factory/gates.py"], sorted(self.manifest["files"]))

    def test_project_parts_are_no_drift(self):
        self.assertEqual([], check.drift(self.project, self.manifest))

    def test_edited_and_missing_kit_files_are_drift(self):
        _write(self.project, ".claude/agents/coder.md", "coder, edited\n")
        (self.project / "scripts/feature-factory/gates.py").unlink()

        self.assertEqual(
            [".claude/agents/coder.md differs from the kit", "scripts/feature-factory/gates.py is missing"],
            check.drift(self.project, self.manifest),
        )

    def test_changed_symlink_is_drift(self):
        (self.project / "CLAUDE.md").unlink()
        _write(self.project, "CLAUDE.md", _AGENTS)

        self.assertEqual(["CLAUDE.md differs from the kit"], check.drift(self.project, self.manifest))

    def test_edited_kit_block_is_drift(self):
        _write(self.project, "AGENTS.md", _AGENTS.replace("## Kit rules", "## Kit rules, edited"))

        self.assertEqual(["the kit block of AGENTS.md differs from the kit"], check.drift(self.project, self.manifest))

    def test_removed_kit_settings_and_ignore_lines_are_drift(self):
        _write(self.project, ".claude/settings.json", json.dumps({"permissions": {"allow": ["Bash(make:*)"]}, "worktree": {"baseRef": "head"}}))
        _write(self.project, ".gitignore", "build/\n")

        self.assertEqual(
            [".claude/settings.json lacks the kit value of permissions", ".gitignore lacks the kit line .demos/"],
            check.drift(self.project, self.manifest),
        )

    def test_cli_writes_the_manifest_and_reports_drift(self):
        subprocess.run(["python3", str(_ROOT / ".agent-kit/check.py"), "--write-manifest", str(self.template)], check=True)
        shutil.copy(self.template / ".agent-kit/manifest.json", self.project / ".agent-kit/manifest.json")
        clean = subprocess.run(["python3", str(_ROOT / ".agent-kit/check.py"), "--root", str(self.project)], capture_output=True, text=True)
        _write(self.project, ".claude/agents/coder.md", "coder, edited\n")
        drifted = subprocess.run(["python3", str(_ROOT / ".agent-kit/check.py"), "--root", str(self.project)], capture_output=True, text=True)

        self.assertEqual((0, ""), (clean.returncode, clean.stdout))
        self.assertEqual((1, ".claude/agents/coder.md differs from the kit\n"), (drifted.returncode, drifted.stdout))

    def test_missing_manifest_fails(self):
        completed = subprocess.run(["python3", str(_ROOT / ".agent-kit/check.py"), "--root", str(self.project)], capture_output=True, text=True)

        self.assertEqual((1, ".agent-kit/manifest.json is missing\n"), (completed.returncode, completed.stdout))


_SCAN = """#!/bin/sh
[ "$1" = --staged ] || exit 2
if git diff --cached | grep -q SECRET; then echo "secret staged in app.txt (generic)"; fi
"""

_CHECK = """#!/bin/sh
echo "lint output"
[ -f lint-fails ] && exit 4
exit 0
"""


class HookTest(unittest.TestCase):
    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self._tmp.cleanup)
        self.root = Path(self._tmp.name).resolve() / "project"
        self.root.mkdir()
        shutil.copytree(_ROOT / ".agent-kit/hooks", self.root / ".agent-kit/hooks")
        shutil.copy(_ROOT / ".agent-kit/check.py", self.root / ".agent-kit/check.py")
        _write(self.root, "tools/scan", _SCAN).chmod(0o755)
        _write(self.root, "tools/check", _CHECK).chmod(0o755)
        _write(self.root, ".agent-kit/config.json", json.dumps({
            "integrity": {"secretScan": ["tools/scan"], "keyFile": "\\.p12$"},
            "preCommit": [["tools/check"]],
        }))
        subprocess.run(["python3", str(self.root / ".agent-kit/check.py"), "--write-manifest", str(self.root)], check=True)
        subprocess.run(["git", "-C", str(self.root), "init", "-q", "-b", "main"], check=True)

    def _hook(self, *staged):
        for name, text in staged:
            _write(self.root, name, text)
            subprocess.run(["git", "-C", str(self.root), "add", name], check=True)
        return subprocess.run([str(self.root / ".agent-kit/hooks/pre-commit")], cwd=self.root, capture_output=True, text=True)

    def test_clean_commit_passes_after_the_project_checks(self):
        completed = self._hook(("app.txt", "hello\n"))

        self.assertEqual(0, completed.returncode, completed.stdout)
        self.assertIn("Running tools/check...", completed.stdout)

    def test_staged_key_file_blocks(self):
        completed = self._hook(("release.p12", "key"))

        self.assertEqual((1, "key files staged:\nrelease.p12\n"), (completed.returncode, completed.stdout))

    def test_staged_secret_blocks(self):
        completed = self._hook(("app.txt", "SECRET\n"))

        self.assertEqual(1, completed.returncode)
        self.assertIn("secret staged in app.txt (generic)", completed.stdout)

    def test_drift_blocks(self):
        _write(self.root, ".agent-kit/hooks/pre-commit", (self.root / ".agent-kit/hooks/pre-commit").read_text() + "\n").chmod(0o755)

        completed = self._hook(("app.txt", "hello\n"))

        self.assertEqual(1, completed.returncode)
        self.assertIn(".agent-kit/hooks/pre-commit differs from the kit", completed.stdout)

    def test_failed_project_check_blocks_with_its_exit_code(self):
        _write(self.root, "lint-fails", "")

        completed = self._hook(("app.txt", "hello\n"))

        self.assertEqual(4, completed.returncode)
        self.assertIn("lint output", completed.stdout)
        self.assertIn("tools/check failed", completed.stdout)


if __name__ == "__main__":
    unittest.main()
