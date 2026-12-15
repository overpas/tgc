import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


_SCRIPT = Path(__file__).resolve().parents[2] / "scripts/release/conventional.py"
_REPO_URL = "https://github.com/example/tgc"
_GIT_ENV = {
    **os.environ,
    "GIT_CONFIG_GLOBAL": os.devnull,
    "GIT_CONFIG_NOSYSTEM": "1",
    "GIT_AUTHOR_NAME": "Test",
    "GIT_AUTHOR_EMAIL": "test@example.com",
    "GIT_COMMITTER_NAME": "Test",
    "GIT_COMMITTER_EMAIL": "test@example.com",
}


class TitleCheckTest(unittest.TestCase):
    def test_accepts_titles_in_the_format(self):
        for title in ("feat(update): stop tgc before an update", "fix: x", "feat!: x", "feat(desk-2)!: x"):
            with self.subTest(title=title):
                env = {**os.environ, "PR_TITLE": title}

                result = subprocess.run(
                    [sys.executable, str(_SCRIPT), "check-title"], env=env, capture_output=True, text=True
                )

                self.assertEqual(result.returncode, 0)

    def test_refuses_titles_not_in_the_format(self):
        titles = (
            "Stop tgc before an update",
            "feat:",
            "feat: ",
            "feature: x",
            "Feat: x",
            "feat(Update): x",
            "feat(a b): x",
        )
        for title in titles:
            with self.subTest(title=title):
                env = {**os.environ, "PR_TITLE": title}

                result = subprocess.run(
                    [sys.executable, str(_SCRIPT), "check-title"], env=env, capture_output=True, text=True
                )

                self.assertEqual(result.returncode, 1)
                self.assertIn("<type>[(<scope>)][!]: <description>", result.stdout)
                for permitted in ("feat", "fix", "perf", "refactor", "docs", "test", "build", "ci", "chore", "revert"):
                    self.assertIn(permitted, result.stdout)

    def test_reads_the_title_from_the_environment(self):
        env = {**os.environ, "PR_TITLE": "no format"}

        result = subprocess.run([sys.executable, str(_SCRIPT), "check-title"], env=env, capture_output=True, text=True)

        self.assertEqual(result.returncode, 1)
        self.assertIn("Title: 'no format'", result.stdout)


