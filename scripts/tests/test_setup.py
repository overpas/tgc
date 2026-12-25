import contextlib
import hashlib
import importlib.util
import io
import json
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest


_ROOT = Path(__file__).resolve().parents[2]
_SPEC = importlib.util.spec_from_file_location("setup_kit", _ROOT / "scripts/setup/setup.py")
setup = importlib.util.module_from_spec(_SPEC)
_SPEC.loader.exec_module(setup)

_AGENTS = """# AGENTS.md

<!-- agent-kit:begin -->
## Kit rules
<!-- agent-kit:end -->

## Project

- <The rules of this project.>

## Setup

- <The tools to install.>

## Verification

<The verification levels.>
"""


def _write(root, name, text):
    path = Path(root) / name
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(text, encoding="utf-8")
    return path


def _git(root, *arguments):
    return subprocess.run(["git", "-C", str(root), *arguments], check=True, capture_output=True, text=True).stdout


class SetupTest(unittest.TestCase):
    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self._tmp.cleanup)
        self.root = Path(self._tmp.name)
        _git(self.root, "init", "-q", "-b", "main")
        _write(self.root, setup.CONFIG, json.dumps({"gates": [], "integrity": {"protected": []}, "preCommit": []}))
        _write(self.root, setup.DEMO, "# Demo\n\n- <The test name format.>\n")
        _write(self.root, setup.CONVENTIONS, "# Conventions\n\n- <The code rules.>\n")
        _write(self.root, setup.AGENTS, _AGENTS)
        shutil.copy(_ROOT / setup.DRIFT_CHECK, _write(self.root, setup.DRIFT_CHECK, ""))
        _write(self.root, "scripts/tests/test_kit.py", "kit\n")
        _write(self.root, setup.MANIFEST, json.dumps({"files": {"scripts/tests/test_kit.py": _digest("kit\n")}, "agents": None, "settings": {}, "gitignore": []}))
        _write(self.root, "src/app/main.src", "code\n")
        _write(self.root, "src/app/util.src", "code\n")
        _write(self.root, "src/test/main_test.src", "test\n")
        _write(self.root, "web/page.spec.src", "test\n")
        _git(self.root, "add", "-A")

    def run_main(self, *arguments):
        output = io.StringIO()
        with contextlib.redirect_stdout(output):
            code = setup.main(["--root", str(self.root), *arguments])
        return code, output.getvalue()

    def plan(self, value):
        return str(_write(self.root, "plan.json", json.dumps(value)))

    def test_scan_lists_each_open_item(self):
        code, output = self.run_main("scan")

        self.assertEqual(0, code)
        self.assertEqual(
            [
                ".agent-kit/config.json: no gates",
                ".agent-kit/config.json: no module rules for the impact analysis",
                ".agent-kit/config.json: no decision on Conventional Commits",
                ".agent-kit/demo.md: placeholders left",
                ".claude/skills/code-conventions/SKILL.md: placeholders left",
                "AGENTS.md: placeholders left",
                "pre-commit hook: not installed",
            ],
            output.splitlines(),
        )

    def test_scan_json_maps_suffixes_and_tests_without_kit_files(self):
        code, output = self.run_main("scan", "--json")

        facts = json.loads(output)
        self.assertEqual(0, code)
        self.assertEqual(4, facts["suffixes"][".src"])
        self.assertEqual({"src/test": 1, "web": 1}, facts["testDirs"])
        self.assertEqual({"state": "none"}, facts["hook"])

    def test_scan_json_gives_the_base_branch_and_the_default_branch_of_the_remote(self):
        self.assertEqual((None, None), self.scan_branches())

        _write(self.root, setup.CONFIG, json.dumps({"baseBranch": "main", "gates": []}))
        _git(self.root, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/develop")

        self.assertEqual(("main", "develop"), self.scan_branches())

    def scan_branches(self):
        facts = json.loads(self.run_main("scan", "--json")[1])
        return facts["baseBranch"], facts["defaultBranch"]

    def test_apply_writes_the_base_branch_and_rejects_a_bad_name(self):
        self.assertEqual((0, ""), self.run_main("apply", self.plan({"baseBranch": "develop"})))
        self.assertEqual("develop", json.loads((self.root / setup.CONFIG).read_text(encoding="utf-8"))["baseBranch"])

        for name in ("", "bad name", "a..b", 1):
            code, output = self.run_main("apply", self.plan({"baseBranch": name}))
            self.assertEqual(2, code, name)
            self.assertIn("is not a branch name", output)
        self.assertEqual("develop", json.loads((self.root / setup.CONFIG).read_text(encoding="utf-8"))["baseBranch"])

    def test_scan_json_tells_a_github_remote(self):
        self.assertFalse(json.loads(self.run_main("scan", "--json")[1])["github"])

        _git(self.root, "remote", "add", "origin", "https://example.com/github.com-mirror/app.git")
        self.assertFalse(json.loads(self.run_main("scan", "--json")[1])["github"])
        for url in ("git@github.com:owner/app.git", "https://github.com/owner/app.git", "ssh://git@github.com/owner/app.git"):
            _git(self.root, "remote", "set-url", "origin", url)
            self.assertTrue(json.loads(self.run_main("scan", "--json")[1])["github"], url)

    def test_the_decision_on_the_commit_format_closes_its_open_item(self):
        for plan, expected in (
            ({"commits": {"conventional": False}}, []),
            ({"commits": {"conventional": True}}, [".agent-kit/config.json: no place for the changelog"]),
            ({"commits": {"conventional": True}, "release": {"changelog": "file", "prepare": ["tools/version"]}}, []),
        ):
            with self.subTest(plan=plan):
                self.assertEqual((0, ""), self.run_main("apply", self.plan(plan)))

                config = json.loads((self.root / setup.CONFIG).read_text(encoding="utf-8"))
                self.assertEqual(plan, {key: config[key] for key in plan})
                self.assertEqual(expected, setup.commit_problems(config))

    def test_apply_rejects_bad_commit_and_release_values(self):
        for plan in (
            {"commits": {"conventional": "yes"}},
            {"commits": {}},
            {"release": {"changelog": "wiki"}},
            {"release": {"changelog": "file", "prepare": "tools/version"}},
            {"release": {"changelog": "file", "extra": 1}},
        ):
            with self.subTest(plan=plan):
                self.assertEqual(2, self.run_main("apply", self.plan(plan))[0])

    def test_reports_a_commit_message_hook_that_does_not_call_the_kit(self):
        _write(self.root, ".hooks/pre-commit", "#!/bin/sh\n.agent-kit/hooks/pre-commit\n")
        _git(self.root, "config", "core.hooksPath", ".hooks")
        self.assertEqual([], setup.hook_problems(self.root))

        self.run_main("apply", self.plan({"commits": {"conventional": True}}))

        self.assertEqual(["commit-msg hook: .hooks/commit-msg does not call .agent-kit/hooks/commit-msg"], setup.hook_problems(self.root))
        _write(self.root, ".hooks/commit-msg", "#!/bin/sh\n.agent-kit/hooks/commit-msg \"$1\"\n")
        self.assertEqual([], setup.hook_problems(self.root))

    def test_apply_does_not_hide_a_commit_message_hook_of_the_project(self):
        _write(self.root, ".git/hooks/commit-msg", "#!/bin/sh\nother\n")

        code, output = self.run_main("apply", self.plan({}))

        self.assertEqual((0, "pre-commit hook: not installed\n"), (code, output))
        self.assertEqual("", setup.git(self.root, "config", "--get", "core.hooksPath"))

    def test_apply_orders_the_gates_by_level_and_adds_the_kit_tests(self):
        plan = self.plan({
            "levels": {
                "e2e": [{"id": "e2e", "command": ["tools/e2e"], "device": "phone"}],
                "unit": [{"id": "unit", "command": ["tools/unit"]}],
                "static": [{"id": "lint", "command": ["tools/lint", "--strict"], "when": "always"}],
            },
            "preCommit": [["tools/lint", "--strict"]],
            "codeSuffixes": [".src"],
            "testPath": "test",
        })

        code, output = self.run_main("apply", plan)

        config = json.loads((self.root / setup.CONFIG).read_text(encoding="utf-8"))
        self.assertEqual((0, ""), (code, output))
        self.assertEqual(["lint", "unit", "e2e", "kit-tests"], [gate["id"] for gate in config["gates"]])
        self.assertEqual("L1: Static analysis", config["gates"][0]["level"])
        self.assertEqual("always", config["gates"][0]["when"])
        self.assertEqual(["lint", "unit"], config["gates"][2]["needs"])
        self.assertEqual("phone", config["gates"][2]["device"])
        self.assertEqual("L3: Setup tests", config["gates"][3]["level"])
        self.assertEqual([["tools/lint", "--strict"]], config["preCommit"])
        self.assertEqual({"protected": [], "codeSuffixes": [".src"], "testPath": "test"}, config["integrity"])
        self.assertEqual([".src"], config["docs"]["codeSuffixes"])

    def test_apply_writes_the_agents_sections_and_keeps_the_kit_block(self):
        plan = self.plan({
            "levels": {"static": [{"id": "lint", "command": ["tools/lint"]}], "unit": [{"id": "unit", "command": ["tools/unit"]}]},
            "setup": ["The build tool."],
        })

        self.run_main("apply", plan)

        text = (self.root / setup.AGENTS).read_text(encoding="utf-8")
        self.assertTrue(text.startswith(_AGENTS[:_AGENTS.index(setup.END) + len(setup.END)]))
        self.assertNotIn("## Project", text)
        self.assertNotIn("<The", text)
        self.assertIn("- The build tool.\n- The pre-commit hook: `git config core.hooksPath .agent-kit/hooks`.", text)
        self.assertIn("### L1: Static analysis\n\n- `tools/lint`, when code changed.", text)
        self.assertIn("- Unit: `tools/unit`, when code changed.\n- Integration: none yet.\n- E2E: none yet.", text)
        self.assertIn("### L3: Setup tests\n\n- `python3 -m unittest discover -s scripts/tests`", text)

    def test_apply_keeps_filled_sections(self):
        _write(self.root, setup.AGENTS, _AGENTS.replace("- <The rules of this project.>", "- Use the rule.") + "\n## Release\n\n- Tag it.\n")

        self.run_main("apply", self.plan({"levels": {}}))

        text = (self.root / setup.AGENTS).read_text(encoding="utf-8")
        self.assertIn("## Project\n\n- Use the rule.", text)
        self.assertIn("## Release\n\n- Tag it.", text)

    def test_a_second_partial_apply_keeps_what_it_leaves_out(self):
        self.run_main("apply", self.plan({"levels": {"static": [{"id": "lint", "command": ["tools/lint"]}]}, "setup": ["The build tool."]}))

        code, output = self.run_main("apply", self.plan({"project": ["Use tabs."]}))

        config = json.loads((self.root / setup.CONFIG).read_text(encoding="utf-8"))
        text = (self.root / setup.AGENTS).read_text(encoding="utf-8")
        self.assertEqual((0, ""), (code, output))
        self.assertEqual(["lint", "kit-tests"], [gate["id"] for gate in config["gates"]])
        self.assertIn("## Project\n\n- Use tabs.", text)
        self.assertIn("- The build tool.", text)
        self.assertIn("- `tools/lint`, when code changed.", text)

    def test_apply_installs_the_hook_and_reports_a_foreign_one(self):
        self.run_main("apply", self.plan({}))
        self.assertEqual(".agent-kit/hooks", _git(self.root, "config", "--get", "core.hooksPath").strip())

        _git(self.root, "config", "core.hooksPath", ".hooks")
        _write(self.root, ".hooks/pre-commit", "#!/bin/sh\nother\n")
        code, output = self.run_main("apply", self.plan({}))
        self.assertEqual((0, "pre-commit hook: .hooks/pre-commit does not call .agent-kit/hooks/pre-commit\n"), (code, output))
        self.assertIn("- The pre-commit hook: `.hooks/pre-commit` calls", (self.root / setup.AGENTS).read_text(encoding="utf-8"))

        _write(self.root, ".hooks/pre-commit", "#!/bin/sh\n.agent-kit/hooks/pre-commit || exit 1\n")
        self.assertEqual({"state": "chained", "path": ".hooks/pre-commit"}, setup.hook_state(self.root))

    def test_apply_rejects_an_unknown_layer_and_a_bad_gate(self):
        self.assertEqual((2, "plan: unknown layers smoke; use static, unit, integration, e2e, setup\n"), self.run_main("apply", self.plan({"levels": {"smoke": []}})))
        code, output = self.run_main("apply", self.plan({"levels": {"unit": [{"id": "Unit", "command": ["x"]}]}}))
        self.assertEqual(2, code)
        self.assertIn("unique id", output)

    def test_apply_writes_the_module_rules_and_keeps_the_other_paths(self):
        config = json.loads((self.root / setup.CONFIG).read_text(encoding="utf-8"))
        config["impact"] = {"scoring": {}, "paths": {"test": "_test", "moduleExclude": "^old"}}
        _write(self.root, setup.CONFIG, json.dumps(config))

        code, output = self.run_main("apply", self.plan({"modules": {"markers": ["*.src"], "folders": []}}))

        paths = json.loads((self.root / setup.CONFIG).read_text(encoding="utf-8"))["impact"]["paths"]
        self.assertEqual((0, ""), (code, output))
        self.assertEqual({"test": "_test", "moduleMarkers": ["*.src"]}, paths)

    def test_apply_rejects_empty_and_malformed_module_rules(self):
        for modules, message in (
            ({}, "markers or folders"),
            ({"markers": "*.src"}, "list of globs"),
            ({"folders": ["src/*"], "exclude": "("}, "not a regex"),
            ({"folders": ["src/*"], "other": 1}, "only the keys"),
        ):
            code, output = self.run_main("apply", self.plan({"modules": modules}))
            self.assertEqual(2, code, modules)
            self.assertIn(message, output)

    def test_apply_copies_the_missing_github_templates_and_keeps_those_of_the_project(self):
        names = ["ISSUE_TEMPLATE/config.yml", "ISSUE_TEMPLATE/fix.md", "PULL_REQUEST_TEMPLATE/fix.md", "pull_request_template.md"]
        for name in [*names, "release.yml"]:
            _write(self.root, f"{setup.GITHUB_REFERENCES}/{name}", "kit\n")
        _write(self.root, ".github/ISSUE_TEMPLATE/fix.md", "project\n")
        self.assertEqual([names[0], *names[2:]], self.missing_templates())

        self.assertEqual((0, ""), self.run_main("apply", self.plan({"githubTemplates": False})))
        self.assertEqual([names[0], *names[2:]], self.missing_templates())

        self.assertEqual((0, ""), self.run_main("apply", self.plan({"githubTemplates": True})))
        self.assertEqual([], self.missing_templates())
        self.assertEqual("project\n", (self.root / ".github/ISSUE_TEMPLATE/fix.md").read_text(encoding="utf-8"))
        self.assertEqual("kit\n", (self.root / ".github/PULL_REQUEST_TEMPLATE/fix.md").read_text(encoding="utf-8"))
        self.assertFalse((self.root / ".github/release.yml").exists())

        code, output = self.run_main("apply", self.plan({"githubTemplates": "yes"}))
        self.assertEqual((2, "plan: githubTemplates must be true or false\n"), (code, output))

    def missing_templates(self):
        return json.loads(self.run_main("scan", "--json")[1])["missingTemplates"]

    def test_a_done_project_scans_quietly(self):
        self.run_main("apply", self.plan({"levels": {"static": [{"id": "lint", "command": ["true"]}]}, "modules": {"folders": ["src/*"]}, "commits": {"conventional": False}}))
        _write(self.root, setup.DEMO, "# Demo\n\n- None.\n")
        _write(self.root, setup.CONVENTIONS, "# Conventions\n\n- Keep it small.\n")

        self.assertEqual((0, ""), self.run_main("scan"))

    def test_verify_prints_only_failures_and_a_summary(self):
        _write(self.root, "tools/fail", "#!/bin/sh\necho first\necho broken\nexit 3\n").chmod(0o755)
        plan = self.plan({"levels": {
            "static": [{"id": "lint", "command": ["true"]}],
            "unit": [{"id": "unit", "command": ["tools/fail"]}],
            "integration": [{"id": "integration", "command": ["true"]}],
            "e2e": [{"id": "e2e", "command": ["true"], "device": "phone"}],
            "setup": [{"id": "kit-tests", "command": ["true"]}],
        }})
        self.run_main("apply", plan)

        code, output = self.run_main("verify")

        self.assertEqual(1, code)
        self.assertEqual(
            [
                "unit: failed, exit 3",
                "  first",
                "  broken",
                "integration: skipped, unit did not pass",
                "e2e: skipped, needs a device",
                "verify: 2 ok, 1 failed, 2 skipped",
            ],
            output.splitlines(),
        )


def _digest(text):
    return hashlib.sha256(text.encode()).hexdigest()


if __name__ == "__main__":
    unittest.main()
