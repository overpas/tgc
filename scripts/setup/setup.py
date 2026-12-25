#!/usr/bin/env python3
from __future__ import annotations

import argparse
import json
import re
import shlex
import shutil
import subprocess
import sys
import textwrap
from collections import Counter
from pathlib import Path


CONFIG = ".agent-kit/config.json"
MANIFEST = ".agent-kit/manifest.json"
DRIFT_CHECK = ".agent-kit/check.py"
DEMO = ".agent-kit/demo.md"
CONVENTIONS = ".claude/skills/code-conventions/SKILL.md"
AGENTS = "AGENTS.md"
END = "<!-- agent-kit:end -->"
KIT_HOOKS = ".agent-kit/hooks"
KIT_HOOK = ".agent-kit/hooks/pre-commit"
PRE_COMMIT, COMMIT_MSG = "pre-commit", "commit-msg"
CHANGELOG_MODES = ("github", "file")
GITHUB_REMOTE = re.compile(r"(?:^|@|//)(?:[\w.-]+@)?github\.com[:/]")
GITHUB_REFERENCES = ".claude/skills/setup/references/github"
GITHUB_FOLDER = ".github"
GITHUB_TEMPLATES = ("ISSUE_TEMPLATE/*", "PULL_REQUEST_TEMPLATE/*", "pull_request_template.md")
HOOK_LINE = "- The pre-commit hook:"
PLACEHOLDER = re.compile(r"^\s*(?:- )?<[A-Z]", re.MULTILINE)
SLUG = re.compile(r"[a-z0-9][a-z0-9-]*")
TEST_DIR = re.compile(r"test|spec|e2e|integration", re.IGNORECASE)
TEST_FILE = re.compile(r"^test_|_test\.|\.test\.|\.spec\.|_spec\.|Tests?\.|Spec\.")
STATIC, UNIT, INTEGRATION, E2E, SETUP = "static", "unit", "integration", "e2e", "setup"
LEVELS = {
    STATIC: "L1: Static analysis",
    UNIT: "L2: Project tests",
    INTEGRATION: "L2: Project tests",
    E2E: "L2: Project tests",
    SETUP: "L3: Setup tests",
}
LABELS = {UNIT: "Unit", INTEGRATION: "Integration", E2E: "E2E"}
WHEN = {
    STATIC: "code changed",
    UNIT: "code changed",
    INTEGRATION: "code changed",
    E2E: "user-facing behavior changed",
    SETUP: "scripts or hooks changed",
}
NEEDS = {INTEGRATION: (STATIC, UNIT), E2E: (STATIC, UNIT)}
KIT_TESTS = {
    "id": "kit-tests",
    "command": ["python3", "-m", "unittest", "discover", "-s", "scripts/tests"],
    "when": "scripts/, .claude/hooks/, .claude/workflows/ or .agent-kit/ changed",
}
VERIFICATION_INTRO = (
    "The gates of `.agent-kit/config.json` run these levels in this order, so that the cheap checks "
    "fail first."
)
PYRAMID_INTRO = (
    "A testing pyramid: many fast unit tests, fewer integration tests, few e2e tests. Integration "
    "and e2e tests run only after static analysis and unit tests pass, because they are slow."
)
VERIFY_TIMEOUT = 1800
EXCERPT_LINES = 15
WIDTH = 100


class Error(Exception):
    pass


def git(root: Path, *arguments: str) -> str:
    completed = subprocess.run(["git", "-C", str(root), *arguments], capture_output=True, text=True)
    return completed.stdout.strip() if completed.returncode == 0 else ""


def find_root() -> Path:
    found = git(Path.cwd(), "rev-parse", "--show-toplevel")
    return Path(found) if found else Path.cwd()


def read(root: Path, name: str) -> str:
    path = root / name
    return path.read_text(encoding="utf-8") if path.is_file() else ""


def load_config(root: Path) -> dict:
    text = read(root, CONFIG)
    if not text:
        raise Error(f"{CONFIG} is missing")
    try:
        config = json.loads(text)
    except ValueError as error:
        raise Error(f"{CONFIG} is not valid JSON: {error}") from error
    if not isinstance(config, dict):
        raise Error(f"{CONFIG} must hold an object")
    return config


def kit_files(root: Path) -> set[str]:
    text = read(root, MANIFEST)
    return set(json.loads(text).get("files", {})) if text else set()


def project_files(root: Path) -> list[str]:
    kit = kit_files(root)
    return [name for name in git(root, "ls-files").splitlines() if name and name not in kit]