class NextVersionTest(unittest.TestCase):
    def test_plans_the_version_and_the_tag(self):
        cases = (
            ("feat gives a minor version", ["chore: start", "tag:v0.1.0", "feat: a (#1)"], [], {}, "v0.2.0"),
            ("fix gives a patch version", ["chore: start", "tag:v0.1.0", "fix: a (#1)"], [], {}, "v0.1.1"),
            ("perf gives a patch version", ["chore: start", "tag:v0.1.0", "perf: a (#1)"], [], {}, "v0.1.1"),
            ("breaking below one is minor", ["chore: start", "tag:v0.1.0", "feat!: a (#1)"], [], {}, "v0.2.0"),
            ("breaking from one is major", ["chore: start", "tag:v1.4.2", "feat!: a (#1)"], [], {}, "v2.0.0"),
            (
                "breaking line in the body is breaking",
                ["chore: start", "tag:v1.4.2", "fix: a (#1)\n\nBREAKING CHANGE: the flag is gone"],
                [],
                {},
                "v2.0.0",
            ),
            (
                "breaking wins over a feature",
                ["chore: start", "tag:v1.0.0", "feat: a (#1)", "fix(x)!: b (#2)"],
                [],
                {},
                "v2.0.0",
            ),
            (
                "commits not in the format are ignored",
                ["chore: start", "tag:v0.1.0", "Merge pull request #16 from a/b", "Add things", "fix: a (#1)"],
                [],
                {},
                "v0.1.1",
            ),
            (
                "only commits since the last stable tag count",
                ["feat: old (#1)", "tag:v0.1.0", "fix: new (#2)"],
                [],
                {},
                "v0.1.1",
            ),
            (
                "highest stable tag wins over a newer lower tag",
                ["chore: start", "tag:v0.3.0", "chore: more", "tag:v0.2.0", "fix: a (#1)"],
                [],
                {},
                "v0.3.1",
            ),
            (
                "test build tags never act as the base",
                ["chore: start", "tag:v0.1.0", "feat: a (#1)", "tag:v0.5.0-dev.1", "tag:v0.0.0-dev1"],
                [],
                {},
                "v0.2.0",
            ),
            ("no stable tag counts every commit", ["feat: a (#1)"], [], {}, "v0.1.0"),
            (
                "a higher version field is used",
                ["chore: start", "tag:v0.1.0", "fix: a (#1)"],
                ["--version", "1.0.0"],
                {},
                "v1.0.0",
            ),
            (
                "a higher version field is used with nothing to release",
                ["chore: start", "tag:v0.1.0", "docs: a (#1)"],
                ["--version", "1.0.0"],
                {},
                "v1.0.0",
            ),
            (
                "the environment variable sets the version",
                ["chore: start", "tag:v0.1.0", "docs: a (#1)"],
                [],
                {"RELEASE_VERSION": "1.0.0"},
                "v1.0.0",
            ),
        )
        for name, steps, args, env, expected_tag in cases:
            with self.subTest(name):
                directory = tempfile.TemporaryDirectory()
                self.addCleanup(directory.cleanup)
                repo = Path(directory.name) / "repo"
                repo.mkdir()
                output = Path(directory.name) / "output.txt"
                notes = Path(directory.name) / "notes.md"
                commands = [["init", "-q", "-b", "main"]]
                for step in steps:
                    if step.startswith("tag:"):
                        commands.append(["tag", step[4:]])
                    else:
                        commands.append(["commit", "--allow-empty", "-q", "-m", step])
                for command in commands:
                    subprocess.run(["git", "-C", str(repo), *command], check=True, capture_output=True, env=_GIT_ENV)

                result = subprocess.run(
                    [
                        sys.executable,
                        str(_SCRIPT),
                        "plan",
                        "--repo",
                        str(repo),
                        "--github-output",
                        str(output),
                        "--notes",
                        str(notes),
                        "--repo-url",
                        _REPO_URL,
                        *args,
                    ],
                    env={**os.environ, **env},
                    capture_output=True,
                    text=True,
                )

                self.assertEqual(result.returncode, 0, result.stdout)
                values = dict(line.split("=", 1) for line in output.read_text(encoding="utf-8").splitlines())
                self.assertEqual(values["tag"], expected_tag)
                self.assertEqual(values["build_version"], expected_tag[1:])
                self.assertEqual(values["prerelease"], "false")
                self.assertIn(f"tag={expected_tag}", result.stdout)

    def test_ignores_commits_of_merged_branches(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        repo = Path(directory.name) / "repo"
        repo.mkdir()
        commands = [
            ["init", "-q", "-b", "main"],
            ["commit", "--allow-empty", "-q", "-m", "chore: start"],
            ["tag", "v0.1.0"],
            ["checkout", "-q", "-b", "side"],
            ["commit", "--allow-empty", "-q", "-m", "feat: side feature (#1)"],
            ["checkout", "-q", "main"],
            ["commit", "--allow-empty", "-q", "-m", "docs: main (#2)"],
            ["merge", "--no-ff", "-q", "-m", "Merge branch 'side' into main", "side"],
        ]
        for command in commands:
            subprocess.run(["git", "-C", str(repo), *command], check=True, capture_output=True, env=_GIT_ENV)
        notes = Path(directory.name) / "notes.md"

        result = subprocess.run(
            [sys.executable, str(_SCRIPT), "plan", "--repo", str(repo), "--notes", str(notes), "--repo-url", _REPO_URL],
            env=_GIT_ENV,
            capture_output=True,
            text=True,
        )

        self.assertEqual(result.returncode, 1, result.stdout)
        self.assertIn("nothing to release", result.stdout)
        self.assertFalse(notes.exists())

    def test_plans_the_test_build_tag(self):
        base = ["chore: start", "tag:v0.1.0", "feat: a (#1)"]
        cases = (
            ("first test build is number one", base, [], "v0.2.0-dev.1"),
            ("next follows the highest", [*base, "tag:v0.2.0-dev.1", "tag:v0.2.0-dev.2"], [], "v0.2.0-dev.3"),
            ("numbers compare as numbers", [*base, "tag:v0.2.0-dev.9", "tag:v0.2.0-dev.2"], [], "v0.2.0-dev.10"),
            ("the old tag form is ignored", [*base, "tag:v0.2.0-dev1"], [], "v0.2.0-dev.1"),
            ("the version field gets the suffix", base, ["--version", "1.0.0"], "v1.0.0-dev.1"),
        )
        for name, steps, args, expected_tag in cases:
            with self.subTest(name):
                directory = tempfile.TemporaryDirectory()
                self.addCleanup(directory.cleanup)
                repo = Path(directory.name) / "repo"
                repo.mkdir()
                output = Path(directory.name) / "output.txt"
                commands = [["init", "-q", "-b", "main"]]
                for step in steps:
                    if step.startswith("tag:"):
                        commands.append(["tag", step[4:]])
                    else:
                        commands.append(["commit", "--allow-empty", "-q", "-m", step])
                for command in commands:
                    subprocess.run(["git", "-C", str(repo), *command], check=True, capture_output=True, env=_GIT_ENV)

                result = subprocess.run(
                    [
                        sys.executable,
                        str(_SCRIPT),
                        "plan",
                        "--repo",
                        str(repo),
                        "--github-output",
                        str(output),
                        "--test-build",
                        *args,
                    ],
                    env=os.environ,
                    capture_output=True,
                    text=True,
                )

                self.assertEqual(result.returncode, 0, result.stdout)
                values = dict(line.split("=", 1) for line in output.read_text(encoding="utf-8").splitlines())
                self.assertEqual(values["tag"], expected_tag)
                self.assertEqual(values["build_version"], expected_tag[1:])
                self.assertEqual(values["prerelease"], "true")

    def test_a_test_build_does_not_change_the_stable_version(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        repo = Path(directory.name) / "repo"
        repo.mkdir()
        output = Path(directory.name) / "output.txt"
        commands = (
            ["init", "-q", "-b", "main"],
            ["commit", "--allow-empty", "-q", "-m", "chore: start"],
            ["tag", "v0.1.0"],
            ["commit", "--allow-empty", "-q", "-m", "feat: a (#1)"],
            ["tag", "v0.2.0-dev.1"],
        )
        for command in commands:
            subprocess.run(["git", "-C", str(repo), *command], check=True, capture_output=True, env=_GIT_ENV)

        result = subprocess.run(
            [sys.executable, str(_SCRIPT), "plan", "--repo", str(repo), "--github-output", str(output)],
            capture_output=True,
            text=True,
        )

        self.assertEqual(result.returncode, 0, result.stdout)
        values = dict(line.split("=", 1) for line in output.read_text(encoding="utf-8").splitlines())
        self.assertEqual(values["tag"], "v0.2.0")

    def test_refuses_to_plan(self):
        cases = (
            (
                "commits not in the format only",
                ["chore: start", "tag:v0.1.0", "Merge pull request #16 from a/b", "Add things"],
                [],
                "nothing to release",
            ),
            (
                "docs and ci only",
                ["chore: start", "tag:v0.1.0", "docs: a (#1)", "ci: b (#2)"],
                [],
                "nothing to release",
            ),
            (
                "nothing to release in a test build",
                ["chore: start", "tag:v0.1.0", "docs: a"],
                ["--test-build"],
                "nothing to release",
            ),
            (
                "version field equal to the last",
                ["chore: start", "tag:v0.1.0", "feat: a (#1)"],
                ["--version", "0.1.0"],
                "not higher",
            ),
            (
                "version field lower than the last",
                ["chore: start", "tag:v0.1.0", "feat: a (#1)"],
                ["--version", "0.0.9"],
                "not higher",
            ),
            (
                "version field equal to an existing stable tag in a test build",
                ["feat: a (#1)", "tag:v1.0.0", "feat: b (#2)"],
                ["--test-build", "--version", "1.0.0"],
                "not higher",
            ),
            ("version field without a patch", ["feat: a (#1)"], ["--version", "1.0"], "X.Y.Z"),
            ("version field with a v", ["feat: a (#1)"], ["--version", "v1.0.0"], "X.Y.Z"),
            ("version field with a suffix", ["feat: a (#1)"], ["--version", "1.0.0-rc.1"], "X.Y.Z"),
            ("version field with a space", ["feat: a (#1)"], ["--version", "1.0.0 x"], "X.Y.Z"),
            ("version field with a semicolon", ["feat: a (#1)"], ["--version", "1.0.0;ls"], "X.Y.Z"),
            ("version field with letters", ["feat: a (#1)"], ["--version", "a.b.c"], "X.Y.Z"),
        )
        for name, steps, args, message in cases:
            with self.subTest(name):
                directory = tempfile.TemporaryDirectory()
                self.addCleanup(directory.cleanup)
                repo = Path(directory.name) / "repo"
                repo.mkdir()
                output = Path(directory.name) / "output.txt"
                commands = [["init", "-q", "-b", "main"]]
                for step in steps:
                    if step.startswith("tag:"):
                        commands.append(["tag", step[4:]])
                    else:
                        commands.append(["commit", "--allow-empty", "-q", "-m", step])
                for command in commands:
                    subprocess.run(["git", "-C", str(repo), *command], check=True, capture_output=True, env=_GIT_ENV)

                result = subprocess.run(
                    [sys.executable, str(_SCRIPT), "plan", "--repo", str(repo), "--github-output", str(output), *args],
                    capture_output=True,
                    text=True,
                )

                self.assertEqual(result.returncode, 1)
                self.assertIn(message, result.stdout)
                self.assertFalse(output.exists())


class NotesTest(unittest.TestCase):
    def test_writes_the_notes(self):
        install = f"Install:\n\n```bash\ncurl -fsSL {_REPO_URL}/releases/latest/download/install.sh | bash\n```\n"
        pinned = (
            "Install exactly this version:\n\n```bash\n"
            f"curl -fsSL {_REPO_URL}/releases/download/v0.2.0/install.sh | bash\n```\n"
        )
        cases = (
            (
                "entries with and without a scope",
                ["fix: keep the topic name (#22)", "feat(update): stop tgc before an update (#21)"],
                [],
                (
                    "## Features\n\n- **update:** stop tgc before an update (#21)\n",
                    "## Fixes\n\n- keep the topic name (#22)\n",
                ),
                ("## Breaking changes",),
            ),
            (
                "empty sections are left out",
                ["fix: a (#1)"],
                [],
                ("## Fixes",),
                ("## Breaking changes", "## Features"),
            ),
            (
                "a breaking change shows only under breaking changes",
                ["feat!: big (#3)"],
                [],
                ("## Breaking changes\n\n- big (#3)\n",),
                ("## Features",),
            ),
            ("perf shows under fixes", ["perf: faster (#4)"], [], ("## Fixes\n\n- faster (#4)",), ("## Features",)),
            (
                "other types do not show",
                [
                    "feat: a (#1)",
                    "docs: hidden-docs (#9)",
                    "refactor: hidden-refactor (#9)",
                    "test: hidden-test (#9)",
                    "build: hidden-build (#9)",
                    "ci: hidden-ci (#9)",
                    "chore: hidden-chore (#9)",
                    "revert: hidden-revert (#9)",
                ],
                [],
                ("- a (#1)",),
                ("hidden-",),
            ),
            ("both install lines", ["feat: a (#1)"], [], (install, pinned), ()),
            (
                "the install line of a test build names the test tag",
                ["feat: a (#1)"],
                ["--test-build"],
                ("/releases/download/v0.2.0-dev.1/install.sh",),
                ("/releases/download/v0.2.0/install.sh",),
            ),
        )
        for name, commits, args, present, absent in cases:
            with self.subTest(name):
                directory = tempfile.TemporaryDirectory()
                self.addCleanup(directory.cleanup)
                repo = Path(directory.name) / "repo"
                repo.mkdir()
                notes = Path(directory.name) / "notes.md"
                commands = [
                    ["init", "-q", "-b", "main"],
                    ["commit", "--allow-empty", "-q", "-m", "chore: start"],
                    ["tag", "v0.1.0"],
                    *(["commit", "--allow-empty", "-q", "-m", message] for message in commits),
                ]
                for command in commands:
                    subprocess.run(["git", "-C", str(repo), *command], check=True, capture_output=True, env=_GIT_ENV)

                result = subprocess.run(
                    [
                        sys.executable,
                        str(_SCRIPT),
                        "plan",
                        "--repo",
                        str(repo),
                        "--notes",
                        str(notes),
                        "--repo-url",
                        _REPO_URL,
                        *args,
                    ],
                    capture_output=True,
                    text=True,
                )

                self.assertEqual(result.returncode, 0, result.stdout)
                text = notes.read_text(encoding="utf-8")
                for expected in present:
                    self.assertIn(expected, text)
                for unexpected in absent:
                    self.assertNotIn(unexpected, text)

    def test_sections_come_in_order(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        repo = Path(directory.name) / "repo"
        repo.mkdir()
        notes = Path(directory.name) / "notes.md"
        commands = (
            ["init", "-q", "-b", "main"],
            ["commit", "--allow-empty", "-q", "-m", "chore: start"],
            ["tag", "v0.1.0"],
            ["commit", "--allow-empty", "-q", "-m", "fix: keep the topic name (#22)"],
            ["commit", "--allow-empty", "-q", "-m", "feat(update): stop tgc before an update (#21)"],
            ["commit", "--allow-empty", "-q", "-m", "feat(desk)!: new desk format (#24)"],
        )
        for command in commands:
            subprocess.run(["git", "-C", str(repo), *command], check=True, capture_output=True, env=_GIT_ENV)

        result = subprocess.run(
            [sys.executable, str(_SCRIPT), "plan", "--repo", str(repo), "--notes", str(notes), "--repo-url", _REPO_URL],
            capture_output=True,
            text=True,
        )

        self.assertEqual(result.returncode, 0, result.stdout)
        text = notes.read_text(encoding="utf-8")
        self.assertLess(text.index("## Breaking changes"), text.index("## Features"))
        self.assertLess(text.index("## Features"), text.index("## Fixes"))
        self.assertIn("- **desk:** new desk format (#24)", text)


if __name__ == "__main__":
    unittest.main()
