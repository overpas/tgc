import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


_SCRIPT = Path(__file__).resolve().parents[2] / "scripts/release/conventional.py"
_REPO_URL = "https://github.com/example/tgc"


def _run(*args, env=None):
    return subprocess.run(
        [sys.executable, str(_SCRIPT), *args], env={**os.environ, **(env or {})}, capture_output=True, text=True
    )


def _title(title):
    return _run("check-title", env={"PR_TITLE": title})


class TitleCheckTest(unittest.TestCase):
    def test_accepts_titles_in_the_format(self):
        for title in ("feat(update): stop tgc before an update", "fix: x", "feat!: x", "feat(desk-2)!: x"):
            with self.subTest(title=title):
                self.assertEqual(_title(title).returncode, 0)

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
                result = _title(title)
                self.assertEqual(result.returncode, 1)
                self.assertIn("<type>[(<scope>)][!]: <description>", result.stdout)
                for permitted in ("feat", "fix", "perf", "refactor", "docs", "test", "build", "ci", "chore", "revert"):
                    self.assertIn(permitted, result.stdout)

    def test_reads_the_title_from_the_environment_only(self):
        result = _run("check-title", "feat: x", env={"PR_TITLE": "no format"})

        self.assertNotEqual(result.returncode, 0)


class RepositoryTestCase(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        self.repo = self.root / "repo"
        self.repo.mkdir()
        self.git("init", "-q", "-b", "main")
        self.git("config", "user.email", "test@example.com")
        self.git("config", "user.name", "Test")
        self.git("config", "commit.gpgsign", "false")
        self.git("config", "tag.gpgsign", "false")

    def git(self, *args):
        subprocess.run(["git", "-C", str(self.repo), *args], check=True, capture_output=True, text=True)

    def commit(self, message):
        self.git("commit", "--allow-empty", "-q", "-m", message)

    def tag(self, *names):
        for name in names:
            self.git("tag", name)

    def plan(self, *args, env=None):
        output = self.root / "output.txt"
        notes = self.root / "notes.md"
        output.unlink(missing_ok=True)
        notes.unlink(missing_ok=True)
        result = _run(
            "plan",
            "--repo",
            str(self.repo),
            "--github-output",
            str(output),
            "--notes",
            str(notes),
            "--repo-url",
            _REPO_URL,
            *args,
            env=env,
        )
        values = {}
        if output.exists():
            values = dict(line.split("=", 1) for line in output.read_text(encoding="utf-8").splitlines())
        text = notes.read_text(encoding="utf-8") if notes.exists() else ""
        return result, values, text

    def assertPlans(self, expected, *args, env=None):
        result, values, _ = self.plan(*args, env=env)
        self.assertEqual(result.returncode, 0, result.stdout)
        self.assertEqual(values["version"], expected)
        return values

    def assertRefuses(self, message, *args, env=None):
        result, values, _ = self.plan(*args, env=env)
        self.assertEqual(result.returncode, 1)
        self.assertIn(message, result.stdout)
        self.assertEqual(values, {})


class NextVersionTest(RepositoryTestCase):
    def released(self, tag="v0.1.0"):
        self.commit("chore: start")
        self.tag(tag)

    def test_feat_gives_a_minor_version(self):
        self.released()
        self.commit("feat: a (#1)")
        self.assertPlans("0.2.0")

    def test_fix_gives_a_patch_version(self):
        self.released()
        self.commit("fix: a (#1)")
        self.assertPlans("0.1.1")

    def test_perf_gives_a_patch_version(self):
        self.released()
        self.commit("perf: a (#1)")
        self.assertPlans("0.1.1")

    def test_breaking_change_below_one_gives_a_minor_version(self):
        self.released()
        self.commit("feat!: a (#1)")
        self.assertPlans("0.2.0")

    def test_breaking_change_from_one_gives_a_major_version(self):
        self.released("v1.4.2")
        self.commit("feat!: a (#1)")
        self.assertPlans("2.0.0")

    def test_breaking_change_line_in_the_body_is_breaking(self):
        self.released("v1.4.2")
        self.commit("fix: a (#1)\n\nBREAKING CHANGE: the flag is gone")
        self.assertPlans("2.0.0")

    def test_breaking_change_wins_over_a_feature(self):
        self.released("v1.0.0")
        self.commit("feat: a (#1)")
        self.commit("fix(x)!: b (#2)")
        self.assertPlans("2.0.0")

    def test_commits_not_in_the_format_are_ignored(self):
        self.released()
        self.commit("Merge pull request #16 from overpas/branch")
        self.commit("Add things")
        self.assertRefuses("nothing to release")
        self.commit("fix: a (#1)")
        self.assertPlans("0.1.1")

    def test_docs_and_ci_alone_give_nothing_to_release(self):
        self.released()
        self.commit("docs: a (#1)")
        self.commit("ci: b (#2)")
        self.assertRefuses("nothing to release")

    def test_only_commits_since_the_last_stable_tag_count(self):
        self.commit("feat: old (#1)")
        self.tag("v0.1.0")
        self.commit("fix: new (#2)")
        self.assertPlans("0.1.1")

    def test_highest_stable_tag_wins_over_a_newer_lower_tag(self):
        self.commit("chore: start")
        self.tag("v0.3.0")
        self.commit("chore: more")
        self.tag("v0.2.0")
        self.commit("fix: a (#1)")
        self.assertPlans("0.3.1")

    def test_test_build_tags_never_act_as_the_base(self):
        self.released()
        self.commit("feat: a (#1)")
        self.tag("v0.5.0-dev.1", "v0.0.0-dev1")
        self.assertPlans("0.2.0")

    def test_no_stable_tag_counts_every_commit_from_zero(self):
        self.commit("feat: a (#1)")
        self.assertPlans("0.1.0")

    def test_the_tag_and_prerelease_flag_are_written(self):
        self.released()
        self.commit("feat: a (#1)")
        values = self.assertPlans("0.2.0")
        self.assertEqual(values["tag"], "v0.2.0")
        self.assertEqual(values["prerelease"], "false")


class VersionFieldTest(RepositoryTestCase):
    def setUp(self):
        super().setUp()
        self.commit("chore: start")
        self.tag("v0.1.0")

    def test_a_higher_version_is_used(self):
        self.commit("fix: a (#1)")
        self.assertPlans("1.0.0", "--version", "1.0.0")

    def test_a_higher_version_is_used_with_nothing_to_release(self):
        self.commit("docs: a (#1)")
        self.assertPlans("1.0.0", "--version", "1.0.0")

    def test_the_environment_variable_sets_the_version(self):
        self.commit("docs: a (#1)")
        self.assertPlans("1.0.0", env={"RELEASE_VERSION": "1.0.0"})

    def test_an_equal_or_lower_version_is_an_error(self):
        self.commit("feat: a (#1)")
        self.assertRefuses("not higher", "--version", "0.1.0")
        self.assertRefuses("not higher", "--version", "0.0.9")

    def test_a_version_not_in_the_form_is_an_error(self):
        self.commit("feat: a (#1)")
        for value in ("1.0", "v1.0.0", "1.0.0-rc.1", "1.0.0 x", "1.0.0;ls", "a.b.c"):
            with self.subTest(value=value):
                self.assertRefuses("X.Y.Z", "--version", value)


class TestBuildTest(RepositoryTestCase):
    def setUp(self):
        super().setUp()
        self.commit("chore: start")
        self.tag("v0.1.0")
        self.commit("feat: a (#1)")

    def test_first_test_build_is_number_one(self):
        values = self.assertPlans("0.2.0", "--test-build")
        self.assertEqual(values["tag"], "v0.2.0-dev.1")
        self.assertEqual(values["prerelease"], "true")

    def test_next_test_build_follows_the_highest(self):
        self.tag("v0.2.0-dev.1", "v0.2.0-dev.2")
        values = self.assertPlans("0.2.0", "--test-build")
        self.assertEqual(values["tag"], "v0.2.0-dev.3")

    def test_numbers_compare_as_numbers(self):
        self.tag("v0.2.0-dev.9", "v0.2.0-dev.2")
        values = self.assertPlans("0.2.0", "--test-build")
        self.assertEqual(values["tag"], "v0.2.0-dev.10")

    def test_the_old_tag_form_is_ignored(self):
        self.tag("v0.2.0-dev1")
        values = self.assertPlans("0.2.0", "--test-build")
        self.assertEqual(values["tag"], "v0.2.0-dev.1")

    def test_test_builds_do_not_change_the_stable_version(self):
        self.tag("v0.2.0-dev.1")
        self.assertPlans("0.2.0")

    def test_the_version_field_gets_the_suffix(self):
        values = self.assertPlans("1.0.0", "--test-build", "--version", "1.0.0")
        self.assertEqual(values["tag"], "v1.0.0-dev.1")

    def test_nothing_to_release_is_an_error_for_a_test_build(self):
        self.git("reset", "-q", "--hard", "v0.1.0")
        self.commit("docs: a")
        self.assertRefuses("nothing to release", "--test-build")


class ExistingTagTest(RepositoryTestCase):
    def test_a_version_of_an_existing_stable_tag_is_an_error_for_a_test_build(self):
        self.commit("feat: a (#1)")
        self.tag("v1.0.0")
        self.commit("feat: b (#2)")
        self.assertRefuses("not higher", "--test-build", "--version", "1.0.0")


class NotesTest(RepositoryTestCase):
    def notes(self, *args):
        result, _, text = self.plan(*args)
        self.assertEqual(result.returncode, 0, result.stdout)
        return text

    def setUp(self):
        super().setUp()
        self.commit("chore: start")
        self.tag("v0.1.0")

    def test_sections_come_in_order_with_entries(self):
        self.commit("fix: keep the topic name (#22)")
        self.commit("feat(update): stop tgc before an update (#21)")
        self.commit("feat(desk)!: new desk format (#24)")

        text = self.notes()

        self.assertLess(text.index("## Breaking changes"), text.index("## Features"))
        self.assertLess(text.index("## Features"), text.index("## Fixes"))
        self.assertIn("- **desk:** new desk format (#24)", text)
        self.assertIn("- **update:** stop tgc before an update (#21)", text)
        self.assertIn("- keep the topic name (#22)", text)

    def test_empty_sections_are_left_out(self):
        self.commit("fix: a (#1)")

        text = self.notes()

        self.assertNotIn("## Breaking changes", text)
        self.assertNotIn("## Features", text)
        self.assertIn("## Fixes", text)

    def test_breaking_change_shows_only_under_breaking_changes(self):
        self.commit("feat!: big (#3)")

        text = self.notes()

        self.assertEqual(text.count("big (#3)"), 1)
        self.assertNotIn("## Features", text)

    def test_perf_shows_under_fixes(self):
        self.commit("perf: faster (#4)")

        text = self.notes()

        self.assertIn("## Fixes\n\n- faster (#4)", text)

    def test_other_types_do_not_show(self):
        self.commit("feat: a (#1)")
        for kind in ("docs", "refactor", "test", "build", "ci", "chore", "revert"):
            self.commit(f"{kind}: hidden-{kind} (#9)")

        text = self.notes()

        self.assertNotIn("hidden-", text)

    def test_install_section_has_both_lines(self):
        self.commit("feat: a (#1)")

        text = self.notes()

        self.assertIn(
            f"Install:\n\n```bash\ncurl -fsSL {_REPO_URL}/releases/latest/download/install.sh | bash\n```\n", text
        )
        self.assertIn(
            "Install exactly this version:\n\n```bash\n"
            f"curl -fsSL {_REPO_URL}/releases/download/v0.2.0/install.sh | bash\n```\n",
            text,
        )

    def test_install_line_of_a_test_build_names_the_test_tag(self):
        self.commit("feat: a (#1)")

        text = self.notes("--test-build")

        self.assertIn("/releases/download/v0.2.0-dev.1/install.sh", text)


if __name__ == "__main__":
    unittest.main()
