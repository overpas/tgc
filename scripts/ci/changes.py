#!/usr/bin/env python3
from __future__ import annotations

import argparse
import re
import subprocess
import sys


GO = "go"
SETUP = "setup"
KIT = "kit"
ALL = frozenset({GO, SETUP, KIT})
DOC = re.compile(r"\.github/ISSUE_TEMPLATE/.+|(docs/.+|(?!(AGENTS|CLAUDE)\.md$)[^/]+)\.md")
RULES = (
    (DOC, frozenset()),
    (re.compile(r"(AGENTS|CLAUDE)\.md|\.claude/(skills|agents)/.+"), frozenset({KIT})),
    (re.compile(r"\.claude/.+|\.agent-kit/.+|scripts/(?!ci/).+"), frozenset({SETUP, KIT})),
    (re.compile(r"\.github/(pull_request_template\.md|PULL_REQUEST_TEMPLATE/.+|workflows/(pr-title|release)\.yml)"), frozenset({SETUP})),
    (re.compile(r"(cmd|e2e|internal|mod)/.+|go\.(mod|sum)|install\.sh|\.golangci\.yml"), frozenset({GO})),
)
NAMES_DOCS_ONLY_AS_FIXTURES = ("scripts/tests/test_impact_analysis.py",)


def changed_files(repo: str, base: str) -> list[str]:
    command = ["git", "-C", repo, "diff", "--name-only", "--no-renames", "-z", base, "HEAD"]
    output = subprocess.run(command, check=True, capture_output=True, text=True).stdout
    return [name for name in output.split("\0") if name]


def jobs_by_place(name: str) -> frozenset[str]:
    return next((jobs for pattern, jobs in RULES if pattern.fullmatch(name)), ALL)


def readers(repo: str, name: str) -> list[str]:
    places = [":!*.md", *(f":!{path}" for path in NAMES_DOCS_ONLY_AS_FIXTURES)] if DOC.fullmatch(name) else ["*.go"]
    command = ["git", "-C", repo, "grep", "-lF", "-e", name, "HEAD", "--", *places]
    result = subprocess.run(command, capture_output=True, text=True)
    if result.returncode > 1:
        raise RuntimeError(result.stderr)
    return [line.removeprefix("HEAD:") for line in result.stdout.splitlines()]


def jobs_for(repo: str, name: str) -> frozenset[str]:
    return jobs_by_place(name).union(*(jobs_by_place(reader) for reader in readers(repo, name)))


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(description="Print which groups of CI jobs the changed files can affect.")
    parser.add_argument("--repo", default=".")
    parser.add_argument("--base", required=True)
    args = parser.parse_args(argv)

    names = changed_files(args.repo, args.base)
    needed = frozenset() if names else ALL
    for name in names:
        jobs = jobs_for(args.repo, name)
        print(f"{name}: {', '.join(sorted(jobs)) or 'no jobs'}", file=sys.stderr)
        needed |= jobs
    for job in sorted(ALL):
        print(f"{job}={'true' if job in needed else 'false'}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
