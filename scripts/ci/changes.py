#!/usr/bin/env python3
from __future__ import annotations

import argparse
import re
import subprocess
import sys


DOC = re.compile(r"(docs/.+|\.github/ISSUE_TEMPLATE/[^/]+|[^/]+)\.md")
NAMES_DOCS_ONLY_AS_FIXTURES = ("scripts/tests/test_impact_analysis.py",)


def changed_files(repo: str, base: str) -> list[str]:
    command = ["git", "-C", repo, "diff", "--name-only", "--no-renames", "-z", base, "HEAD"]
    output = subprocess.run(command, check=True, capture_output=True, text=True).stdout
    return [name for name in output.split("\0") if name]


def readers(repo: str, name: str) -> list[str]:
    excluded = [f":!{path}" for path in ("*.md", *NAMES_DOCS_ONLY_AS_FIXTURES)]
    command = ["git", "-C", repo, "grep", "-lF", "-e", name, "HEAD", "--", *excluded]
    result = subprocess.run(command, capture_output=True, text=True)
    if result.returncode > 1:
        raise RuntimeError(result.stderr)
    return [line.removeprefix("HEAD:") for line in result.stdout.splitlines()]


def reason_to_check(repo: str, name: str) -> str | None:
    if not DOC.fullmatch(name):
        return f"{name} is not a doc"
    used_by = readers(repo, name)
    return f"{name} is named in {', '.join(used_by)}" if used_by else None


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(description="Print code=false when each changed file is a doc that no code names.")
    parser.add_argument("--repo", default=".")
    parser.add_argument("--base", required=True)
    args = parser.parse_args(argv)

    names = changed_files(args.repo, args.base)
    reasons = [reason for name in names if (reason := reason_to_check(args.repo, name))]
    for reason in reasons:
        print(reason, file=sys.stderr)
    print(f"code={'true' if reasons or not names else 'false'}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
