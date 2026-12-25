import datetime
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest


_ROOT = Path(__file__).resolve().parents[2]
_SCRIPT = _ROOT / "scripts/versioning/versioning.py"
_HOOK = _ROOT / ".agent-kit/hooks/commit-msg"
_ENV = {
    **{key: value for key, value in os.environ.items() if key not in ("GITHUB_ACTIONS", "RELEASE_VERSION", "PR_TITLE")},
    "GIT_CONFIG_GLOBAL": os.devnull,
    "GIT_CONFIG_NOSYSTEM": "1",
    "GIT_AUTHOR_NAME": "Test",
    "GIT_AUTHOR_EMAIL": "test@example.com",
    "GIT_COMMITTER_NAME": "Test",
    "GIT_COMMITTER_EMAIL": "test@example.com",
}


class _RepoTest(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name) / "repo"
        self.root.mkdir()
        self.git("init", "-q", "-b", "main")

    def git(self, *arguments):
        return subprocess.run(["git", "-C", str(self.root), *arguments], check=True, capture_output=True, text=True, env=_ENV).stdout.strip()

    def commit(self, *messages):
        for message in messages:
            self.git("commit", "--allow-empty", "-q", "-m", message)
        return self.git("rev-parse", "HEAD")

    def write(self, name, text):
        path = self.root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text, encoding="utf-8")
        return path

    def config(self, **value):
        self.write(".agent-kit/config.json", json.dumps(value))

    def run_script(self, *arguments, **env):
        return subprocess.run([sys.executable, str(_SCRIPT), "--root", str(self.root), *arguments], env={**_ENV, **env}, capture_output=True, text=True)

    def plan(self, *arguments, **env):
        completed = self.run_script("plan", *arguments, **env)
        self.assertEqual(0, completed.returncode, completed.stdout + completed.stderr)
        head, _, notes = completed.stdout.partition("\n\n")
        return dict(line.split("=", 1) for line in head.splitlines() if "=" in line), notes, completed.stdout


class TitleTest(_RepoTest):
    def test_accepts_the_format_and_the_revert_titles_of_git(self):
        for title in ("feat(update): stop", "fix: x", "feat!: x", "feat(desk-2)!: x", "build(deps): x", 'Revert "feat: x"', 'Revert "feat: x (#3)" (#4)', 'Reapply "feat: x"'):
            with self.subTest(title=title):
                self.assertEqual(0, self.run_script("check-title", PR_TITLE=title).returncode)

    def test_refuses_other_titles_and_names_the_format(self):
        for title in ("", "Stop tgc", "feat:", "feat: ", "feature: x", "Feat: x", "feat(Update): x", "feat(a b): x", "Merge branch 'a'"):
            with self.subTest(title=title):
                completed = self.run_script("check-title", PR_TITLE=title)

                self.assertEqual(1, completed.returncode)
                self.assertIn(repr(title), completed.stdout)
                self.assertIn("<type>[(<scope>)][!]: <description>", completed.stdout)

    def test_marks_the_problem_as_an_error_annotation_on_the_runner(self):
        self.assertTrue(self.run_script("check-title", PR_TITLE="x", GITHUB_ACTIONS="true").stdout.startswith("::error::"))


class HookTest(_RepoTest):
    def setUp(self):
        super().setUp()
        self.write("scripts/versioning/versioning.py", _SCRIPT.read_text(encoding="utf-8"))
        hook = self.root / ".agent-kit/hooks/commit-msg"
        hook.parent.mkdir(parents=True)
        shutil.copy(_HOOK, hook)
        self.git("config", "core.hooksPath", ".agent-kit/hooks")

    def try_commit(self, message):
        completed = subprocess.run(["git", "-C", str(self.root), "commit", "--allow-empty", "-q", "-m", message], capture_output=True, text=True, env=_ENV)
        return completed.returncode == 0

    def test_checks_the_message_when_the_format_is_on(self):
        self.config(commits={"conventional": True})

        self.assertTrue(self.try_commit("feat(search): add a filter\n\nDetails."))
        self.assertTrue(self.try_commit("fixup! feat(search): add a filter"))
        self.assertTrue(self.try_commit("Merge branch 'main' into search"))
        self.assertFalse(self.try_commit("Add a filter"))
        self.assertFalse(self.try_commit("Merge the lists"))

    def test_accepts_each_message_when_the_format_is_off_or_undecided(self):
        for config in ({"commits": {"conventional": False}}, {}):
            with self.subTest(config=config):
                self.config(**config)
                self.assertTrue(self.try_commit("Add a filter"))


