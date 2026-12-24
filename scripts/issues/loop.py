#!/usr/bin/env python3
from __future__ import annotations

import argparse
import contextlib
import fcntl
import json
import os
import sys
import time
import traceback
import uuid
from pathlib import Path
from typing import Callable, Iterator

from command import Failure
from github import DECISION, HANDLE, OWNER, READY, REVIEW, WORKING, Details, GitHub, Issue, PullRequest, branch
from machine import LaunchAgent, Machine, main_checkout


LIMIT = 2
CHECK_INTERVAL = 2 * 3600
STALLED_AFTER = 3600
MAX_STARTS = 8
FAILURES_BEFORE_NOTICE = 3
FOLDER = Path.home() / "Library/Application Support/tgc-issue-loop"
LOG = Path.home() / "Library/Logs/tgc-issue-loop.log"
PROJECTS = Path.home() / ".claude/projects"


def approved_at(details: Details) -> str:
    comments = [event.created for event in details.comments if event.author == OWNER and event.body.strip() == HANDLE]
    labels = [event.created for event in details.approvals if event.author == OWNER]
    return max(comments + labels, default="")


def trusted(details: Details) -> bool:
    approved = approved_at(details)
    if details.author != OWNER and not approved:
        return False
    return all(change.created < approved for change in details.changes if change.author != OWNER)


def skip_reason(issue: Issue) -> str | None:
    if issue.author != OWNER:
        return f"{issue.author or 'a deleted account'} wrote it"
    held = [label for label in (READY, WORKING, DECISION, REVIEW) if label in issue.labels]
    if held:
        return f"it has the label {held[0]}"
    if issue.pulls:
        return f"pull request {issue.pulls[0]} is open"
    return None


def candidates(issues: list[Issue]) -> list[Issue]:
    eligible = [issue for issue in issues if skip_reason(issue) is None]
    return sorted(eligible, key=lambda issue: ("bug" not in issue.labels, issue.created, issue.number))


def trusted_text(number: int, details: Details, worktree: Path, pull: PullRequest | None) -> str:
    comments = [event for event in details.comments if event.author == OWNER and event.body.strip() != HANDLE]
    others = sum(event.author != OWNER for event in details.comments)
    state = "none"
    if pull:
        problems = [name for name, present in (("conflict", pull.conflict), ("failed checks", pull.failed)) if present]
        state = f"{pull.number} ({', '.join(problems) or 'no conflict and no failed checks'})"
    return "\n".join(
        [
            f"Issue: {number}",
            f"Title: {details.title}",
            f"Branch: {branch(number)}",
            f"Worktree: {worktree}",
            f"Pull request: {state}",
            f"Comments of other people, left out: {others}",
            "",
            "## Issue text",
            "",
            details.body,
            *(f"\n## Comment of the owner, {event.created}\n\n{event.body}" for event in comments),
        ]
    )


class State:
    def __init__(self, path: Path) -> None:
        self.path = path
        self.paused = False
        self.auto = False
        self.claude_open = False
        self.checked = 0.0
        self.failures = 0
        self.issues: dict[str, dict] = {}
        if path.is_file():
            self.__dict__.update(json.loads(path.read_text(encoding="utf-8")))

    def save(self) -> None:
        values = {name: value for name, value in self.__dict__.items() if name != "path"}
        self.path.parent.mkdir(parents=True, exist_ok=True)
        temporary = self.path.with_suffix(".tmp")
        temporary.write_text(json.dumps(values, indent=2) + "\n", encoding="utf-8")
        os.replace(temporary, self.path)