def suffixes(files: list[str]) -> dict[str, int]:
    counts = Counter(Path(name).suffix for name in files if Path(name).suffix)
    return dict(counts.most_common(15))


def test_dirs(files: list[str]) -> dict[str, int]:
    counts = Counter()
    for name in files:
        parts = name.split("/")
        key = next(("/".join(parts[:index + 1]) for index, part in enumerate(parts[:-1]) if TEST_DIR.search(part)), None)
        if key is None and TEST_FILE.search(parts[-1]):
            key = "/".join(parts[:-1]) or "."
        if key is not None:
            counts[key] += 1
    return dict(counts.most_common(40))


def hook_state(root: Path, name: str = PRE_COMMIT) -> dict:
    configured = git(root, "config", "--get", "core.hooksPath")
    if configured.rstrip("/") == KIT_HOOKS:
        return {"state": "kit"}
    if configured:
        path = Path(configured) if Path(configured).is_absolute() else root / configured
        path = path / name
    else:
        found = git(root, "rev-parse", "--git-path", f"hooks/{name}")
        path = Path(found) if Path(found).is_absolute() else root / found
        if not path.is_file():
            return {"state": "none"}
    try:
        shown = path.resolve().relative_to(root.resolve()).as_posix()
    except ValueError:
        shown = str(path)
    calls = path.is_file() and f"{KIT_HOOKS}/{name}" in path.read_text(encoding="utf-8", errors="replace")
    return {"state": "chained" if calls else "foreign", "path": shown}


def install_hook(root: Path) -> dict:
    state = hook_state(root)
    if state["state"] == "none" and hook_state(root, COMMIT_MSG)["state"] == "none":
        subprocess.run(["git", "-C", str(root), "config", "core.hooksPath", KIT_HOOKS], check=True, capture_output=True)
        return {"state": "kit"}
    return state


def hook_problems(root: Path) -> list[str]:
    names = [PRE_COMMIT, COMMIT_MSG] if conventional(root) else [PRE_COMMIT]
    problems = []
    for name in names:
        state = hook_state(root, name)
        if state["state"] == "none":
            problems.append(f"{name} hook: not installed")
        elif state["state"] == "foreign":
            problems.append(f"{name} hook: {state['path']} does not call {KIT_HOOKS}/{name}")
    return problems


def conventional(root: Path) -> bool:
    try:
        return load_config(root).get("commits", {}).get("conventional") is True
    except Error:
        return False


def commit_problems(config: dict) -> list[str]:
    decision = config.get("commits", {}).get("conventional")
    if not isinstance(decision, bool):
        return [f"{CONFIG}: no decision on Conventional Commits"]
    if decision and config.get("release", {}).get("changelog") not in CHANGELOG_MODES:
        return [f"{CONFIG}: no place for the changelog"]
    return []


def drift(root: Path) -> list[str]:
    script = root / DRIFT_CHECK
    if not script.is_file():
        return [f"{DRIFT_CHECK} is missing"]
    completed = subprocess.run([sys.executable, str(script), "--root", str(root)], capture_output=True, text=True)
    lines = [line for line in completed.stdout.splitlines() if line.strip()]
    return lines or ([] if completed.returncode == 0 else ["the drift check failed"])


