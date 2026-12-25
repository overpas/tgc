#!/usr/bin/env python3
from __future__ import annotations

import argparse
import datetime
import json
import os
import re
import subprocess
import sys
from dataclasses import dataclass
from pathlib import Path


CONFIG = ".agent-kit/config.json"
CHANGELOG = "CHANGELOG.md"
CHANGELOG_TITLE = "# Changelog"
CHANGELOG_MODES = ("github", "file")
TYPES = ("feat", "fix", "perf", "refactor", "docs", "test", "build", "ci", "chore", "revert")
FEATURE, FIX, PERF, REVERT = "feat", "fix", "perf", "revert"
RELEASE_TYPES = (FEATURE, FIX, PERF)
FORMAT = "<type>[(<scope>)][!]: <description>"
TITLE = re.compile(
    r"(?P<type>" + "|".join(TYPES) + r")(?:\((?P<scope>[a-z0-9]+(?:[-._/][a-z0-9]+)*)\))?(?P<bang>!)?: (?P<description>\S.*)"
)
GIT_REVERT = re.compile(r'(?:Revert|Reapply) "(?P<title>.+)"(?: \(#\d+\))?')
REAPPLY = "Reapply "
GIT_MESSAGE = re.compile(r"Merge (?:branch|branches|remote-tracking branch|pull request|tag|commit) |(?:fixup|squash|amend)! ")
PULL_REQUEST = re.compile(r" \(#(\d+)\)$")
REVERTED_COMMIT = re.compile(r"\bThis reverts commit ([0-9a-f]{7,40})")
REVERTED_PULL_REQUEST = re.compile(r"^Reverts (?:[\w.-]+/[\w.-]+)?#(\d+)", re.MULTILINE)
BREAKING = re.compile(r"BREAKING[ -]CHANGE: ?(.*)")
FOOTER = re.compile(r"[A-Za-z][A-Za-z-]*(?:: | #)")
VERSION = re.compile(r"(\d+)\.(\d+)\.(\d+)")
STABLE_TAG = re.compile("v" + VERSION.pattern)
TEST_SUFFIX = "-dev."
FIELD, RECORD = "\x1f", "\x1e"

Version = tuple[int, int, int]


class Error(Exception):
    pass


@dataclass(frozen=True)
class Commit:
    sha: str
    title: str
    type: str
    scope: str
    description: str
    breaking: bool
    breaking_text: str
    body: str

    @property
    def pull_request(self) -> str | None:
        match = PULL_REQUEST.search(self.title)
        return match[1] if match else None


def report(kind: str, message: str) -> None:
    prefix = f"::{kind}::" if os.environ.get("GITHUB_ACTIONS") else f"{kind}: "
    print(f"{prefix}{message}")


def git(root: Path, *arguments: str, text: str | None = None) -> str:
    completed = subprocess.run(["git", "-C", str(root), *arguments], capture_output=True, text=True, input=text)
    if completed.returncode != 0:
        output = "\n".join(part.strip() for part in (completed.stdout, completed.stderr) if part.strip())
        raise Error(f"git {arguments[0]} failed: {output}")
    return completed.stdout


def load_config(root: Path) -> dict:
    path = root / CONFIG
    if not path.is_file():
        return {}
    try:
        return json.loads(path.read_text(encoding="utf-8"))
    except ValueError as error:
        raise Error(f"{CONFIG} is not valid JSON: {error}") from error


def changelog_mode(config: dict) -> str:
    mode = config.get("release", {}).get("changelog", "file")
    if mode not in CHANGELOG_MODES:
        raise Error(f"{CONFIG}: release.changelog must be one of {', '.join(CHANGELOG_MODES)}")
    return mode


def valid_title(title: str) -> bool:
    return bool(TITLE.fullmatch(title) or GIT_REVERT.fullmatch(title))


def format_problem(what: str, title: str) -> str:
    return (
        f"The {what} is not in the Conventional Commits format: {title!r}. Format: {FORMAT}. "
        f"Permitted types: {', '.join(TYPES)}. The scope is lowercase words joined by hyphens. "
        "A ! before the colon marks a breaking change."
    )


