import os
from pathlib import Path
import re
import subprocess
import tempfile
import textwrap
import unittest


_ROOT = Path(__file__).resolve().parents[2]
_WORKFLOWS = _ROOT / ".github/workflows"
_TEMPLATE = _ROOT / ".github/pull_request_template.md"
_UNTRUSTED = re.compile(r"\$\{\{(?:(?!\}\}).)*\b(github\.event\.(pull_request|issue|comment)|(github\.event\.)?inputs(\.version\b|\[))")
_ENV_ENTRY = re.compile(r"\s*[A-Za-z_][A-Za-z0-9_]*: \$\{\{.*\}\}\s*")
_ENV_OPENER = re.compile(r"(\s*-)?\s*env:")


class WorkflowTest(unittest.TestCase):
    def test_untrusted_text_reaches_steps_only_through_env(self):
        files = sorted(_WORKFLOWS.glob("*.y*ml"))
        self.assertTrue(files)
        texts = [(path.name, path.read_text(encoding="utf-8"), True, False) for path in files]
        texts += [
            ("run line", "    steps:\n      - run: |\n          echo ${{ inputs.version }}\n", False, True),
            ("tight run line", "    steps:\n      - run: echo ${{inputs.version}}\n", False, True),
            ("loose run line", "    steps:\n      - run: echo ${{ inputs.version}}\n", False, True),
            ("bracket title", "    steps:\n      - run: echo ${{ github.event.pull_request['title'] }}\n", False, True),
            ("comment body", "    steps:\n      - run: echo ${{ github.event.comment.body }}\n", False, True),
            ("issue title", "    steps:\n      - run: echo ${{ github.event.issue.title }}\n", False, True),
            ("event input", "    steps:\n      - run: echo ${{ github.event.inputs.version }}\n", False, True),
            ("operator", "    steps:\n      - run: echo ${{ inputs.version || '' }}\n", False, True),
            ("function", "    steps:\n      - run: echo ${{ format('{0}', inputs.version) }}\n", False, True),
            ("bracket input", "    steps:\n      - run: echo ${{ inputs['version'] }}\n", False, True),
            ("whole event", "    steps:\n      - run: echo ${{ toJSON(github.event.pull_request) }}\n", False, True),
            ("env entry", "      - name: x\n        env:\n          V: ${{ inputs.version }}\n        run: x\n", True, True),
            ("step env entry", "      - env:\n          V: ${{ inputs.version }}\n        run: x\n", True, True),
        ]
        for name, text, allowed, must_flag in texts:
            lines = text.splitlines()
            flagged = 0
            for index, line in enumerate(lines):
                if not _UNTRUSTED.search(line):
                    continue
                flagged += 1
                level = len(line) - len(line.lstrip())
                in_env_map = False
                for earlier in reversed(lines[:index]):
                    if earlier.strip() and len(earlier) - len(earlier.lstrip()) < level:
                        in_env_map = bool(_ENV_OPENER.fullmatch(earlier))
                        break
                with self.subTest(file=name, line=index + 1):
                    self.assertEqual(bool(_ENV_ENTRY.fullmatch(line)) and in_env_map, allowed)
            if must_flag:
                with self.subTest(file=name, check="scan sees the expression"):
                    self.assertGreater(flagged, 0)

    def test_the_release_runs_by_hand_only(self):
        text = (_WORKFLOWS / "release.yml").read_text(encoding="utf-8")

        self.assertIn("workflow_dispatch:", text)
        self.assertNotIn("push:", text)
        self.assertNotIn("--generate-notes", text)

    def test_a_dry_run_publishes_nothing(self):
        text = (_WORKFLOWS / "release.yml").read_text(encoding="utf-8")

        steps = re.split(r"(?m)^      - ", text)[1:]
        names = [step.splitlines()[0] for step in steps]
        self.assertIn("name: Show the plan", names)
        later = steps[names.index("name: Show the plan") + 1 :]
        self.assertTrue(later)
        for step in later:
            with self.subTest(step=step.splitlines()[0]):
                self.assertRegex(step, r"(?m)^        if: \$\{\{ !inputs\.dry_run \}\}$")

    def test_the_release_keeps_its_guards(self):
        text = (_WORKFLOWS / "release.yml").read_text(encoding="utf-8")

        self.assertIn('"$GITHUB_REF" != "refs/heads/main"', text)
        self.assertIn("--prerelease --latest=false", text)
        self.assertIn('--target "$GITHUB_SHA"', text)

    def test_the_title_check_has_a_stable_job_name(self):
        text = (_WORKFLOWS / "pr-title.yml").read_text(encoding="utf-8")

        self.assertRegex(text, r"(?m)^  title:\n    name: PR title$")

    def test_the_title_check_runs_the_rules_of_the_base(self):
        text = (_WORKFLOWS / "pr-title.yml").read_text(encoding="utf-8")

        self.assertRegex(
            text,
            r"(?m)^      - uses: actions/checkout@v4\n        with:\n          ref: \$\{\{ github\.base_ref \}\}$",
        )

    def test_only_a_comment_that_is_the_command_sets_agent_ready(self):
        text = (_WORKFLOWS / "issue-loop.yml").read_text(encoding="utf-8")
        script = textwrap.dedent(re.search(r"(?ms)^        run: \|\n(.*?)\n\n", text).group(1))
        cases = (
            ("/handle", True),
            (" \n/handle\r\n", True),
            ("please /handle", False),
            ("/handle now", False),
            ("/handles", False),
            ("> /handle\n\nno", False),
        )
        for body, approved in cases:
            with self.subTest(body=body), tempfile.TemporaryDirectory() as folder:
                gh = Path(folder) / "gh"
                gh.write_text('#!/bin/sh\necho "$@" >> "$CALLS"\n', encoding="utf-8")
                gh.chmod(0o755)
                calls = Path(folder) / "calls"
                calls.touch()
                env = {
                    "PATH": f"{folder}:{os.environ['PATH']}",
                    "CALLS": str(calls),
                    "COMMENT_BODY": body,
                    "COMMENT_ID": "7",
                    "GH_REPO": "example/tgc",
                    "ISSUE": "36",
                }

                subprocess.run(["bash", "-c", script], env=env, check=True)

                self.assertEqual("issue edit 36 --add-label agent:ready" in calls.read_text(encoding="utf-8"), approved)

    def test_the_issue_loop_can_change_issues_only(self):
        text = (_WORKFLOWS / "issue-loop.yml").read_text(encoding="utf-8")

        self.assertRegex(text, r"(?m)^permissions:\n  issues: write\n\n")
        self.assertEqual(text.count("permissions:"), 1)
        self.assertNotIn("uses:", text)


class PullRequestTemplateTest(unittest.TestCase):
    def test_no_line_starts_with_the_breaking_change_marker(self):
        for line in _TEMPLATE.read_text(encoding="utf-8").splitlines():
            self.assertFalse(line.startswith("BREAKING CHANGE:"), line)

    def test_names_the_title_format(self):
        text = _TEMPLATE.read_text(encoding="utf-8")

        self.assertIn("<type>[(<scope>)][!]: <description>", text)
        for kind in ("feat", "fix", "perf", "refactor", "docs", "test", "build", "ci", "chore", "revert"):
            self.assertIn(kind, text)


if __name__ == "__main__":
    unittest.main()
