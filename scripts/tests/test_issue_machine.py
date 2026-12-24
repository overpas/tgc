import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import time
import unittest
from unittest import mock


sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "scripts/issues"))

import github
import machine


_GIT_ENV = {
    "GIT_CONFIG_GLOBAL": os.devnull,
    "GIT_CONFIG_NOSYSTEM": "1",
    "GIT_AUTHOR_NAME": "Test",
    "GIT_AUTHOR_EMAIL": "test@example.com",
    "GIT_COMMITTER_NAME": "Test",
    "GIT_COMMITTER_EMAIL": "test@example.com",
}


class PullRequestTest(unittest.TestCase):
    def test_only_a_branch_of_the_loop_in_this_repository_counts(self):
        pull = {
            "number": 50,
            "headRefName": "issue-36",
            "headRefOid": "abc",
            "author": {"login": "overpas"},
            "isCrossRepository": False,
            "mergeable": "CONFLICTING",
            "statusCheckRollup": [{"conclusion": "SUCCESS"}, {"conclusion": "FAILURE"}],
        }
        listed = [
            pull,
            {**pull, "number": 51, "headRefName": "issue-37", "isCrossRepository": True},
            {**pull, "number": 52, "headRefName": "issue-38", "author": {"login": "stranger"}},
            {**pull, "number": 53, "headRefName": "issue-39-other"},
        ]

        with mock.patch.object(github, "run", return_value=json.dumps(listed)):
            pulls = github.GitHub().loop_pulls()

        self.assertEqual(pulls, {36: github.PullRequest(50, "abc", conflict=True, failed=True)})


class WorktreeTest(unittest.TestCase):
    def test_a_merged_and_clean_worktree_is_removed(self):
        with tempfile.TemporaryDirectory() as folder, mock.patch.dict(os.environ, _GIT_ENV):
            root = Path(folder).resolve() / "tgc"
            subprocess.run(["git", "init", "-q", "-b", "main", str(root)], check=True)
            subprocess.run(["git", "-C", str(root), "commit", "-q", "--allow-empty", "-m", "first"], check=True)
            computer = machine.Machine(root, root, root)
            with mock.patch.object(machine, "URL", str(root)):
                path = computer.ensure_worktree(36)
                subprocess.run(["git", "-C", str(path), "commit", "-q", "--allow-empty", "-m", "fix"], check=True)
                subprocess.run(["git", "-C", str(path), "update-ref", "refs/pull/50/head", "HEAD"], check=True)

                removed = computer.remove_worktree(36, 50)

            self.assertTrue(removed)
            self.assertFalse(path.exists())

    def test_a_worktree_with_a_commit_outside_the_pull_request_stays(self):
        with tempfile.TemporaryDirectory() as folder, mock.patch.dict(os.environ, _GIT_ENV):
            root = Path(folder).resolve() / "tgc"
            subprocess.run(["git", "init", "-q", "-b", "main", str(root)], check=True)
            subprocess.run(["git", "-C", str(root), "commit", "-q", "--allow-empty", "-m", "first"], check=True)
            computer = machine.Machine(root, root, root)
            with mock.patch.object(machine, "URL", str(root)):
                path = computer.ensure_worktree(36)
                subprocess.run(["git", "-C", str(path), "update-ref", "refs/pull/50/head", "HEAD"], check=True)
                subprocess.run(["git", "-C", str(path), "commit", "-q", "--allow-empty", "-m", "fix"], check=True)

                removed = computer.remove_worktree(36, 50)

            self.assertFalse(removed)
            self.assertTrue(path.exists())

    def test_a_worktree_with_a_file_that_is_not_committed_stays(self):
        with tempfile.TemporaryDirectory() as folder, mock.patch.dict(os.environ, _GIT_ENV):
            root = Path(folder).resolve() / "tgc"
            subprocess.run(["git", "init", "-q", "-b", "main", str(root)], check=True)
            subprocess.run(["git", "-C", str(root), "commit", "-q", "--allow-empty", "-m", "first"], check=True)
            computer = machine.Machine(root, root, root)
            with mock.patch.object(machine, "URL", str(root)):
                path = computer.ensure_worktree(36)
                subprocess.run(["git", "-C", str(path), "update-ref", "refs/pull/50/head", "HEAD"], check=True)
                (path / "notes.txt").write_text("work", encoding="utf-8")

                removed = computer.remove_worktree(36, 50)

            self.assertFalse(removed)
            self.assertTrue((path / "notes.txt").exists())