def check_title() -> int:
    title = os.environ.get("PR_TITLE", "")
    if valid_title(title):
        return 0
    raise Error(format_problem("pull request title", title))


def check_message(root: Path, path: Path) -> int:
    if load_config(root).get("commits", {}).get("conventional") is not True:
        return 0
    lines = path.read_text(encoding="utf-8", errors="replace").splitlines()
    title = next((line.strip() for line in lines if line.strip() and not line.startswith("#")), "")
    if not title or GIT_MESSAGE.match(title) or valid_title(title):
        return 0
    raise Error(format_problem("commit message", title))


def breaking_text(body: str) -> str | None:
    picked: list[str] | None = None
    for line in body.splitlines():
        match = BREAKING.match(line)
        if match:
            picked = [*(picked or []), match[1].strip()]
        elif picked is not None:
            if not line.strip() or FOOTER.match(line):
                break
            picked.append(line.strip())
    return None if picked is None else " ".join(part for part in picked if part)


def parse_commit(sha: str, title: str, body: str) -> Commit | None:
    text = breaking_text(body)
    reverted = GIT_REVERT.fullmatch(title)
    if reverted:
        return Commit(sha, title, REVERT, "", reverted["title"], text is not None, text or "", body)
    match = TITLE.fullmatch(title)
    if not match:
        return None
    breaking = bool(match["bang"]) or text is not None
    return Commit(sha, title, match["type"], match["scope"] or "", match["description"], breaking, text or "", body)


def read_commits(root: Path, base_tag: str | None) -> tuple[list[Commit], list[str]]:
    revision = f"{base_tag}..HEAD" if base_tag else "HEAD"
    log = git(root, "log", "--first-parent", f"--format=%H{FIELD}%s{FIELD}%b{RECORD}", revision)
    commits, skipped = [], []
    for record in log.split(RECORD):
        if not record.strip():
            continue
        sha, title, body = record.strip("\n").split(FIELD, 2)
        commit = parse_commit(sha, title.strip(), body)
        if commit:
            commits.append(commit)
        else:
            skipped.append(f"{sha[:8]} {title}")
    return commits, skipped


def bare(title: str) -> str:
    return PULL_REQUEST.sub("", title)


def revert_targets(revert: Commit, older: list[Commit]) -> tuple[list[Commit], bool]:
    shas = REVERTED_COMMIT.findall(revert.body)
    numbers = REVERTED_PULL_REQUEST.findall(revert.body)
    if shas or numbers:
        found = [[commit for commit in older if commit.sha.startswith(sha)] for sha in shas]
        found += [[commit for commit in older if commit.pull_request == number] for number in numbers]
        return [commit for group in found for commit in group], all(found)
    title = bare(revert.description)
    match = next((commit for commit in older if bare(commit.title) == title), None)
    return ([match], True) if match else ([], False)


def without_reverted(commits: list[Commit]) -> list[Commit]:
    cancelled: set[str] = set()
    for index, commit in enumerate(commits):
        if commit.type != REVERT or commit.sha in cancelled:
            continue
        targets, complete = revert_targets(commit, commits[index + 1:])
        cancelled.update(target.sha for target in targets)
        if complete:
            cancelled.add(commit.sha)
    return [restored(commit) for commit in commits if commit.sha not in cancelled]


def restored(commit: Commit) -> Commit:
    if not commit.title.startswith(REAPPLY):
        return commit
    return parse_commit(commit.sha, commit.description, commit.body) or commit


def reverts_a_release(commit: Commit) -> bool:
    if commit.type != REVERT:
        return False
    original = TITLE.fullmatch(commit.description)
    return original is None or original["type"] in RELEASE_TYPES or bool(original["bang"])


def parse_version(match: re.Match[str]) -> Version:
    major, minor, patch = (int(part) for part in match.groups())
    return major, minor, patch


def format_version(version: Version) -> str:
    return ".".join(str(part) for part in version)


def last_stable(tags: list[str]) -> tuple[str | None, Version]:
    stable = [(parse_version(match), tag) for tag in tags if (match := STABLE_TAG.fullmatch(tag))]
    if not stable:
        return None, (0, 0, 0)
    version, tag = max(stable)
    return tag, version