def default_branch(root: Path) -> str | None:
    remote = git(root, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD")
    return remote.split("/", 1)[1] if "/" in remote else None


def branch_name(root: Path, name: object) -> str:
    if not isinstance(name, str) or not name or git(root, "check-ref-format", "--branch", name) != name:
        raise Error(f"plan: baseBranch {name!r} is not a branch name")
    return name


def project_part(text: str) -> str:
    index = text.find(END)
    return text[index + len(END):] if index >= 0 else text


def module_rules(config: dict) -> bool:
    paths = config.get("impact", {}).get("paths", {})
    return bool(paths.get("moduleMarkers") or paths.get("moduleFolders"))


def stub_problems(root: Path) -> list[str]:
    problems = []
    try:
        config = load_config(root)
        if not config.get("gates"):
            problems.append(f"{CONFIG}: no gates")
        if not module_rules(config):
            problems.append(f"{CONFIG}: no module rules for the impact analysis")
        problems += commit_problems(config)
    except Error as error:
        problems.append(str(error))
    for name, text in ((DEMO, read(root, DEMO)), (CONVENTIONS, read(root, CONVENTIONS)), (AGENTS, project_part(read(root, AGENTS)))):
        if PLACEHOLDER.search(text):
            problems.append(f"{name}: placeholders left")
    return problems


def missing_templates(root: Path) -> list[str]:
    source = root / GITHUB_REFERENCES
    names = sorted(path.relative_to(source).as_posix() for pattern in GITHUB_TEMPLATES for path in source.glob(pattern))
    return [name for name in names if not (root / GITHUB_FOLDER / name).exists()]


def copy_templates(root: Path) -> None:
    for name in missing_templates(root):
        target = root / GITHUB_FOLDER / name
        target.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(root / GITHUB_REFERENCES / name, target)


def scan(root: Path, as_json: bool) -> int:
    files = project_files(root)
    hook = hook_state(root)
    drifted = drift(root)
    problems = stub_problems(root) + hook_problems(root) + [f"drift: {line}" for line in drifted]
    if as_json:
        try:
            base = load_config(root).get("baseBranch")
        except Error:
            base = None
        facts = {"open": problems, "suffixes": suffixes(files), "testDirs": test_dirs(files), "hook": hook, "drift": drifted, "baseBranch": base, "defaultBranch": default_branch(root), "github": bool(GITHUB_REMOTE.search(git(root, "remote", "get-url", "origin"))), "missingTemplates": missing_templates(root)}
        print(json.dumps(facts, indent=2))
    else:
        for line in problems:
            print(line)
    return 0


def gate_entries(plan: dict) -> dict[str, list[dict]]:
    levels = plan.get("levels", {})
    if not isinstance(levels, dict):
        raise Error("plan: levels must be an object")
    unknown = sorted(set(levels) - set(LEVELS))
    if unknown:
        raise Error(f"plan: unknown layers {', '.join(unknown)}; use {', '.join(LEVELS)}")
    entries = {layer: list(levels.get(layer) or []) for layer in LEVELS}
    if all(entry.get("id") != KIT_TESTS["id"] for entry in entries[SETUP]):
        entries[SETUP].append(dict(KIT_TESTS))
    seen = set()
    for layer, items in entries.items():
        for entry in items:
            gate_id, command = entry.get("id"), entry.get("command")
            if not isinstance(gate_id, str) or not SLUG.fullmatch(gate_id) or gate_id == "integrity" or gate_id in seen:
                raise Error(f"plan: {layer} gate {gate_id!r} needs a unique id of lowercase words joined by hyphens, other than integrity")
            if not isinstance(command, list) or not command or not all(isinstance(word, str) for word in command):
                raise Error(f"plan: gate {gate_id} needs a command as a list of arguments")
            seen.add(gate_id)
    return entries


def build_gates(entries: dict[str, list[dict]]) -> list[dict]:
    gates = []
    ids: dict[str, list[str]] = {}
    for layer, items in entries.items():
        for entry in items:
            gate = {"id": entry["id"], "command": entry["command"], "level": LEVELS[layer], "when": entry.get("when", WHEN[layer])}
            needs = [gate_id for earlier in NEEDS.get(layer, ()) for gate_id in ids.get(earlier, [])]
            needs += [need for need in entry.get("needs", []) if need not in needs]
            if needs:
                gate["needs"] = needs
            gate.update({key: value for key, value in entry.items() if key not in gate and key != "needs"})
            gates.append(gate)
            ids.setdefault(layer, []).append(gate["id"])
    return gates


def wrap(text: str, bullet: bool = False) -> str:
    return textwrap.fill(text, WIDTH, subsequent_indent="  " if bullet else "", break_long_words=False, break_on_hyphens=False)


def gate_line(label: str, entry: dict, layer: str) -> str:
    return wrap(f"- {label}`{shlex.join(entry['command'])}`, when {entry.get('when', WHEN[layer])}.", True)


def verification(entries: dict[str, list[dict]]) -> str:
    static = [gate_line("", entry, STATIC) for entry in entries[STATIC]] or ["- None."]
    tests = []
    for layer in (UNIT, INTEGRATION, E2E):
        tests += [gate_line(f"{LABELS[layer]}: ", entry, layer) for entry in entries[layer]] or [f"- {LABELS[layer]}: none yet."]
    setup = [gate_line("", entry, SETUP) for entry in entries[SETUP]]
    return "\n".join([
        wrap(VERIFICATION_INTRO), "",
        f"### {LEVELS[STATIC]}", "", *static, "",
        f"### {LEVELS[UNIT]}", "", wrap(PYRAMID_INTRO), "", *tests, "",
        f"### {LEVELS[SETUP]}", "", *setup,
    ])


def bullets(body: str) -> list[str]:
    items: list[str] = []
    for line in body.strip().splitlines():
        if line.startswith("- ") or not items:
            items.append(line)
        else:
            items[-1] += "\n" + line
    return items


def setup_section(plan: dict, hook: dict, current: str | None) -> str:
    if "setup" in plan or current is None:
        lines = [wrap(f"- {line}", True) for line in plan.get("setup", [])]
    else:
        lines = [item for item in bullets(current) if not item.startswith(HOOK_LINE)]
    if hook["state"] == "kit":
        lines.append(f"{HOOK_LINE} `git config core.hooksPath {KIT_HOOKS}`.")
    elif hook["state"] == "none":
        lines.append(f"{HOOK_LINE} call `{KIT_HOOK}` from the hooks of the project.")
    else:
        lines.append(f"{HOOK_LINE} `{hook['path']}` calls `{KIT_HOOK}`.")
    return "\n".join(lines)


def set_section(part: str, heading: str, body: str | None) -> str:
    pattern = re.compile(rf"^## {re.escape(heading)}[ \t]*\n.*?(?=^## |\Z)", re.MULTILINE | re.DOTALL)
    new = "" if body is None else f"## {heading}\n\n{body.strip()}\n\n"
    if pattern.search(part):
        return pattern.sub(lambda match: new, part, count=1)
    return part if body is None else part.rstrip("\n") + "\n\n" + new


def filled_section(part: str, heading: str) -> str | None:
    match = re.search(rf"^## {re.escape(heading)}[ \t]*\n(.*?)(?=^## |\Z)", part, re.MULTILINE | re.DOTALL)
    if match is None or PLACEHOLDER.search(match.group(1)):
        return None
    return match.group(1)


def project_section(part: str, plan: dict) -> str | None:
    if plan.get("project"):
        return "\n".join(wrap(f"- {line}", True) for line in plan["project"])
    return filled_section(part, "Project")


def write_agents(root: Path, plan: dict, entries: dict[str, list[dict]] | None, hook: dict) -> None:
    text = read(root, AGENTS)
    index = text.find(END)
    if index < 0:
        raise Error(f"{AGENTS} has no kit block")
    head, part = text[:index + len(END)], text[index + len(END):]
    part = set_section(part, "Project", project_section(part, plan))
    part = set_section(part, "Setup", setup_section(plan, hook, filled_section(part, "Setup")))
    if entries is not None:
        part = set_section(part, "Verification", verification(entries))
    (root / AGENTS).write_text(head + "\n\n" + part.strip("\n") + "\n", encoding="utf-8")


def module_paths(plan: dict) -> dict:
    modules = plan["modules"]
    if not isinstance(modules, dict) or set(modules) - {"markers", "folders", "exclude"}:
        raise Error("plan: modules needs only the keys markers, folders and exclude")
    for key in ("markers", "folders"):
        value = modules.get(key, [])
        if not isinstance(value, list) or not all(isinstance(item, str) and item for item in value):
            raise Error(f"plan: modules.{key} must be a list of globs")
    if not modules.get("markers") and not modules.get("folders"):
        raise Error("plan: modules needs markers or folders")
    exclude = modules.get("exclude", "")
    if not isinstance(exclude, str):
        raise Error("plan: modules.exclude must be a regex")
    try:
        re.compile(exclude)
    except re.error as error:
        raise Error(f"plan: modules.exclude is not a regex: {error}") from error
    return {"moduleMarkers": modules.get("markers", []), "moduleFolders": modules.get("folders", []), "moduleExclude": exclude}


def commits_block(plan: dict) -> dict:
    commits = plan["commits"]
    if not isinstance(commits, dict) or set(commits) != {"conventional"} or not isinstance(commits["conventional"], bool):
        raise Error("plan: commits needs only the key conventional, true or false")
    return commits


def release_block(plan: dict) -> dict:
    release = plan["release"]
    if not isinstance(release, dict) or set(release) - {"changelog", "prepare"}:
        raise Error("plan: release needs only the keys changelog and prepare")
    if release.get("changelog") not in CHANGELOG_MODES:
        raise Error(f"plan: release.changelog must be one of {', '.join(CHANGELOG_MODES)}")
    command = release.get("prepare")
    if command is not None and (not isinstance(command, list) or not command or not all(isinstance(word, str) for word in command)):
        raise Error("plan: release.prepare must be a command as a list of arguments")
    return release


def write_config(root: Path, plan: dict, gates: list[dict] | None) -> None:
    config = load_config(root)
    if gates is not None:
        config["gates"] = gates
    if "baseBranch" in plan:
        config["baseBranch"] = branch_name(root, plan["baseBranch"])
    if "commits" in plan:
        config["commits"] = commits_block(plan)
    if "release" in plan:
        config["release"] = release_block(plan)
    if "preCommit" in plan:
        config["preCommit"] = plan["preCommit"]
    integrity = config.setdefault("integrity", {})
    for key in ("codeSuffixes", "testPath", "baseline"):
        if key in plan:
            integrity[key] = plan[key]
    if "codeSuffixes" in plan:
        config.setdefault("docs", {})["codeSuffixes"] = plan["codeSuffixes"]
    if "modules" in plan:
        paths = config.setdefault("impact", {}).setdefault("paths", {})
        for key, value in module_paths(plan).items():
            if value:
                paths[key] = value
            else:
                paths.pop(key, None)
    (root / CONFIG).write_text(json.dumps(config, indent=2) + "\n", encoding="utf-8")


def apply(root: Path, plan_path: Path) -> int:
    try:
        plan = json.loads(plan_path.read_text(encoding="utf-8"))
    except (OSError, ValueError) as error:
        raise Error(f"plan: {error}") from error
    if not isinstance(plan, dict):
        raise Error("plan: must hold an object")
    if not isinstance(plan.get("githubTemplates", False), bool):
        raise Error("plan: githubTemplates must be true or false")
    entries = gate_entries(plan) if "levels" in plan else None
    write_config(root, plan, None if entries is None else build_gates(entries))
    hook = install_hook(root)
    write_agents(root, plan, entries, hook)
    if plan.get("githubTemplates"):
        copy_templates(root)
    for problem in hook_problems(root):
        print(problem)
    return 0


def resolve(command: list[str], root: Path) -> list[str]:
    head = command[0]
    if "/" in head and not Path(head).is_absolute():
        head = str(root / head)
    return [head, *command[1:]]


def run_gate(gate: dict, root: Path) -> tuple[bool, list[str]]:
    timeout = gate.get("timeout", VERIFY_TIMEOUT)
    try:
        completed = subprocess.run(resolve(gate["command"], root), cwd=root, capture_output=True, text=True, timeout=timeout)
    except subprocess.TimeoutExpired:
        return False, [f"timed out after {timeout} s"]
    except OSError as error:
        return False, [str(error)]
    if completed.returncode == 0:
        return True, []
    lines = [line for line in (completed.stdout + completed.stderr).splitlines() if line.strip()]
    return False, [f"exit {completed.returncode}", *lines[-EXCERPT_LINES:]]


def verify(root: Path, only: list[str]) -> int:
    config = load_config(root)
    problems = drift(root)
    for line in problems:
        print(f"drift: {line}")
    results: dict[str, str] = {}
    for gate in config.get("gates", []):
        gate_id = gate["id"]
        if only and gate_id not in only:
            continue
        blocker = next((need for need in gate.get("needs", []) if results.get(need, "ok") != "ok"), None)
        if gate.get("device"):
            results[gate_id] = "skipped"
            print(f"{gate_id}: skipped, needs a device")
        elif blocker:
            results[gate_id] = "skipped"
            print(f"{gate_id}: skipped, {blocker} did not pass")
        else:
            passed, lines = run_gate(gate, root)
            results[gate_id] = "ok" if passed else "failed"
            if not passed:
                print(f"{gate_id}: failed, {lines[0]}")
                for line in lines[1:]:
                    print(f"  {line}")
    counts = Counter(results.values())
    print(f"verify: {counts['ok']} ok, {counts['failed']} failed, {counts['skipped']} skipped")
    return 1 if problems or counts["failed"] else 0


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Set up the agent kit in a project: scan it, write the verification gates and check them.")
    parser.add_argument("--root")
    commands = parser.add_subparsers(dest="command", required=True)
    scanner = commands.add_parser("scan", help="print the open setup items")
    scanner.add_argument("--json", action="store_true", help="print all facts for the agent")
    applier = commands.add_parser("apply", help="write the gates, the AGENTS.md sections and the hook from a plan file")
    applier.add_argument("plan")
    verifier = commands.add_parser("verify", help="run the drift check and the gates once")
    verifier.add_argument("gates", nargs="*")
    arguments = parser.parse_args(argv)
    root = Path(arguments.root) if arguments.root else find_root()
    try:
        if arguments.command == "scan":
            return scan(root, arguments.json)
        if arguments.command == "apply":
            return apply(root, Path(arguments.plan))
        return verify(root, arguments.gates)
    except Error as error:
        print(error)
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