class Loop:
    def __init__(self, github, machine, state: State, now: Callable[[], float], log: Callable[[str], None]) -> None:
        self.github = github
        self.machine = machine
        self.state = state
        self.now = now
        self.log = log
        self.started: set[int] = set()

    def tick(self) -> bool:
        if self.state.paused:
            return True
        try:
            self.work()
        except Exception as error:
            self.log(f"failed: {error}" if isinstance(error, Failure) else traceback.format_exc())
            self.state.failures += 1
            self.state.save()
            if self.state.failures == FAILURES_BEFORE_NOTICE:
                self.machine.notify(f"The issue loop does not work: {error}")
            return False
        self.state.failures = 0
        self.state.save()
        return True

    def work(self) -> None:
        self.started.clear()
        is_open = self.machine.claude_open()
        if is_open and not self.state.claude_open:
            self.state.checked = 0.0
        self.state.claude_open = is_open
        issues = self.github.open_issues()
        for issue in issues:
            if READY in issue.labels:
                self.start_ready(issue)
            elif WORKING in issue.labels:
                self.tend(issue.number)
        self.clean({issue.number for issue in issues})
        if self.state.auto and is_open and self.now() - self.state.checked >= CHECK_INTERVAL:
            self.check()
            self.state.checked = self.now()

    def entry(self, number: int) -> dict:
        return self.state.issues.get(str(number), {})

    def idle(self, entry: dict) -> float:
        return self.now() - self.machine.last_activity(entry["session"], entry["started"])

    def in_work(self, number: int) -> bool:
        entry = self.entry(number)
        if not entry.get("active"):
            return False
        return self.machine.running(number) or (not entry["window"] and self.idle(entry) < STALLED_AFTER)

    def start_ready(self, issue: Issue) -> None:
        if WORKING in issue.labels and self.in_work(issue.number):
            self.github.label(issue.number, remove=(READY,))
            self.log(f"issue {issue.number}: its session is still open, so {HANDLE} starts no other")
            return
        self.start(issue.number, fresh=True)

    def tend(self, number: int) -> None:
        entry = self.entry(number)
        if not entry.get("active") or not entry["window"] or self.idle(entry) < STALLED_AFTER:
            return
        pull = self.github.loop_pulls().get(number)
        if pull and pull.head != entry["head"]:
            self.release(number)
            return
        self.log(f"issue {number}: the session stopped before the end")
        self.start(number)

    def check(self) -> None:
        issues = {issue.number: issue for issue in self.github.open_issues()}
        working = {number for number, issue in issues.items() if WORKING in issue.labels} | self.started
        waiting = [number for number in self.broken(issues) if number not in working]
        waiting += [issue.number for issue in candidates(list(issues.values())) if issue.number not in working]
        places = LIMIT - len(working)
        for number in waiting:
            if places <= 0:
                return
            if self.start(number):
                places -= 1

    def broken(self, issues: dict[int, Issue]) -> list[int]:
        numbers = []
        for number, pull in sorted(self.github.loop_pulls().items()):
            entry = self.entry(number)
            if not (pull.conflict or pull.failed) or number not in issues or not entry:
                continue
            if issues[number].labels & {READY, DECISION, REVIEW} or entry["head"] == pull.head:
                continue
            if self.idle(entry) >= STALLED_AFTER:
                numbers.append(number)
        return numbers

    def start(self, number: int, fresh: bool = False) -> bool:
        details = self.github.details(number)
        if not trusted(details):
            self.hold(number)
            return False
        starts = 0 if fresh else self.entry(number).get("starts", 0)
        if starts >= MAX_STARTS:
            self.release(number, decision=True)
            self.machine.notify(f"Issue {number} stopped {starts} times. Comment {HANDLE} to try again.")
            return False
        self.machine.check_claude()
        self.machine.stop(number)
        session = str(uuid.uuid4())
        self.claim(number, session, window=True, starts=starts + 1)
        self.machine.open_session(number, session)
        self.log(f"issue {number}: started session {session}")
        return True

    def claim(self, number: int, session: str, window: bool, starts: int) -> None:
        pull = self.github.loop_pulls().get(number)
        self.state.issues[str(number)] = {
            "session": session,
            "started": self.now(),
            "window": window,
            "active": True,
            "starts": starts,
            "head": pull.head if pull else None,
        }
        self.state.save()
        self.github.label(number, add=(WORKING,), remove=(READY, DECISION, REVIEW))
        self.started.add(number)

    def hold(self, number: int) -> None:
        self.github.label(number, add=(REVIEW,), remove=(READY, WORKING))
        self.entry(number).update(active=False)
        self.state.save()
        self.log(f"issue {number}: the owner did not approve its present text, so it waits for a review")

    def release(self, number: int, decision: bool = False) -> None:
        self.github.label(number, add=(DECISION,) if decision else (), remove=(READY, WORKING))
        self.entry(number).update(active=False)
        self.state.save()
        self.log(f"issue {number}: the work ended{' and waits for the owner' if decision else ''}")

    def clean(self, open_numbers: set[int]) -> None:
        for key, entry in list(self.state.issues.items()):
            number = int(key)
            if number in open_numbers or self.now() - entry.get("cleaned", 0.0) < CHECK_INTERVAL:
                continue
            entry["cleaned"] = self.now()
            if self.machine.running(number) or self.idle(entry) < STALLED_AFTER:
                continue
            pull = self.github.merged_pull(number)
            if pull is None:
                continue
            if self.machine.remove_worktree(number, pull):
                del self.state.issues[key]
                self.log(f"issue {number}: removed the worktree of the merged pull request {pull}")
            else:
                self.log(f"issue {number}: kept the worktree, because it holds work that is not merged")

    def prepare(self, number: int | None, session: str) -> str:
        issues = {issue.number: issue for issue in self.github.open_issues()}
        if number is None:
            number = next((issue.number for issue in candidates(list(issues.values()))), None)
        if number is None:
            raise Failure("no issue is eligible")
        if number not in issues:
            raise Failure(f"issue {number} is not open")
        own = self.entry(number).get("session") == session
        if not own and self.in_work(number):
            raise Failure(f"another session works on issue {number}")
        details = self.github.details(number)
        if not trusted(details):
            self.hold(number)
            raise Failure(f"the owner did not approve the present text of issue {number}")
        if not own:
            self.claim(number, session, window=False, starts=1)
        worktree = self.machine.ensure_worktree(number)
        return trusted_text(number, details, worktree, self.github.loop_pulls().get(number))

    def plan(self) -> str:
        issues = self.github.open_issues()
        ready = [issue.number for issue in issues if READY in issue.labels]
        lines = [f"Automatic check: {'on' if self.state.auto else 'off'}. Paused: {'yes' if self.state.paused else 'no'}."]
        lines += [f"Start now: {number}{'' if trusted(self.github.details(number)) else ' (waits for a review)'}" for number in ready]
        lines += [f"Candidate: {issue.number} {issue.title}" for issue in candidates(issues)]
        lines += [f"Skip: {issue.number}, because {skip_reason(issue)}" for issue in issues if skip_reason(issue) and issue.number not in ready]
        return "\n".join(lines)


