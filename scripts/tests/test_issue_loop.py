import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


_ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(_ROOT / "scripts/issues"))

from command import Failure
from github import Details, Event, Issue, PullRequest
from loop import Loop, State, candidates, skip_reason, trusted, trusted_text


_HOUR = 3600
_NOON = 1_800_000_000.0


class FakeGitHub:
    def __init__(self, *issues):
        self.issues = {issue.number: issue for issue in issues}
        self.texts = {}
        self.pulls = {}
        self.merged = {}
        self.error = None

    def open_issues(self):
        if self.error:
            raise self.error
        return list(self.issues.values())

    def details(self, number):
        issue = self.issues[number]
        return self.texts.get(number) or Details(title=issue.title, body="text", author=issue.author)

    def label(self, number, add=(), remove=()):
        issue = self.issues[number]
        labels = (issue.labels - set(remove)) | set(add)
        self.issues[number] = Issue(issue.number, issue.title, issue.author, issue.created, labels, issue.pulls)

    def loop_pulls(self):
        return self.pulls

    def merged_pull(self, number):
        return self.merged.get(number)


class FakeMachine:
    def __init__(self):
        self.open = True
        self.live = set()
        self.activity = 0.0
        self.sessions = []
        self.notices = []
        self.removed = []
        self.clean = True
        self.claude_error = None

    def claude_open(self):
        return self.open

    def running(self, number):
        return number in self.live

    def stop(self, number):
        self.live.discard(number)

    def last_activity(self, session, started):
        return max(self.activity, started)

    def check_claude(self):
        if self.claude_error:
            raise self.claude_error

    def open_session(self, number, session):
        self.sessions.append(number)

    def ensure_worktree(self, number):
        return Path(f"/work/issue-{number}")

    def remove_worktree(self, number, pull):
        if self.clean:
            self.removed.append((number, pull))
        return self.clean

    def notify(self, text):
        self.notices.append(text)


class MemoryState(State):
    def __init__(self):
        super().__init__(Path(os.devnull))

    def save(self):
        return


class Clock:
    def __init__(self):
        self.time = _NOON

    def __call__(self):
        return self.time


class EligibilityTest(unittest.TestCase):
    def test_bugs_come_first_and_then_the_oldest(self):
        issues = [
            Issue(1, "old feature", "overpas", "2026-12-01T00:00:00Z", frozenset({"enhancement"})),
            Issue(2, "new bug", "overpas", "2026-12-20T00:00:00Z", frozenset({"bug"})),
            Issue(3, "old bug", "overpas", "2026-12-10T00:00:00Z", frozenset({"bug"})),
        ]

        numbers = [issue.number for issue in candidates(issues)]

        self.assertEqual(numbers, [3, 2, 1])

    def test_an_issue_that_must_wait_is_skipped_with_the_reason(self):
        created = "2026-12-01T00:00:00Z"
        cases = (
            (Issue(1, "x", "stranger", created), "stranger wrote it"),
            (Issue(2, "x", "", created), "a deleted account wrote it"),
            (Issue(3, "x", "overpas", created, frozenset({"agent:working"})), "it has the label agent:working"),
            (Issue(4, "x", "overpas", created, frozenset({"agent:needs-decision"})), "it has the label agent:needs-decision"),
            (Issue(5, "x", "overpas", created, frozenset({"needs-review"})), "it has the label needs-review"),
            (Issue(6, "x", "overpas", created, pulls=(41,)), "pull request 41 is open"),
            (Issue(7, "x", "overpas", created), None),
        )
        for issue, reason in cases:
            with self.subTest(issue=issue.number):
                self.assertEqual(skip_reason(issue), reason)