class ProcessTest(unittest.TestCase):
    def test_claude_is_open_as_the_app_or_in_a_terminal_of_the_user(self):
        cases = (
            ("desktop app", "  10 ??       /Applications/Claude.app/Contents/MacOS/Claude\n", True),
            ("terminal", "  11 ttys001  /Users/me/.local/bin/claude\n", True),
            ("background session", "  12 ??       /Users/me/.local/bin/claude\n", False),
            ("window of the loop", "  13 ttys002  claude\n", False),
            ("other program", "  14 ttys003  /bin/zsh\n", False),
        )
        for name, listing, expected in cases:
            with self.subTest(name), tempfile.TemporaryDirectory() as folder:
                (Path(folder) / "issue-36.process").write_text("13 Fri Dec 25 10:00:00 2026", encoding="utf-8")
                computer = machine.Machine(Path(folder), Path(folder), Path(folder))

                with mock.patch.object(machine, "run", return_value=listing), mock.patch.object(
                    machine, "identity", return_value="13 Fri Dec 25 10:00:00 2026"
                ):
                    is_open = computer.claude_open()

                self.assertEqual(is_open, expected)

    def test_the_session_script_starts_the_skill_and_its_process_is_known(self):
        with tempfile.TemporaryDirectory() as folder:
            home = Path(folder).resolve()
            claude = home / "claude"
            claude.write_text(f"#!/bin/sh\npwd > '{home}/place'\necho \"$@\" > '{home}/arguments'\nexec sleep 60\n", encoding="utf-8")
            claude.chmod(0o755)
            computer = machine.Machine(home / "a repo", home / "a state", home)
            computer.worktree(36).mkdir(parents=True)
            with mock.patch.dict(os.environ, {"PATH": f"{home}:{os.environ['PATH']}"}):
                script = computer.session_script(36, "the-session")

            process = subprocess.Popen([str(script)])
            self.addCleanup(process.wait)
            self.addCleanup(process.kill)
            deadline = time.monotonic() + 20
            while not (home / "arguments").is_file() or not (home / "arguments").read_text(encoding="utf-8"):
                self.assertLess(time.monotonic(), deadline, "the session script did not start claude")
                time.sleep(0.02)
            running = computer.running(36)
            computer.stop(36)
            process.wait(timeout=20)

            self.assertTrue(running)
            self.assertFalse(computer.running(36))
            self.assertEqual((home / "place").read_text(encoding="utf-8").strip(), str(computer.worktree(36)))
            arguments = (home / "arguments").read_text(encoding="utf-8").strip()
            self.assertIn("--session-id the-session", arguments)
            self.assertTrue(arguments.endswith("/handle-issue 36"))

    def test_the_last_activity_includes_the_files_of_subagents(self):
        with tempfile.TemporaryDirectory() as folder:
            projects = Path(folder)
            agents = projects / "some-project/the-session/subagents"
            agents.mkdir(parents=True)
            (projects / "some-project/the-session.jsonl").touch()
            (agents / "agent-1.jsonl").touch()
            os.utime(projects / "some-project/the-session.jsonl", (2000, 2000))
            os.utime(agents / "agent-1.jsonl", (3000, 3000))

            activity = machine.Machine(projects, projects, projects).last_activity("the-session", 1000.0)

            self.assertEqual(activity, 3000)


if __name__ == "__main__":
    unittest.main()
