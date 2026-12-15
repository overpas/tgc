#!/usr/bin/env python3
from __future__ import annotations

import argparse
import os
import re
import subprocess
import sys
from dataclasses import dataclass


TYPES = ("feat", "fix", "perf", "refactor", "docs", "test", "build", "ci", "chore", "revert")
FORMAT = "<type>[(<scope>)][!]: <description>"
TITLE = re.compile(
    r"(?P<type>" + "|".join(TYPES) + r")(?:\((?P<scope>[a-z0-9]+(?:-[a-z0-9]+)*)\))?(?P<bang>!)?: (?P<description>\S.*)"
)
STABLE_TAG = re.compile(r"v(\d+)\.(\d+)\.(\d+)")
VERSION = re.compile(r"(\d+)\.(\d+)\.(\d+)")
BREAKING_LINE = re.compile(r"^BREAKING CHANGE:", re.MULTILINE)
FIELD = "\x1f"
RECORD = "\x1e"

Version = tuple[int, int, int]


class ReleaseError(Exception):
    pass


@dataclass(frozen=True)
class Commit:
    type: str
    scope: str
    description: str
    breaking: bool


def fail(message: str) -> int:
    print(f"::error::{message}")
    return 1


def check_title() -> int:
    title = os.environ.get("PR_TITLE", "")
    if TITLE.fullmatch(title):
        print(f"The title is valid: {title}")
        return 0
    return fail(
        f"The pull request title is not in the Conventional Commits format. Title: {title!r}. "
        f"Format: {FORMAT}. Permitted types: {', '.join(TYPES)}. "
        "The scope is one lowercase word, digits and hyphens permitted. "
        "A ! before the colon marks a breaking change."
    )


def git(repo: str, *args: str) -> str:
    result = subprocess.run(["git", "-C", repo, *args], capture_output=True, text=True)
    if result.returncode != 0:
        raise ReleaseError(f"git {' '.join(args)} failed: {result.stderr.strip()}")
    return result.stdout


def format_version(version: Version) -> str:
    return ".".join(str(part) for part in version)


def last_stable(tags: list[str]) -> Version:
    versions = [tuple(int(part) for part in match.groups()) for tag in tags if (match := STABLE_TAG.fullmatch(tag))]
    return max(versions, default=(0, 0, 0))


def read_commits(repo: str, base: Version, tags: list[str]) -> list[Commit]:
    revision = "HEAD"
    if f"v{format_version(base)}" in tags:
        revision = f"v{format_version(base)}..HEAD"
    log = git(repo, "log", "--first-parent", f"--format=%s{FIELD}%b{RECORD}", revision)
    commits = []
    for record in log.split(RECORD):
        if not record.strip():
            continue
        subject, _, body = record.partition(FIELD)
        match = TITLE.fullmatch(subject.strip())
        if not match:
            continue
        commits.append(
            Commit(
                type=match["type"],
                scope=match["scope"] or "",
                description=match["description"],
                breaking=bool(match["bang"]) or bool(BREAKING_LINE.search(body)),
            )
        )
    return commits


def bump(base: Version, commits: list[Commit]) -> Version | None:
    major, minor, patch = base
    if any(commit.breaking for commit in commits):
        return (major + 1, 0, 0) if major >= 1 else (major, minor + 1, 0)
    if any(commit.type == "feat" for commit in commits):
        return (major, minor + 1, 0)
    if any(commit.type in ("fix", "perf") for commit in commits):
        return (major, minor, patch + 1)
    return None


def choose_version(base: Version, computed: Version | None, requested: str) -> Version:
    if requested:
        match = VERSION.fullmatch(requested)
        if not match:
            raise ReleaseError(f"The version {requested!r} is not in the form X.Y.Z.")
        version = tuple(int(part) for part in match.groups())
        if version <= base:
            raise ReleaseError(
                f"The version {requested} is not higher than the last stable version {format_version(base)}."
            )
        return version
    if computed is None:
        raise ReleaseError("There is nothing to release: no commit since the last stable tag gives a new version.")
    return computed


def next_test_number(tags: list[str], version: Version) -> int:
    pattern = re.compile(rf"v{re.escape(format_version(version))}-dev\.(\d+)")
    numbers = [int(match.group(1)) for tag in tags if (match := pattern.fullmatch(tag))]
    return max(numbers, default=0) + 1


def entry(commit: Commit) -> str:
    scope = f"**{commit.scope}:** " if commit.scope else ""
    return f"- {scope}{commit.description}"


def render_notes(commits: list[Commit], repo_url: str, tag: str) -> str:
    sections = (
        ("Breaking changes", [c for c in commits if c.breaking]),
        ("Features", [c for c in commits if not c.breaking and c.type == "feat"]),
        ("Fixes", [c for c in commits if not c.breaking and c.type in ("fix", "perf")]),
    )
    parts = [f"## {title}\n\n" + "\n".join(entry(c) for c in items) + "\n" for title, items in sections if items]
    install_line = f"curl -fsSL {repo_url}/releases/latest/download/install.sh | bash"
    pin_line = f"curl -fsSL {repo_url}/releases/download/{tag}/install.sh | bash"
    parts.append(
        f"Install:\n\n```bash\n{install_line}\n```\n\nInstall exactly this version:\n\n```bash\n{pin_line}\n```\n"
    )
    return "\n".join(parts)


def plan(args: argparse.Namespace) -> int:
    if args.notes and not args.repo_url:
        return fail("The option --repo-url is required with --notes.")
    try:
        tags = git(args.repo, "tag", "--list").split()
        base = last_stable(tags)
        commits = read_commits(args.repo, base, tags)
        version = choose_version(base, bump(base, commits), args.version)
        tag = f"v{format_version(version)}"
        if args.test_build:
            tag += f"-dev.{next_test_number(tags, version)}"
    except ReleaseError as error:
        return fail(str(error))

    print(f"version={format_version(version)}")
    print(f"tag={tag}")
    print(f"prerelease={'true' if args.test_build else 'false'}")
    if args.github_output:
        with open(args.github_output, "a", encoding="utf-8") as output:
            output.write(f"version={format_version(version)}\ntag={tag}\nprerelease={str(args.test_build).lower()}\n")
    if args.notes:
        with open(args.notes, "w", encoding="utf-8") as notes:
            notes.write(render_notes(commits, args.repo_url, tag))
    return 0


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser()
    commands = parser.add_subparsers(dest="command", required=True)
    commands.add_parser("check-title")
    planner = commands.add_parser("plan")
    planner.add_argument("--repo", default=".")
    planner.add_argument("--test-build", action="store_true")
    planner.add_argument("--version", default=os.environ.get("RELEASE_VERSION", ""))
    planner.add_argument("--github-output")
    planner.add_argument("--notes")
    planner.add_argument("--repo-url")
    args = parser.parse_args(argv)
    if args.command == "check-title":
        return check_title()
    return plan(args)


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