def bump(base: Version, commits: list[Commit]) -> Version | None:
    major, minor, patch = base
    if any(commit.breaking for commit in commits):
        return (major + 1, 0, 0) if major >= 1 else (major, minor + 1, 0)
    if any(commit.type == FEATURE for commit in commits):
        return major, minor + 1, 0
    if any(commit.type in (FIX, PERF) or reverts_a_release(commit) for commit in commits):
        return major, minor, patch + 1
    return None


def choose_version(base: Version, computed: Version | None, requested: str) -> Version:
    if requested:
        match = VERSION.fullmatch(requested)
        if not match:
            raise Error(f"The version {requested!r} is not in the form X.Y.Z.")
        version = parse_version(match)
        if version <= base:
            raise Error(f"The version {requested} is not higher than the last stable version {format_version(base)}.")
        return version
    if computed is None:
        raise Error("There is nothing to release: no commit since the last stable tag gives a new version.")
    return computed


def next_test_number(tags: list[str], version: Version) -> int:
    pattern = re.compile(rf"v{re.escape(format_version(version) + TEST_SUFFIX)}(\d+)")
    return max((int(match[1]) for tag in tags if (match := pattern.fullmatch(tag))), default=0) + 1


def entry(commit: Commit) -> str:
    scope = f"**{commit.scope}:** " if commit.scope else ""
    detail = f"\n  {commit.breaking_text}" if commit.breaking_text else ""
    return f"- {scope}{commit.description}{detail}"


def render_notes(commits: list[Commit], heading: str) -> str:
    plain = [commit for commit in commits if not commit.breaking]
    sections = (
        ("Breaking changes", [commit for commit in commits if commit.breaking]),
        ("Features", [commit for commit in plain if commit.type == FEATURE]),
        ("Fixes", [commit for commit in plain if commit.type == FIX]),
        ("Performance", [commit for commit in plain if commit.type == PERF]),
        ("Reverts", [commit for commit in plain if reverts_a_release(commit)]),
    )
    return "\n".join(f"{heading} {title}\n\n" + "\n".join(map(entry, items)) + "\n" for title, items in sections if items)


@dataclass(frozen=True)
class Plan:
    version: str
    tag: str
    commits: list[Commit]
    skipped: list[str]


def make_plan(root: Path, requested: str, test_build: bool) -> Plan:
    if git(root, "rev-parse", "--is-shallow-repository").strip() == "true":
        raise Error("The clone is shallow, so the last version is not known. Fetch the full history with its tags.")
    tags = git(root, "tag", "--list").split()
    base_tag, base = last_stable(tags)
    commits, skipped = read_commits(root, base_tag)
    commits = without_reverted(commits)
    version = choose_version(base, bump(base, commits), requested)
    name = format_version(version)
    if test_build:
        name += f"{TEST_SUFFIX}{next_test_number(tags, version)}"
    return Plan(name, f"v{name}", commits, skipped)


def report_skipped(plan: Plan) -> None:
    for line in plan.skipped:
        report("warning", f"not in the format, so not in the version and the notes: {line}")


def require_base(config: dict, branch: str) -> None:
    base = config.get("baseBranch", "main")
    if branch != base:
        raise Error(f"A release runs on {base} only, and this one is on {branch}.")


def plan_command(root: Path, arguments: argparse.Namespace) -> int:
    config = load_config(root)
    if arguments.branch:
        require_base(config, arguments.branch)
    plan = make_plan(root, arguments.version, arguments.test_build)
    report_skipped(plan)
    values = {
        "version": plan.version,
        "tag": plan.tag,
        "prerelease": str(arguments.test_build).lower(),
        "changelog": changelog_mode(config),
    }
    output = "".join(f"{key}={value}\n" for key, value in values.items())
    print(output, end="")
    notes = render_notes(plan.commits, "##")
    if arguments.github_output:
        with open(arguments.github_output, "a", encoding="utf-8") as handle:
            handle.write(output)
    if arguments.notes:
        Path(arguments.notes).write_text(notes, encoding="utf-8")
    else:
        print(f"\n{notes}", end="")
    return 0


