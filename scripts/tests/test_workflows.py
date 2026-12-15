from pathlib import Path
import re
import unittest


_ROOT = Path(__file__).resolve().parents[2]
_WORKFLOWS = _ROOT / ".github/workflows"
_TEMPLATE = _ROOT / ".github/pull_request_template.md"
_UNTRUSTED = (
    "${{ github.event.pull_request.title }}",
    "${{ inputs.version }}",
    "${{ github.event.inputs.version }}",
)
_ENV_ENTRY = re.compile(r"\s+[A-Za-z_][A-Za-z0-9_]*: \$\{\{.*\}\}\s*")


def _indent(line):
    return len(line) - len(line.lstrip())


def _in_env_map(lines, index):
    level = _indent(lines[index])
    for earlier in reversed(lines[:index]):
        if earlier.strip() and _indent(earlier) < level:
            return earlier.strip() == "env:"
    return False


class WorkflowTest(unittest.TestCase):
    def test_untrusted_text_reaches_steps_only_through_env(self):
        files = sorted(_WORKFLOWS.glob("*.y*ml"))
        self.assertTrue(files)
        for path in files:
            lines = path.read_text(encoding="utf-8").splitlines()
            for index, line in enumerate(lines):
                if not any(expression in line for expression in _UNTRUSTED):
                    continue
                with self.subTest(file=path.name, line=index + 1):
                    self.assertTrue(
                        _ENV_ENTRY.fullmatch(line) and _in_env_map(lines, index),
                        f"{path.name}:{index + 1} puts untrusted text outside an env entry",
                    )

    def test_the_scan_catches_a_run_script(self):
        lines = ["    steps:", "      - run: |", "          echo ${{ inputs.version }}"]

        self.assertFalse(_ENV_ENTRY.fullmatch(lines[2]) and _in_env_map(lines, 2))

    def test_the_scan_accepts_an_env_entry(self):
        lines = ["      - name: x", "        env:", "          V: ${{ inputs.version }}", "        run: x"]

        self.assertTrue(_ENV_ENTRY.fullmatch(lines[2]) and _in_env_map(lines, 2))

    def test_the_release_runs_by_hand_only(self):
        text = (_WORKFLOWS / "release.yml").read_text(encoding="utf-8")

        self.assertIn("workflow_dispatch:", text)
        self.assertNotIn("push:", text)
        self.assertNotIn("--generate-notes", text)

    def test_the_title_check_has_a_stable_job_name(self):
        text = (_WORKFLOWS / "pr-title.yml").read_text(encoding="utf-8")

        self.assertRegex(text, r"(?m)^  title:\n    name: PR title$")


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
