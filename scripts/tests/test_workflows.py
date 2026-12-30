import importlib.util
import os
from pathlib import Path
import re
import subprocess
import tempfile
import textwrap
import unittest


_ROOT = Path(__file__).resolve().parents[2]
_SPEC = importlib.util.spec_from_file_location("changes", _ROOT / "scripts/ci/changes.py")
changes = importlib.util.module_from_spec(_SPEC)
_SPEC.loader.exec_module(changes)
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

    def test_the_release_notes_link_the_readme_of_the_release(self):
        step = re.search(
            r"(?ms)^      - name: [^\n]* to the notes\n.*?^        run: \|\n(.*?)(?=^      - )",
            _release_jobs()["plan"],
        )
        with tempfile.TemporaryDirectory() as temp:
            env = {
                "PATH": os.environ["PATH"],
                "RUNNER_TEMP": temp,
                "PLAN_TAG": "v9.8.7",
                "GITHUB_SERVER_URL": "https://github.com",
                "GITHUB_REPOSITORY": "overpas/tgc",
            }

            subprocess.run(["bash", "-c", textwrap.dedent(step.group(1))], env=env, check=True)

            notes = (Path(temp) / "notes.md").read_text(encoding="utf-8")
        self.assertIn("(https://github.com/overpas/tgc/blob/v9.8.7/README.md)", notes)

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

    def test_each_matrix_check_has_the_name_that_its_stand_in_reports(self):
        text = (_WORKFLOWS / "ci.yml").read_text(encoding="utf-8")

        names = dict(re.findall(r'(?m)^  ([a-z0-9]+):\n    name: "(.*\$\{\{ matrix\.os \}\}.*)"$', text))

        self.assertEqual({job: name.replace("${{ matrix.os }}", "{}") for job, name in names.items()}, changes.MATRIX_CHECKS)
        for job in names:
            with self.subTest(job):
                self.assertIn(f"        os: ${{{{ fromJSON(needs.changes.outputs.{job}) }}}}\n", text)

    def test_each_check_records_its_own_pass_in_its_last_step(self):
        text = (_WORKFLOWS / "ci.yml").read_text(encoding="utf-8")
        parts = re.split(r"(?m)^  ([a-z0-9-]+):\n", text.split("\njobs:\n")[1])[1:]
        jobs = dict(zip(parts[::2], parts[1::2]))
        records = {
            "static": ("static-${{ matrix.os }}", "go_key"),
            "unit": ("unit-${{ matrix.os }}", "go_key"),
            "e2e": ("e2e-${{ matrix.os }}", "go_key"),
            "addon": ("addon", "go_key"),
            "kit": ("kit", "kit_key"),
        }

        self.assertEqual(set(jobs) - {"changes", "stand-in"}, set(records))
        for job, (check, key) in records.items():
            with self.subTest(job):
                self.assertEqual(
                    jobs[job].rstrip().split("\n      - ")[-1],
                    "uses: ./.github/actions/record-pass\n        with:\n"
                    f"          check: {check}\n          key: ${{{{ needs.changes.outputs.{key} }}}}",
                )

    def test_each_go_job_has_its_own_cache(self):
        text = (_WORKFLOWS / "ci.yml").read_text(encoding="utf-8")
        parts = re.split(r"(?m)^  ([a-z0-9-]+):\n", text.split("\njobs:\n")[1])[1:]
        go_jobs = {name: job for name, job in zip(parts[::2], parts[1::2]) if re.search(r"\bgo (test|build|install) ", job)}

        self.assertTrue(go_jobs)
        self.assertNotIn("actions/setup-go@", text)
        for name, job in go_jobs.items():
            with self.subTest(name):
                self.assertIn(f"uses: ./.github/actions/setup-go\n        with:\n          job: {name}\n", job)

    def test_passes_are_reused_only_in_the_first_attempt_on_a_pull_request_of_this_repository(self):
        text = (_WORKFLOWS / "ci.yml").read_text(encoding="utf-8")

        self.assertIn(
            "      - name: List the checks that an earlier run passed\n"
            "        if: github.event_name == 'pull_request'"
            " && github.event.pull_request.head.repo.full_name == github.repository"
            " && github.run_attempt == '1'\n",
            text,
        )


class ReadmeTest(unittest.TestCase):
    def test_warns_before_the_install_line_that_main_can_be_ahead_of_the_release(self):
        text = (_ROOT / "README.md").read_text(encoding="utf-8")

        before = text.split("releases/latest/download/install.sh")[0]

        prose = " ".join(re.sub(r"(?m)^> ?", "", before).split())
        self.assertIn("(https://github.com/overpas/tgc/releases/latest)", prose)
        self.assertRegex(prose, r"`main` branch[^.]*not released yet")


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