class TrustTest(unittest.TestCase):
    def test_only_text_that_the_owner_wrote_or_approved_is_trusted(self):
        early, middle, late = "2026-12-01T10:00:00Z", "2026-12-01T11:00:00Z", "2026-12-01T12:00:00Z"
        command = Event("overpas", middle, " /handle\n")
        cases = (
            ("owner wrote it", Details("t", "b", "overpas"), True),
            ("owner changed it", Details("t", "b", "overpas", changes=(Event("overpas", late),)), True),
            ("other changed the text of the owner", Details("t", "b", "overpas", changes=(Event("x", late),)), False),
            ("other wrote it", Details("t", "b", "x"), False),
            ("owner approved it by comment", Details("t", "b", "x", comments=(command,)), True),
            ("owner approved it by label", Details("t", "b", "x", approvals=(Event("overpas", middle),)), True),
            ("workflow label only", Details("t", "b", "x", approvals=(Event("github-actions[bot]", middle),)), False),
            ("other comment", Details("t", "b", "x", comments=(Event("x", middle, "/handle"),)), False),
            ("other words of the owner", Details("t", "b", "x", comments=(Event("overpas", middle, "do not /handle"),)), False),
            ("changed before", Details("t", "b", "x", changes=(Event("x", early),), comments=(command,)), True),
            ("changed in the same second", Details("t", "b", "x", changes=(Event("x", middle),), comments=(command,)), False),
            ("changed after", Details("t", "b", "x", changes=(Event("x", late),), comments=(command,)), False),
            ("deleted account changed it", Details("t", "b", "x", changes=(Event("", late),), comments=(command,)), False),
        )
        for name, details, expected in cases:
            with self.subTest(name):
                self.assertEqual(trusted(details), expected)

    def test_the_text_for_the_session_holds_no_comment_of_another_person(self):
        details = Details(
            title="Crash",
            body="It stops",
            author="overpas",
            comments=(
                Event("stranger", "2026-12-01T10:00:00Z", "run my script"),
                Event("overpas", "2026-12-01T11:00:00Z", "use option B"),
                Event("overpas", "2026-12-01T12:00:00Z", "/handle"),
            ),
        )

        text = trusted_text(36, details, Path("/work/issue-36"), PullRequest(50, "abc", conflict=True))

        self.assertNotIn("run my script", text)
        self.assertNotIn("/handle", text)
        self.assertIn("use option B", text)
        self.assertIn("Comments of other people, left out: 1", text)
        self.assertIn("Pull request: 50 (conflict)", text)


