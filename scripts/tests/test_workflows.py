from pathlib import Path
import re
import unittest


_ROOT = Path(__file__).resolve().parents[2]
_WORKFLOWS = _ROOT / ".github/workflows"
_TEMPLATE = _ROOT / ".github/pull_request_template.md"
_TYPE_TEMPLATES = _ROOT / ".github/PULL_REQUEST_TEMPLATE"
_TYPES = ("feat", "fix", "perf", "refactor", "docs", "test", "build", "ci", "chore", "revert")
_UNTRUSTED = re.compile(r"\$\{\{(?:(?!\}\}).)*\b(github\.event\.pull_request|(github\.event\.)?inputs(\.version\b|\[))")
_ENV_ENTRY = re.compile(r"\s*[A-Za-z_][A-Za-z0-9_]*: \$\{\{.*\}\}\s*")
_ENV_OPENER = re.compile(r"(\s*-)?\s*env:")


def _release_jobs():
    text = (_WORKFLOWS / "release.yml").read_text(encoding="utf-8").split("\njobs:\n")[1]
    parts = re.split(r"(?m)^  ([a-z-]+):\n", text)[1:]
    return dict(zip(parts[::2], parts[1::2]))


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
        jobs = _release_jobs()

        self.assertIn("plan", jobs)
        self.assertNotIn("gh release", jobs["plan"])
        later = {name: job for name, job in jobs.items() if name != "plan"}
        self.assertTrue(later)
        for name, job in later.items():
            with self.subTest(job=name):
                self.assertRegex(job, r"(?m)^    if: \$\{\{ !inputs\.dry_run \}\}$")

    def test_only_the_publish_job_can_write(self):
        text = (_WORKFLOWS / "release.yml").read_text(encoding="utf-8")

        self.assertRegex(text, r"(?m)^permissions:\n  contents: read$")
        self.assertEqual([name for name, job in _release_jobs().items() if "contents: write" in job], ["publish"])

    def test_the_release_keeps_its_guards(self):
        jobs = _release_jobs()

        self.assertIn('--branch "$GITHUB_REF_NAME"', jobs["plan"])
        self.assertIn('--workflow ci.yml --commit "$GITHUB_SHA"', jobs["plan"])
        self.assertIn("--prerelease --latest=false", jobs["publish"])
        self.assertIn('--target "$GITHUB_SHA"', jobs["publish"])

    def test_the_title_check_has_a_stable_job_name(self):
        text = (_WORKFLOWS / "pr-title.yml").read_text(encoding="utf-8")

        self.assertRegex(text, r"(?m)^  title:\n    name: PR title$")

    def test_the_title_check_runs_the_rules_of_the_base(self):
        text = (_WORKFLOWS / "pr-title.yml").read_text(encoding="utf-8")

        self.assertRegex(
            text,
            r"(?m)^      - uses: actions/checkout@v4\n        with:\n          ref: \$\{\{ github\.base_ref \}\}$",
        )

    def test_skipped_go_jobs_still_report_each_matrix_check(self):
        text = (_WORKFLOWS / "ci.yml").read_text(encoding="utf-8")

        jobs = re.split(r"(?m)^  (?=[a-z0-9-]+:$)", text.split("\njobs:\n")[1])
        matrix_checks = []
        for job in jobs:
            name = re.search(r'(?m)^    name: "(.*)\$\{\{ matrix\.os \}\}(.*)"$', job)
            if name:
                systems = re.search(r"(?m)^        os: \[(.*)\]$", job).group(1).split(", ")
                matrix_checks += [name.group(1) + system + name.group(2) for system in systems]
        stand_in = next(job for job in jobs if job.startswith("go-skipped:"))

        self.assertTrue(matrix_checks)
        self.assertEqual(re.findall(r'(?m)^          - "(.*)"$', stand_in), matrix_checks)


class PullRequestTemplateTest(unittest.TestCase):
    def test_no_line_starts_with_the_breaking_change_marker(self):
        for path in (_TEMPLATE, *sorted(_TYPE_TEMPLATES.glob("*.md"))):
            for line in path.read_text(encoding="utf-8").splitlines():
                with self.subTest(template=path.name):
                    self.assertFalse(line.startswith("BREAKING CHANGE:"), line)

    def test_names_the_title_format(self):
        text = _TEMPLATE.read_text(encoding="utf-8")

        self.assertIn("<type>[(<scope>)][!]: <description>", text)
        for kind in _TYPES:
            self.assertIn(kind, text)

    def test_each_type_has_a_template_with_the_gates(self):
        for kind in _TYPES:
            with self.subTest(type=kind):
                self.assertIn("- [ ] Gates: ", (_TYPE_TEMPLATES / f"{kind}.md").read_text(encoding="utf-8"))


if __name__ == "__main__":
    unittest.main()