class PlanTest(_RepoTest):
    def test_computes_the_next_version(self):
        breaking = "fix: a\n\nBREAKING CHANGE: the flag is gone"
        cases = (
            ("v0.1.0", ["feat: a"], "0.2.0"),
            ("v0.1.0", ["fix: a"], "0.1.1"),
            ("v0.1.0", ["perf: a"], "0.1.1"),
            ("v0.1.0", ["feat!: a"], "0.2.0"),
            ("v1.4.2", ["feat!: a"], "2.0.0"),
            ("v1.4.2", [breaking], "2.0.0"),
            ("v1.4.2", [breaking.replace("BREAKING CHANGE", "BREAKING-CHANGE")], "2.0.0"),
            ("v1.4.2", ["fix(x)!: b", "feat: a"], "2.0.0"),
            ("v1.4.2", ["fix: mention BREAKING CHANGE: in a title"], "1.4.3"),
        )
        for tag, messages, expected in cases:
            with self.subTest(tag=tag, messages=messages):
                self.setUp()
                self.commit("chore: start")
                self.git("tag", tag)
                self.commit(*messages)

                values, _, _ = self.plan()

                self.assertEqual((expected, f"v{expected}", "false"), (values["version"], values["tag"], values["prerelease"]))

    def test_the_highest_stable_tag_is_the_base_and_test_builds_never_are(self):
        self.commit("chore: start")
        self.git("tag", "v0.3.0")
        self.commit("chore: more")
        for tag in ("v0.2.0", "v0.9.0-dev.1", "v0.0.0-dev1"):
            self.git("tag", tag)
        self.commit("fix: a")

        self.assertEqual("v0.3.1", self.plan()[0]["tag"])

    def test_no_stable_tag_counts_every_commit(self):
        self.commit("feat: a")

        self.assertEqual("v0.1.0", self.plan()[0]["tag"])

    def test_test_builds_count_up_for_their_version(self):
        self.commit("feat: a")
        for tag in ("v0.1.0-dev.1", "v0.1.0-dev.10", "v0.2.0-dev.30"):
            self.git("tag", tag)

        values, _, _ = self.plan("--test-build")

        self.assertEqual(("v0.1.0-dev.11", "true"), (values["tag"], values["prerelease"]))

    def test_a_given_version_must_be_higher(self):
        self.commit("chore: start")
        self.git("tag", "v0.2.0")
        self.commit("docs: a")

        self.assertEqual("v1.0.0", self.plan(RELEASE_VERSION="1.0.0")[0]["tag"])
        for version in ("0.2.0", "0.1.9", "v1.0.0", "1.0"):
            with self.subTest(version=version):
                self.assertEqual(1, self.run_script("plan", "--version", version).returncode)

    def test_nothing_to_release_is_an_error(self):
        self.commit("docs: a", "chore: b")

        completed = self.run_script("plan")

        self.assertEqual(1, completed.returncode)
        self.assertIn("nothing to release", completed.stdout)

    def test_the_branch_must_be_the_base_branch(self):
        self.commit("feat: a")
        self.config(baseBranch="develop")

        self.assertEqual("v0.1.0", self.plan("--branch", "develop")[0]["tag"])
        self.assertIn("runs on develop only", self.run_script("plan", "--branch", "main").stdout)

    def test_a_shallow_clone_is_an_error(self):
        self.commit("feat: a", "feat: b")
        clone = self.root.parent / "clone"
        subprocess.run(["git", "clone", "-q", "--depth", "1", self.root.as_uri(), str(clone)], check=True, capture_output=True, env=_ENV)
        self.root = clone

        self.assertIn("shallow", self.run_script("plan").stdout)

    def test_the_notes_group_the_changes_and_show_the_breaking_text(self):
        self.commit(
            "feat(search): add a filter (#1)",
            "fix: keep the order (#2)",
            "perf: read once (#3)",
            "docs: explain (#4)",
            "refactor(api)!: drop v1 (#5)\n\nWhy.\n\nBREAKING CHANGE: call v2 instead,\nwith a token.\nRefs: #9",
        )

        _, notes, _ = self.plan()

        self.assertEqual(
            "## Breaking changes\n\n- **api:** drop v1 (#5)\n  call v2 instead, with a token.\n\n"
            "## Features\n\n- **search:** add a filter (#1)\n\n"
            "## Fixes\n\n- keep the order (#2)\n\n"
            "## Performance\n\n- read once (#3)\n",
            notes,
        )

    def test_warns_about_commits_not_in_the_format_and_ignores_merged_ones(self):
        self.commit("fix: a", "Add things")
        self.git("checkout", "-q", "-b", "side")
        self.commit("feat: side")
        self.git("checkout", "-q", "main")
        self.commit("docs: b")
        self.git("merge", "-q", "--no-ff", "-m", "Merge branch 'side'", "side")

        values, notes, output = self.plan()

        self.assertEqual("v0.0.1", values["tag"])
        self.assertNotIn("side", notes)
        self.assertRegex(output, r"warning: .*Add things")
        self.assertRegex(output, r"warning: .*Merge branch 'side'")

    def test_writes_the_output_and_the_notes_files(self):
        self.commit("feat: a")
        self.config(release={"changelog": "github"})
        output, notes = self.root.parent / "output", self.root.parent / "notes.md"

        self.plan("--github-output", str(output), "--notes", str(notes))

        self.assertEqual("version=0.1.0\ntag=v0.1.0\nprerelease=false\nchangelog=github\n", output.read_text(encoding="utf-8"))
        self.assertEqual("## Features\n\n- a\n", notes.read_text(encoding="utf-8"))