def prepare(root: Path, config: dict, version: str) -> None:
    command = config.get("release", {}).get("prepare")
    if not command:
        return
    head = command[0]
    if "/" in head and not os.path.isabs(head):
        head = str(root / head)
    try:
        completed = subprocess.run([head, *command[1:], version], cwd=root, capture_output=True, text=True)
    except OSError as error:
        raise Error(f"release.prepare did not start: {error}") from error
    if completed.returncode != 0:
        raise Error(f"release.prepare failed, and its changes can be in the tree: {(completed.stdout + completed.stderr).strip()}")


def prepare_command(root: Path, arguments: argparse.Namespace) -> int:
    if not arguments.version:
        raise Error("prepare needs a version.")
    prepare(root, load_config(root), arguments.version)
    return 0


def write_changelog(path: Path, section: str) -> None:
    text = path.read_text(encoding="utf-8") if path.is_file() else f"{CHANGELOG_TITLE}\n"
    first = re.search(r"^## ", text, re.MULTILINE)
    if first:
        text = f"{text[:first.start()]}{section}\n{text[first.start():]}"
    else:
        text = f"{text.rstrip()}\n\n{section}"
    path.write_text(text, encoding="utf-8")


def tag_command(root: Path, arguments: argparse.Namespace) -> int:
    config = load_config(root)
    mode = changelog_mode(config)
    require_base(config, git(root, "rev-parse", "--abbrev-ref", "HEAD").strip())
    if git(root, "status", "--porcelain").strip():
        raise Error("The checkout has uncommitted changes.")
    plan = make_plan(root, arguments.version, False)
    report_skipped(plan)
    notes = render_notes(plan.commits, "##")
    print(f"{plan.tag}\n\n{notes}", end="")
    if arguments.dry_run:
        return 0
    prepare(root, config, plan.version)
    if mode == "file":
        section = f"## {plan.tag} ({datetime.date.today().isoformat()})\n\n{render_notes(plan.commits, '###')}"
        write_changelog(root / CHANGELOG, section)
    git(root, "add", "--all")
    if git(root, "status", "--porcelain").strip():
        git(root, "commit", "--quiet", "--message", f"chore(release): {plan.tag}")
    git(root, "tag", "--annotate", "--cleanup=whitespace", "--file=-", plan.tag, text=f"{plan.tag}\n\n{notes}")
    return 0


def find_root() -> Path:
    return Path(git(Path.cwd(), "rev-parse", "--show-toplevel").strip())


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Check commit messages, and make versions and release notes from them.")
    parser.add_argument("--root")
    commands = parser.add_subparsers(dest="command", required=True)
    commands.add_parser("check-title", help="check the pull request title in PR_TITLE")
    checker = commands.add_parser("check-message", help="check a commit message file, when the project uses the format")
    checker.add_argument("file")
    version = argparse.ArgumentParser(add_help=False)
    version.add_argument("--version", default=os.environ.get("RELEASE_VERSION", ""), help="a version instead of the computed one")
    planner = commands.add_parser("plan", parents=[version], help="print the next version and the release notes")
    planner.add_argument("--test-build", action="store_true")
    planner.add_argument("--branch", help="fail when this branch is not the base branch")
    planner.add_argument("--github-output")
    planner.add_argument("--notes", help="write the notes to this file instead of printing them")
    commands.add_parser("prepare", parents=[version], help="write the version into the version files of the project")
    tagger = commands.add_parser("tag", parents=[version], help="release from this checkout: changelog, commit and tag, with no push")
    tagger.add_argument("--dry-run", action="store_true")
    arguments = parser.parse_args(argv)
    try:
        root = Path(arguments.root) if arguments.root else find_root()
        if arguments.command == "check-title":
            return check_title()
        if arguments.command == "check-message":
            return check_message(root, Path(arguments.file))
        if arguments.command == "plan":
            return plan_command(root, arguments)
        if arguments.command == "prepare":
            return prepare_command(root, arguments)
        return tag_command(root, arguments)
    except Error as error:
        report("error", str(error))
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