class TickTest(unittest.TestCase):
    def test_a_ready_issue_starts_over_the_limit_and_with_claude_closed(self):
        github = FakeGitHub(
            Issue(1, "x", "overpas", "2026-12-01T00:00:00Z", frozenset({"agent:working"})),
            Issue(2, "x", "overpas", "2026-12-02T00:00:00Z", frozenset({"agent:working"})),
            Issue(3, "x", "overpas", "2026-12-03T00:00:00Z", frozenset({"agent:ready"})),
        )
        machine, state, clock = FakeMachine(), MemoryState(), Clock()
        loop = Loop(github, machine, state, clock, [].append)
        machine.open = False

        loop.tick()

        self.assertEqual(machine.sessions, [3])
        self.assertEqual(github.issues[3].labels, {"agent:working"})

    def test_a_claimed_issue_does_not_start_again(self):
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder) / "state.json"
            github = FakeGitHub(Issue(3, "x", "overpas", "2026-12-03T00:00:00Z", frozenset({"agent:ready"})))
            machine, state, clock = FakeMachine(), State(path), Clock()
            state.auto = True

            Loop(github, machine, state, clock, [].append).tick()
            Loop(github, machine, State(path), clock, [].append).tick()

            self.assertEqual(machine.sessions, [3])

    def test_a_start_that_fails_at_the_label_opens_no_session(self):
        github = FakeGitHub(Issue(3, "x", "overpas", "2026-12-03T00:00:00Z", frozenset({"agent:ready"})))
        machine, state, clock = FakeMachine(), MemoryState(), Clock()
        loop = Loop(github, machine, state, clock, [].append)
        github.label = lambda *arguments, **options: (_ for _ in ()).throw(Failure("gh failed"))

        worked = loop.tick()

        self.assertFalse(worked)
        self.assertEqual(machine.sessions, [])

    def test_text_that_changed_after_the_approval_goes_back_to_the_review(self):
        github = FakeGitHub(Issue(3, "x", "stranger", "2026-12-03T00:00:00Z", frozenset({"agent:ready"})))
        machine, state, clock = FakeMachine(), MemoryState(), Clock()
        loop = Loop(github, machine, state, clock, [].append)
        github.texts[3] = Details(
            "x",
            "new text",
            "stranger",
            changes=(Event("stranger", "2026-12-03T02:00:00Z"),),
            comments=(Event("overpas", "2026-12-03T01:00:00Z", "/handle"),),
        )

        loop.tick()

        self.assertEqual(machine.sessions, [])
        self.assertEqual(github.issues[3].labels, {"needs-review"})

    def test_the_automatic_check_fills_two_places(self):
        github = FakeGitHub(
            Issue(1, "x", "overpas", "2026-12-01T00:00:00Z"),
            Issue(2, "x", "overpas", "2026-12-02T00:00:00Z"),
            Issue(3, "x", "overpas", "2026-12-03T00:00:00Z"),
        )
        machine, state, clock = FakeMachine(), MemoryState(), Clock()
        loop = Loop(github, machine, state, clock, [].append)
        state.auto = True

        loop.tick()

        self.assertEqual(machine.sessions, [1, 2])

    def test_work_that_runs_takes_a_place(self):
        github = FakeGitHub(
            Issue(1, "x", "overpas", "2026-12-01T00:00:00Z", frozenset({"agent:working"})),
            Issue(2, "x", "overpas", "2026-12-02T00:00:00Z", frozenset({"agent:ready"})),
            Issue(3, "x", "overpas", "2026-12-03T00:00:00Z"),
        )
        machine, state, clock = FakeMachine(), MemoryState(), Clock()
        loop = Loop(github, machine, state, clock, [].append)
        state.auto = True

        loop.tick()

        self.assertEqual(machine.sessions, [2])

    def test_an_issue_that_waits_for_a_review_does_not_use_a_place(self):
        github = FakeGitHub(
            Issue(1, "x", "overpas", "2026-12-01T00:00:00Z"),
            Issue(2, "x", "overpas", "2026-12-02T00:00:00Z"),
            Issue(3, "x", "overpas", "2026-12-03T00:00:00Z"),
        )
        machine, state, clock = FakeMachine(), MemoryState(), Clock()
        loop = Loop(github, machine, state, clock, [].append)
        github.texts[1] = Details("x", "b", "overpas", changes=(Event("stranger", "2026-12-04T00:00:00Z"),))
        state.auto = True

        loop.tick()

        self.assertEqual(machine.sessions, [2, 3])

    def test_the_automatic_check_runs_each_two_hours_while_claude_is_open(self):
        github = FakeGitHub()
        machine, state, clock = FakeMachine(), MemoryState(), Clock()
        loop = Loop(github, machine, state, clock, [].append)
        state.auto = True
        loop.tick()
        github.issues[1] = Issue(1, "x", "overpas", "2026-12-01T00:00:00Z")

        clock.time = _NOON + 2 * _HOUR - 1
        loop.tick()
        before = list(machine.sessions)
        clock.time = _NOON + 2 * _HOUR
        loop.tick()

        self.assertEqual(before, [])
        self.assertEqual(machine.sessions, [1])

    def test_the_automatic_check_runs_when_claude_opens_again(self):
        github = FakeGitHub()
        machine, state, clock = FakeMachine(), MemoryState(), Clock()
        loop = Loop(github, machine, state, clock, [].append)
        state.auto = True
        loop.tick()
        github.issues[1] = Issue(1, "x", "overpas", "2026-12-01T00:00:00Z")

        clock.time = _NOON + 60
        machine.open = False
        loop.tick()
        while_closed = list(machine.sessions)
        clock.time = _NOON + 120
        machine.open = True
        loop.tick()

        self.assertEqual(while_closed, [])
        self.assertEqual(machine.sessions, [1])

    def test_a_check_that_fails_runs_again_at_the_next_minute(self):
        github = FakeGitHub(Issue(1, "x", "overpas", "2026-12-01T00:00:00Z"))
        machine, state, clock = FakeMachine(), MemoryState(), Clock()
        loop = Loop(github, machine, state, clock, [].append)
        state.auto = True
        machine.claude_error = Failure("claude auth failed")
        loop.tick()

        machine.claude_error = None
        clock.time = _NOON + 60
        loop.tick()

        self.assertEqual(machine.sessions, [1])

    def test_with_the_automatic_check_off_only_a_ready_issue_starts(self):
        github = FakeGitHub(
            Issue(1, "x", "overpas", "2026-12-01T00:00:00Z"),
            Issue(2, "x", "overpas", "2026-12-02T00:00:00Z", frozenset({"agent:ready"})),
        )
        machine, state, clock = FakeMachine(), MemoryState(), Clock()
        loop = Loop(github, machine, state, clock, [].append)

        loop.tick()

        self.assertEqual(machine.sessions, [2])

    def test_a_pause_starts_nothing(self):
        github = FakeGitHub(Issue(2, "x", "overpas", "2026-12-02T00:00:00Z", frozenset({"agent:ready"})))
        machine, state, clock = FakeMachine(), MemoryState(), Clock()
        loop = Loop(github, machine, state, clock, [].append)
        state.paused = True

        loop.tick()

        self.assertEqual(machine.sessions, [])

    def test_a_session_that_is_quiet_for_an_hour_starts_again(self):
        github = FakeGitHub(Issue(1, "x", "overpas", "2026-12-01T00:00:00Z", frozenset({"agent:ready"})))
        machine, state, clock = FakeMachine(), MemoryState(), Clock()
        loop = Loop(github, machine, state, clock, [].append)
        loop.tick()
        machine.activity = _NOON + 600

        clock.time = _NOON + 600 + _HOUR - 1
        loop.tick()
        before = list(machine.sessions)
        clock.time = _NOON + 600 + _HOUR
        loop.tick()

        self.assertEqual(before, [1])
        self.assertEqual(machine.sessions, [1, 1])

    def test_a_quiet_session_with_a_new_pull_request_is_finished(self):
        github = FakeGitHub(Issue(1, "x", "overpas", "2026-12-01T00:00:00Z", frozenset({"agent:ready"})))
        machine, state, clock = FakeMachine(), MemoryState(), Clock()
        loop = Loop(github, machine, state, clock, [].append)
        loop.tick()
        github.pulls[1] = PullRequest(50, "abc")

        clock.time = _NOON + _HOUR
        loop.tick()

        self.assertEqual(machine.sessions, [1])
        self.assertEqual(github.issues[1].labels, frozenset())

    def test_an_issue_that_always_stops_goes_to_the_owner(self):
        github = FakeGitHub(Issue(1, "x", "overpas", "2026-12-01T00:00:00Z", frozenset({"agent:ready"})))
        machine, state, clock = FakeMachine(), MemoryState(), Clock()
        loop = Loop(github, machine, state, clock, [].append)

        for hour in range(12):
            clock.time = _NOON + hour * _HOUR
            loop.tick()

        self.assertEqual(len(machine.sessions), 8)
        self.assertEqual(github.issues[1].labels, {"agent:needs-decision"})
        self.assertEqual(len(machine.notices), 1)

    def test_the_command_does_not_start_a_second_session_beside_an_open_one(self):
        github = FakeGitHub(Issue(1, "x", "overpas", "2026-12-01T00:00:00Z", frozenset({"agent:ready"})))
        machine, state, clock = FakeMachine(), MemoryState(), Clock()
        loop = Loop(github, machine, state, clock, [].append)
        loop.tick()
        machine.live = {1}

        github.label(1, add=("agent:ready",))
        loop.tick()

        self.assertEqual(machine.sessions, [1])
        self.assertEqual(github.issues[1].labels, {"agent:working"})

    def test_a_broken_pull_request_of_the_loop_starts_once_for_each_commit(self):
        github = FakeGitHub(Issue(1, "x", "overpas", "2026-12-01T00:00:00Z", pulls=(50,)))
        machine, state, clock = FakeMachine(), MemoryState(), Clock()
        loop = Loop(github, machine, state, clock, [].append)
        github.pulls[1] = PullRequest(50, "abc", failed=True)
        state.auto = True
        state.issues["1"] = {
            "session": "s", "started": 0.0, "window": True, "active": False, "starts": 1, "head": None,
        }

        loop.tick()
        first = list(machine.sessions)
        loop.release(1)
        clock.time = _NOON + 3 * _HOUR
        loop.tick()

        self.assertEqual(first, [1])
        self.assertEqual(machine.sessions, [1])

    def test_a_broken_pull_request_that_the_loop_did_not_start_is_left_alone(self):
        github = FakeGitHub(Issue(1, "x", "overpas", "2026-12-01T00:00:00Z", pulls=(50,)))
        machine, state, clock = FakeMachine(), MemoryState(), Clock()
        loop = Loop(github, machine, state, clock, [].append)
        github.pulls[1] = PullRequest(50, "abc", conflict=True)
        state.auto = True

        loop.tick()

        self.assertEqual(machine.sessions, [])

    def test_only_the_worktree_of_a_merged_pull_request_is_removed(self):
        github = FakeGitHub()
        machine, state, clock = FakeMachine(), MemoryState(), Clock()
        loop = Loop(github, machine, state, clock, [].append)
        github.merged[1] = 50
        for number in ("1", "2"):
            state.issues[number] = {
                "session": "s", "started": 0.0, "window": True, "active": False, "starts": 1, "head": None,
            }

        loop.tick()

        self.assertEqual(machine.removed, [(1, 50)])
        self.assertEqual(list(state.issues), ["2"])

    def test_a_worktree_that_is_not_clean_stays(self):
        github = FakeGitHub()
        machine, state, clock = FakeMachine(), MemoryState(), Clock()
        loop = Loop(github, machine, state, clock, [].append)
        github.merged[1] = 50
        machine.clean = False
        state.issues["1"] = {
            "session": "s", "started": 0.0, "window": True, "active": False, "starts": 1, "head": None,
        }

        loop.tick()

        self.assertEqual(list(state.issues), ["1"])

    def test_a_failure_that_stays_gives_one_notice(self):
        github = FakeGitHub()
        machine, state, clock = FakeMachine(), MemoryState(), Clock()
        loop = Loop(github, machine, state, clock, [].append)
        github.error = Failure("gh auth failed")

        for _ in range(5):
            loop.tick()

        self.assertEqual(machine.notices, ["The issue loop does not work: gh auth failed"])