class RevertTest(_RepoTest):
    def setUp(self):
        super().setUp()
        self.commit("chore: start")
        self.git("tag", "v1.0.0")

    def test_a_change_and_its_revert_cancel_out(self):
        reverts = (
            lambda sha: f"revert: feat: a (#1)\n\nThis reverts commit {sha}.",
            lambda sha: 'Revert "feat: a" (#2)\n\nReverts owner/repo#1',
            lambda sha: "Revert \"feat: a (#1)\"",
            lambda sha: "revert: feat: a",
        )
        for revert in reverts:
            with self.subTest(revert=revert("sha")):
                self.setUp()
                sha = self.commit("feat: a (#1)")
                self.commit("fix: b", revert(sha))

                values, notes, _ = self.plan()

                self.assertEqual("v1.0.1", values["tag"])
                self.assertEqual("## Fixes\n\n- b\n", notes)

    def test_a_reapplied_change_counts_again(self):
        first = self.commit("feat: a")
        second = self.commit(f'Revert "feat: a"\n\nThis reverts commit {first}.')
        self.commit(f'Reapply "feat: a"\n\nThis reverts commit {second}.')

        values, notes, _ = self.plan()

        self.assertEqual(("v1.1.0", "## Features\n\n- a\n"), (values["tag"], notes))

    def test_a_reapplied_change_counts_when_the_revert_was_released(self):
        self.commit(f'Reapply "feat: a"\n\nThis reverts commit {"a" * 40}.')

        values, notes, _ = self.plan()

        self.assertEqual(("v1.1.0", "## Features\n\n- a\n"), (values["tag"], notes))

    def test_a_revert_of_a_released_change_is_a_patch_with_its_own_entry(self):
        self.commit(f'Revert "feat: a" (#7)\n\nThis reverts commit {"a" * 40}.')

        values, notes, _ = self.plan()

        self.assertEqual(("v1.0.1", "## Reverts\n\n- feat: a\n"), (values["tag"], notes))

    def test_a_revert_of_a_released_docs_change_releases_nothing(self):
        self.commit(f"revert: docs: a\n\nThis reverts commit {'a' * 40}.")

        self.assertEqual(1, self.run_script("plan").returncode)


class TagTest(_RepoTest):
    def setUp(self):
        super().setUp()
        self.config(baseBranch="main", release={"changelog": "file"})
        self.git("add", "-A")
        self.commit("feat: a")

    def test_writes_the_changelog_the_commit_and_the_tag(self):
        self.assertEqual(0, self.run_script("tag").returncode)
        self.commit("fix: b")
        completed = self.run_script("tag")

        today = datetime.date.today().isoformat()
        self.assertEqual(0, completed.returncode, completed.stdout + completed.stderr)
        self.assertEqual(
            f"# Changelog\n\n## v0.1.1 ({today})\n\n### Fixes\n\n- b\n\n## v0.1.0 ({today})\n\n### Features\n\n- a\n",
            (self.root / "CHANGELOG.md").read_text(encoding="utf-8"),
        )
        self.assertEqual("chore(release): v0.1.1", self.git("log", "-1", "--format=%s"))
        self.assertEqual("v0.1.1", self.git("describe", "--exact-match"))
        self.assertIn("## Fixes\n\n- b", self.git("tag", "-l", "--format=%(contents)", "v0.1.1"))
        self.assertEqual("", self.git("status", "--porcelain"))

    def test_a_dry_run_changes_nothing(self):
        before = self.git("rev-parse", "HEAD")

        completed = self.run_script("tag", "--dry-run")

        self.assertEqual((0, "v0.1.0\n\n## Features\n\n- a\n"), (completed.returncode, completed.stdout))
        self.assertEqual((before, "", ""), (self.git("rev-parse", "HEAD"), self.git("tag"), self.git("status", "--porcelain")))

    def test_refuses_another_branch_and_a_dirty_checkout(self):
        self.write("new.txt", "x")
        self.assertIn("uncommitted", self.run_script("tag").stdout)

        self.git("checkout", "-q", "-b", "side")
        self.assertIn("runs on main only", self.run_script("tag").stdout)
        self.assertEqual("", self.git("tag"))

    def test_prepare_writes_the_version_files_into_the_release_commit(self):
        script = "import sys; open('version.txt', 'w').write(sys.argv[1])"
        self.config(baseBranch="main", release={"changelog": "github", "prepare": [sys.executable, "-c", script]})
        self.git("add", "-A")
        self.commit("build: set the version command")

        self.assertEqual(0, self.run_script("tag").returncode)

        self.assertEqual("0.1.0", self.git("show", "v0.1.0:version.txt"))
        self.assertFalse((self.root / "CHANGELOG.md").exists())

    def test_a_failed_prepare_makes_no_tag(self):
        self.config(baseBranch="main", release={"prepare": [sys.executable, "-c", "raise SystemExit('no')"]})
        self.git("add", "-A")
        self.commit("build: set the version command")

        self.assertEqual(1, self.run_script("tag").returncode)
        self.assertEqual("", self.git("tag"))


if __name__ == "__main__":
    unittest.main()
