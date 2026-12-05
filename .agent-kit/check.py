#!/usr/bin/env python3
from __future__ import annotations

import argparse
import fnmatch
import hashlib
import json
import os
import sys
from pathlib import Path

MANIFEST = ".agent-kit/manifest.json"
ANSWERS = ".agent-kit/answers.yml"
STUBS = (".agent-kit/config.json", ".agent-kit/demo.md", ".claude/skills/code-conventions/**")
SHARED = ("AGENTS.md", ".claude/settings.json", ".gitignore")
SKIPPED = (MANIFEST, "**/__pycache__/**", "*.jinja")
BEGIN = "<!-- agent-kit:begin -->"
END = "<!-- agent-kit:end -->"


def digest(path: Path) -> str:
    if path.is_symlink():
        return hashlib.sha256(b"symlink:" + os.readlink(path).encode()).hexdigest()
    return hashlib.sha256(path.read_bytes()).hexdigest()


def block(text: str) -> str | None:
    start, end = text.find(BEGIN), text.find(END)
    if start < 0 or end < start:
        return None
    return text[start:end + len(END)]


def block_digest(path: Path) -> str | None:
    if not path.is_file():
        return None
    text = block(path.read_text(encoding="utf-8"))
    return None if text is None else hashlib.sha256(text.encode()).hexdigest()


def contained(kit: object, project: object) -> bool:
    if isinstance(kit, dict):
        return isinstance(project, dict) and all(key in project and contained(value, project[key]) for key, value in kit.items())
    if isinstance(kit, list):
        return isinstance(project, list) and all(any(contained(item, other) for other in project) for item in kit)
    return kit == project


def matches(name: str, patterns: tuple[str, ...]) -> bool:
    return any(fnmatch.fnmatchcase(name, pattern) for pattern in patterns)


def kit_owned(template: Path) -> list[str]:
    names = []
    for path in template.rglob("*"):
        if path.is_dir() and not path.is_symlink():
            continue
        name = path.relative_to(template).as_posix()
        if name not in SHARED and not matches(name, STUBS + SKIPPED):
            names.append(name)
    return sorted(names)


def ignore_lines(path: Path) -> list[str]:
    if not path.is_file():
        return []
    return [line.strip() for line in path.read_text(encoding="utf-8").splitlines() if line.strip() and not line.startswith("#")]


def manifest(template: Path) -> dict:
    settings = template / ".claude/settings.json"
    return {
        "files": {name: digest(template / name) for name in kit_owned(template)},
        "agents": block_digest(template / "AGENTS.md"),
        "settings": json.loads(settings.read_text(encoding="utf-8")) if settings.is_file() else {},
        "gitignore": ignore_lines(template / ".gitignore"),
    }


def drift(root: Path, expected: dict) -> list[str]:
    problems = []
    for name, value in expected["files"].items():
        path = root / name
        if not path.exists() and not path.is_symlink():
            problems.append(f"{name} is missing")
        elif digest(path) != value:
            problems.append(f"{name} differs from the kit")
    if expected.get("agents") and block_digest(root / "AGENTS.md") != expected["agents"]:
        problems.append("the kit block of AGENTS.md differs from the kit")
    settings = root / ".claude/settings.json"
    project = json.loads(settings.read_text(encoding="utf-8")) if settings.is_file() else {}
    for key, value in expected.get("settings", {}).items():
        if not contained(value, project.get(key)):
            problems.append(f".claude/settings.json lacks the kit value of {key}")
    present = set(ignore_lines(root / ".gitignore"))
    problems.extend(f".gitignore lacks the kit line {line}" for line in expected.get("gitignore", []) if line not in present)
    return problems


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Report each kit-owned file that differs from the kit, or write the manifest of a kit template.")
    parser.add_argument("--root", default=str(Path(__file__).resolve().parents[1]))
    parser.add_argument("--write-manifest", metavar="TEMPLATE")
    arguments = parser.parse_args(argv)
    if arguments.write_manifest:
        template = Path(arguments.write_manifest)
        (template / MANIFEST).write_text(json.dumps(manifest(template), indent=2, sort_keys=True) + "\n", encoding="utf-8")
        return 0
    root = Path(arguments.root)
    path = root / MANIFEST
    if not path.is_file():
        print(f"{MANIFEST} is missing")
        return 1
    problems = drift(root, json.loads(path.read_text(encoding="utf-8")))
    for problem in problems:
        print(problem)
    if problems:
        print("Fix the kit, release it and run copier update. Edits to kit-owned files do not stay.", file=sys.stderr)
    return 1 if problems else 0


if __name__ == "__main__":
    raise SystemExit(main())