@contextlib.contextmanager
def locked(folder: Path) -> Iterator[None]:
    folder.mkdir(parents=True, exist_ok=True)
    with open(folder / "lock", "w", encoding="utf-8") as handle:
        fcntl.flock(handle, fcntl.LOCK_EX)
        yield


def write_log(message: str) -> None:
    LOG.parent.mkdir(parents=True, exist_ok=True)
    with open(LOG, "a", encoding="utf-8") as handle:
        handle.write(f"{time.strftime('%Y-%m-%d %H:%M:%S')} {message}\n")


def parse(argv: list[str] | None) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Start a visible Claude session for each GitHub issue that is ready.")
    commands = parser.add_subparsers(dest="command", required=True)
    commands.add_parser("tick", help="do one check").add_argument("--dry-run", action="store_true", help="show the plan and change nothing")
    commands.add_parser("prepare", help="claim an issue and print its trusted text").add_argument("number", type=int, nargs="?")
    done = commands.add_parser("done", help="end the work on an issue")
    done.add_argument("number", type=int)
    done.add_argument("--needs-decision", action="store_true", help="the issue waits for the owner")
    commands.add_parser("install", help="turn on the check of each minute")
    commands.add_parser("uninstall", help="turn it off and remove it")
    commands.add_parser("pause", help="start nothing until resume")
    commands.add_parser("resume", help="end the pause")
    commands.add_parser("auto", help="the automatic check at the first open Claude and each 2 hours").add_argument("switch", choices=("on", "off"))
    return parser.parse_args(argv)


def execute(arguments: argparse.Namespace) -> int:
    root = main_checkout()
    agent = LaunchAgent(root, LOG)
    if arguments.command == "install":
        agent.install()
        return 0
    if arguments.command == "uninstall":
        agent.uninstall()
        return 0
    if arguments.command == "tick" and arguments.dry_run:
        print(Loop(GitHub(), Machine(root, FOLDER, PROJECTS), State(FOLDER / "state.json"), time.time, print).plan())
        return 0
    with locked(FOLDER):
        state = State(FOLDER / "state.json")
        loop = Loop(GitHub(), Machine(root, FOLDER, PROJECTS), state, time.time, write_log)
        if arguments.command == "tick":
            return 0 if loop.tick() else 1
        if arguments.command == "prepare":
            session = os.environ.get("CLAUDE_CODE_SESSION_ID")
            if not session:
                raise Failure("prepare runs only in a Claude Code session")
            print(loop.prepare(arguments.number, session))
        elif arguments.command == "done":
            loop.release(arguments.number, decision=arguments.needs_decision)
        elif arguments.command == "auto":
            state.auto, state.checked = arguments.switch == "on", 0.0
            state.save()
        else:
            state.paused = arguments.command == "pause"
            state.save()
    return 0


def main(argv: list[str] | None = None) -> int:
    try:
        return execute(parse(argv))
    except Failure as error:
        print(error, file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