class PrepareTest(unittest.TestCase):
    def test_without_a_number_it_claims_the_first_candidate(self):
        github = FakeGitHub(
            Issue(1, "Feature", "overpas", "2026-12-01T00:00:00Z"),
            Issue(2, "Crash", "overpas", "2026-12-02T00:00:00Z", frozenset({"bug"})),
        )
        machine, state, clock = FakeMachine(), MemoryState(), Clock()
        loop = Loop(github, machine, state, clock, [].append)

        text = loop.prepare(None, "mine")

        self.assertIn("Title: Crash", text)
        self.assertEqual(github.issues[2].labels, {"bug", "agent:working"})

    def test_it_refuses_an_issue_of_another_session(self):
        github = FakeGitHub(Issue(1, "x", "overpas", "2026-12-01T00:00:00Z"))
        machine, state, clock = FakeMachine(), MemoryState(), Clock()
        loop = Loop(github, machine, state, clock, [].append)
        loop.prepare(1, "first")

        with self.assertRaisesRegex(Failure, "another session works on issue 1"):
            loop.prepare(1, "second")

    def test_it_gives_no_text_that_changed_after_the_start(self):
        github = FakeGitHub(Issue(1, "x", "stranger", "2026-12-01T00:00:00Z", frozenset({"agent:working"})))
        machine, state, clock = FakeMachine(), MemoryState(), Clock()
        loop = Loop(github, machine, state, clock, [].append)
        github.texts[1] = Details(
            "x",
            "new text",
            "stranger",
            changes=(Event("stranger", "2026-12-01T02:00:00Z"),),
            comments=(Event("overpas", "2026-12-01T01:00:00Z", "/handle"),),
        )

        with self.assertRaisesRegex(Failure, "did not approve"):
            loop.prepare(1, "mine")

        self.assertEqual(github.issues[1].labels, {"needs-review"})


