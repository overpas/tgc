#!/usr/bin/env python3
from __future__ import annotations

import argparse
import hashlib
import json
from pathlib import Path
import re
import subprocess
import sys


GO = "go"
STATIC = "static"
PLUGIN = "plugin"
SETUP = "setup"
KIT = "kit"
ALL = frozenset({GO, STATIC, PLUGIN, SETUP, KIT})
DOC = re.compile(r"\.github/ISSUE_TEMPLATE/.+|(docs/.+|(?!(AGENTS|CLAUDE)\.md$)[^/]+)\.md")
RULES = (
    (re.compile(r"README\.md"), frozenset({SETUP})),
    (DOC, frozenset()),
    (re.compile(r"(AGENTS|CLAUDE)\.md|\.claude/(skills|agents)/.+"), frozenset({KIT})),
    (re.compile(r"\.claude/.+|\.agent-kit/.+|scripts/(?!ci/).+"), frozenset({SETUP, KIT})),
    (re.compile(r"\.github/(pull_request_template\.md|PULL_REQUEST_TEMPLATE/.+|workflows/(pr-title|release)\.yml)"), frozenset({SETUP})),
    (re.compile(r"(plugin|\.claude-plugin)/.+"), frozenset({PLUGIN})),
    (re.compile(r"mod/published_test\.go"), frozenset({STATIC, PLUGIN})),
    (re.compile(r"(cmd|e2e|internal|mod)/.+|go\.(mod|sum)|install\.sh|\.golangci\.yml"), frozenset({GO})),
)
LINUX = "ubuntu-latest"
MACOS = "macos-latest"
SYSTEMS = (LINUX, MACOS)
MATRIX_CHECKS = {
    "static": "L1: Static analysis ({})",
    "unit": "L2: Unit tests ({})",
    "e2e": "L2: E2E tests ({})",
}
ADDON_CHECK = "L2: Add-on check"
NAMES_DOCS_ONLY_AS_FIXTURES = ("scripts/tests/test_impact_analysis.py",)


def changed_files(repo: str, base: str) -> list[str]:
    command = ["git", "-C", repo, "diff", "--name-only", "--no-renames", "-z", base, "HEAD"]
    output = subprocess.run(command, check=True, capture_output=True, text=True).stdout
    return [name for name in output.split("\0") if name]


def jobs_by_place(name: str) -> frozenset[str]:
    return next((jobs for pattern, jobs in RULES if pattern.fullmatch(name)), ALL)


def readers(repo: str, name: str) -> list[str]:
    places = [":!*.md", *(f":!{path}" for path in NAMES_DOCS_ONLY_AS_FIXTURES)] if DOC.fullmatch(name) else ["*.go"]
    text = f"../{name}" if PLUGIN in jobs_by_place(name) else name
    command = ["git", "-C", repo, "grep", "-lF", "-e", text, "HEAD", "--", *places]
    result = subprocess.run(command, capture_output=True, text=True)
    if result.returncode > 1:
        raise RuntimeError(result.stderr)
    return [line.removeprefix("HEAD:") for line in result.stdout.splitlines()]


def jobs_for(repo: str, name: str) -> frozenset[str]:
    return jobs_by_place(name).union(*(jobs_by_place(reader) - {STATIC} for reader in readers(repo, name)))


def fingerprint(repo: str, groups: frozenset[str]) -> str:
    if not groups:
        return ""
    command = ["git", "-C", repo, "ls-tree", "-r", "-z", "--full-tree", "HEAD"]
    output = subprocess.run(command, check=True, capture_output=True, text=True).stdout
    entries = [entry for entry in output.split("\0") if entry and jobs_for(repo, entry.split("\t", 1)[1]) & groups]
    return hashlib.sha256("\0".join([*sorted(groups), *entries]).encode()).hexdigest()


def passed_checks(path: str | None) -> frozenset[str]:
    if path is None or not Path(path).is_file():
        return frozenset()
    return frozenset(Path(path).read_text(encoding="utf-8").split())


def outputs_for(repo: str, needed: frozenset[str], passed: frozenset[str]) -> dict[str, str]:
    go_key = fingerprint(repo, needed & {GO})
    static_key = fingerprint(repo, frozenset({GO, STATIC})) if needed & {GO, STATIC} else ""
    addon_key = fingerprint(repo, frozenset({GO, PLUGIN})) if needed & {GO, PLUGIN} else ""
    kit_groups = needed & {SETUP, KIT}
    kit_key = fingerprint(repo, kit_groups)
    if f"passed-kit-{kit_key}" in passed:
        kit_groups = frozenset()

    outputs = {}
    stand_ins = []
    reports = []
    for check, name in MATRIX_CHECKS.items():
        key = static_key if check == "static" else go_key
        candidates = SYSTEMS if go_key else (LINUX,)
        systems = [system for system in candidates if key and f"passed-{check}-{system}-{key}" not in passed]
        outputs[check] = json.dumps([system for system in systems if system == LINUX])
        if MACOS in systems:
            reports.append({"check": check, "name": name.format(MACOS)})
        stand_ins += [name.format(system) for system in SYSTEMS if system not in systems]
    addon_on_linux = []
    if not addon_key or f"passed-addon-{addon_key}" in passed:
        stand_ins.append(ADDON_CHECK)
    elif go_key:
        reports.append({"check": "addon", "name": ADDON_CHECK})
    else:
        addon_on_linux.append(ADDON_CHECK)
    outputs["addon"] = json.dumps(addon_on_linux)
    outputs["stand_ins"] = json.dumps(stand_ins)
    outputs["reports"] = json.dumps(reports)
    outputs["macos"] = json.dumps([report["check"] for report in reports] + (["setup"] if SETUP in kit_groups else []))
    outputs["setup"] = json.dumps(SETUP in kit_groups)
    outputs["kit"] = json.dumps(KIT in kit_groups)
    outputs["go_key"] = go_key
    outputs["static_key"] = static_key
    outputs["addon_key"] = addon_key
    outputs["kit_key"] = kit_key
    return outputs


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(description="Print which CI jobs the changed files need and no earlier run passed.")
    parser.add_argument("--repo", default=".")
    parser.add_argument("--base", required=True)
    parser.add_argument("--passed")
    args = parser.parse_args(argv)

    names = changed_files(args.repo, args.base)
    needed = frozenset() if names else ALL
    for name in names:
        jobs = jobs_for(args.repo, name)
        print(f"{name}: {', '.join(sorted(jobs)) or 'no jobs'}", file=sys.stderr)
        needed |= jobs
    for name, value in outputs_for(args.repo, needed, passed_checks(args.passed)).items():
        print(f"{name}={value}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