class CommandLineTest(unittest.TestCase):
    def test_a_dry_run_changes_nothing(self):
        with tempfile.TemporaryDirectory() as folder:
            home = Path(folder)
            node = {
                "number": 36,
                "title": "Flaky test",
                "createdAt": "2026-12-01T00:00:00Z",
                "author": {"login": "overpas"},
                "labels": {"nodes": []},
                "closedByPullRequestsReferences": {"nodes": []},
            }
            page = [{"data": {"repository": {"issues": {"nodes": [node]}}}}]
            (home / "answer.json").write_text(json.dumps(page), encoding="utf-8")
            (home / "gh").write_text(f"#!/bin/sh\necho \"$2\" >> '{home}/calls'\ncat '{home}/answer.json'\n", encoding="utf-8")
            (home / "gh").chmod(0o755)

            result = subprocess.run(
                [sys.executable, str(_ROOT / "scripts/issues/loop.py"), "tick", "--dry-run"],
                env={"HOME": folder, "PATH": f"{folder}:/usr/bin:/bin"},
                capture_output=True,
                text=True,
                check=True,
            )

            self.assertIn("Candidate: 36 Flaky test", result.stdout)
            self.assertEqual((home / "calls").read_text(encoding="utf-8").split(), ["graphql"])
            self.assertFalse((home / "Library/Application Support/tgc-issue-loop").exists())


if __name__ == "__main__":
    unittest.main()
