#!/usr/bin/env python3
from __future__ import annotations

import argparse
import fnmatch
import json
import math
import posixpath
import re
import subprocess
import sys
from pathlib import Path
from typing import NamedTuple

HERE = Path(__file__).resolve().parent
CONFIG = ".agent-kit/config.json"
TEMPLATE = HERE / "report.html"
PLACEHOLDER = "__IMPACT_DATA__"
SUMMARY = "summary.md"
BREAKING_FOOTER = re.compile(r"(BREAKING[ -]CHANGE):")
SUMMARY_GROUPS = 3
LEVELS = ["Low", "Medium", "High"]
GUIDELINES = re.compile(r"^(\.claude|\.claude-plugin|\.agents|\.skills|\.codex|\.agent-kit)/|^(AGENTS|CLAUDE)\.md$")


class ImpactError(Exception):
    pass


class ImpactScore(NamedTuple):
    total: float
    level: int
    floor_applied: bool


def read_json(path: Path) -> dict:
    try:
        return json.loads(path.read_text())
    except json.JSONDecodeError as error:
        raise ImpactError(f"{path.name} is not valid JSON: {error}") from error


def repo_root() -> Path:
    return Path(git(Path("."), "rev-parse", "--show-toplevel").strip())


def load_config() -> dict:
    path = repo_root() / CONFIG
    if not path.exists():
        raise ImpactError(f"{CONFIG} is missing: fill in the agent kit stub")
    return require_object(read_json(path).get("impact"), "impact", CONFIG)


def load_settings() -> dict:
    return require_object(load_config().get("scoring"), "impact.scoring", CONFIG)


class Rules(NamedTuple):
    security: re.Pattern | None
    security_label: str
    areas: list
    user_facing: re.Pattern | None
    test: re.Pattern | None
    markers: list
    folders: list
    exclude: re.Pattern | None


def compiled(value: str | None) -> re.Pattern | None:
    return re.compile(value) if value else None


def load_rules(config: dict) -> Rules:
    paths = config.get("paths", {})
    security = paths.get("security", {})
    return Rules(
        compiled(security.get("pattern")),
        security.get("label", "security"),
        [(re.compile(pattern), label) for pattern, label in paths.get("areas", [])],
        compiled(paths.get("userFacing")),
        compiled(paths.get("test")),
        paths.get("moduleMarkers", []),
        paths.get("moduleFolders", []),
        compiled(paths.get("moduleExclude")),
    )


def level_of(value: float, medium: float, high: float) -> int:
    if value >= high:
        return 2
    return 1 if value >= medium else 0


def threshold_level(settings: dict, name: str, value: float) -> int:
    t = settings["thresholds"][name]
    return level_of(value, t["medium"], t["high"])


def combine(impact: int, blast: int, deps: int) -> int:
    return max(impact, min(max(blast, deps), impact + 1))


def file_score(settings: dict, level: str, kind: str) -> float:
    return settings["importance"][level]["factor"] * settings["kinds"][kind]["factor"]


def score_impact(settings: dict, files: list[dict]) -> ImpactScore:
    total = sum(file_score(settings, f["level"], f["kind"]) for f in files)
    level = threshold_level(settings, "impact", total)
    floor = settings["security_floor"]
    hit = floor["enabled"] and any(
        f["level"] == floor["importance"] and f["kind"] == floor["kind"] for f in files
    )
    minimum = LEVELS.index(floor["minimum"])
    raised = bool(hit and level < minimum)
    return ImpactScore(total, minimum if raised else level, raised)


def top_importance(settings: dict) -> str:
    importance = settings["importance"]
    return max(importance, key=lambda name: importance[name]["factor"])


def level_name(index: int) -> str:
    return LEVELS[index]


def anomaly_count(settings: dict, code_lines: int) -> int:
    a = settings["anomalies"]
    return min(a["max"], max(a["min"], math.ceil(code_lines / a["per_lines"])))


def git(repo: Path, *args: str) -> str:
    done = subprocess.run(
        ["git", "-C", str(repo), *args], capture_output=True, text=True, check=False
    )
    if done.returncode != 0:
        raise ImpactError(f"git {' '.join(args)} failed: {done.stderr.strip()}")
    return done.stdout


def is_doc(path: str) -> bool:
    return path.endswith(".md") or path.startswith("docs/")


def group_of(path: str, dirs: list[str]) -> str:
    best = max((d for d in dirs if d and path.startswith(d + "/")), key=len, default=None)
    if best:
        return best
    return path.split("/")[0] if "/" in path else "(root)"


def suggest(rules: Rules, path: str, status: str, similarity: int) -> dict:
    label = next((name for pattern, name in rules.areas if pattern.search(path)), None)
    if is_doc(path) or GUIDELINES.search(path):
        level, label = "II", "docs, guidelines"
    elif rules.security and rules.security.search(path):
        level, label = "I", rules.security_label
    elif label:
        level = "II"
    elif rules.user_facing and rules.user_facing.search(path):
        level, label = ("II", "new user-facing") if status == "A" else ("III", "existing user flow")
    else:
        level, label = "IV", "other"
    if status == "A":
        kind = "creation"
    elif status == "R" and similarity >= 90:
        kind = "refactor"
    else:
        kind = "change"
    return {"level": level, "kind": kind, "label": label}


def diff_files(repo: Path, base: str, head: str) -> list[dict]:
    statuses: dict[str, tuple[str, int]] = {}
    parts = git(repo, "diff", "--name-status", "-z", "-M", base, head).split("\0")
    i = 0
    while i < len(parts) and parts[i]:
        code = parts[i]
        width = 2 if code[0] in "RC" else 1
        statuses[parts[i + width]] = (code[0], int(code[1:] or 0))
        i += 1 + width
    counts: dict[str, tuple[int, int]] = {}
    parts = git(repo, "diff", "--numstat", "-z", "-M", base, head).split("\0")
    i = 0
    while i < len(parts) and parts[i]:
        added, deleted, path = parts[i].split("\t", 2)
        step = 1
        if not path:
            path = parts[i + 2]
            step = 3
        counts[path] = (0 if added == "-" else int(added), 0 if deleted == "-" else int(deleted))
        i += step
    return [
        {"path": p, "status": st, "similarity": sim, "added": counts.get(p, (0, 0))[0],
         "deleted": counts.get(p, (0, 0))[1]}
        for p, (st, sim) in statuses.items()
    ]


def tree(repo: Path, rev: str) -> set[str]:
    return {n for n in git(repo, "ls-tree", "-r", "--full-tree", "--name-only", "-z", rev).split("\0") if n}


def is_marker(name: str, rules: Rules) -> bool:
    base = posixpath.basename(name)
    return any(fnmatch.fnmatchcase(base, marker) for marker in rules.markers)


def build_dirs(names: set[str], rules: Rules) -> list[str]:
    return sorted({posixpath.dirname(n) for n in names if is_marker(n, rules)})


def parents(names: set[str]) -> set[str]:
    found = set()
    for name in names:
        folder = posixpath.dirname(name)
        while folder and folder not in found:
            found.add(folder)
            folder = posixpath.dirname(folder)
    return found


def matches_folder(folder: str, glob: str) -> bool:
    parts, globs = folder.split("/"), glob.strip("/").split("/")
    return len(parts) == len(globs) and all(fnmatch.fnmatchcase(p, g) for p, g in zip(parts, globs))


def folder_dirs(names: set[str], rules: Rules) -> list[str]:
    return sorted(d for d in parents(names) if any(matches_folder(d, g) for g in rules.folders))


def unit_dirs(names: set[str], rules: Rules) -> set[str]:
    return set(build_dirs(names, rules)) | set(folder_dirs(names, rules))


def module_dirs(dirs: list[str], rules: Rules) -> list[str]:
    return [d for d in dirs if d and not (rules.exclude and rules.exclude.search(d))]


def find_dependencies(repo: Path, base: str, head: str, config: dict) -> list:
    command = config.get("dependencies")
    if not command:
        return []
    done = subprocess.run([*command, "--base", base, "--head", head], cwd=repo, capture_output=True, text=True, check=False)
    if done.returncode != 0:
        raise ImpactError(f"the dependencies command failed: {done.stderr.strip()[-500:]}")
    try:
        deps = json.loads(done.stdout)
    except json.JSONDecodeError as error:
        raise ImpactError(f"the dependencies command printed no JSON list: {error}") from error
    if not isinstance(deps, list):
        raise ImpactError("the dependencies command printed no JSON list")
    return deps


class CodeTotals(NamedTuple):
    files: int
    lines: int
    added: int
    deleted: int


def code_totals(files: list[dict]) -> CodeTotals:
    code = [f for f in files if not f["doc"]]
    added = sum(f["added"] for f in code)
    deleted = sum(f["deleted"] for f in code)
    return CodeTotals(len(code), added + deleted, added, deleted)


def collect(repo: Path, base: str, head: str, config: dict) -> dict:
    settings = config["scoring"]
    rules = load_rules(config)
    base_names, head_names = tree(repo, base), tree(repo, head)
    all_dirs = sorted(unit_dirs(base_names, rules) | unit_dirs(head_names, rules))
    all_modules = module_dirs(all_dirs, rules)
    files = []
    for f in diff_files(repo, base, head):
        path = f["path"]
        files.append({
            "path": path,
            "group": group_of(path, all_dirs),
            "added": f["added"],
            "deleted": f["deleted"],
            "status": f["status"],
            "test": bool(rules.test and rules.test.search(path)),
            "doc": is_doc(path),
            "suggestion": suggest(rules, path, f["status"], f["similarity"]),
        })
    totals = code_totals(files)
    return {
        "base": git(repo, "rev-parse", base).strip(),
        "head": git(repo, "rev-parse", head).strip(),
        "files": files,
        "modules": all_modules,
        "changed_modules": sorted({f["group"] for f in files if f["group"] in all_modules}),
        "totals": {"files": totals.files, "lines": totals.lines},
        "anomaly_count": anomaly_count(settings, totals.lines),
        "dependencies": find_dependencies(repo, base, head, config),
    }


def require_object(value: object, what: str, source: str) -> dict:
    if not isinstance(value, dict):
        raise ImpactError(f"{source}: {what} must be an object")
    return value


def validate_collected(settings: dict, collected: object) -> None:
    data = require_object(collected, "the content", "collected.json")
    for key in ("base", "head", "files", "modules", "changed_modules", "anomaly_count", "dependencies"):
        if key not in data:
            raise ImpactError(f"collected.json lacks the key {key!r}")
    for f in data["files"]:
        require_object(f, "a file entry", "collected.json")
        for key in ("path", "group", "added", "deleted", "test", "doc", "suggestion"):
            if key not in f:
                raise ImpactError(f"collected.json: a file entry lacks the key {key!r}")
        suggestion = require_object(f["suggestion"], "a suggestion", "collected.json")
        if suggestion.get("level") not in settings["importance"]:
            raise ImpactError(f"collected.json: level {suggestion.get('level')!r} of {f['path']} is not in the impact scoring")
        if suggestion.get("kind") not in settings["kinds"]:
            raise ImpactError(f"collected.json: kind {suggestion.get('kind')!r} of {f['path']} is not in the impact scoring")
    for d in data["dependencies"]:
        require_object(d, "a dependency", "collected.json")
        for key in ("name", "version", "counted", "reason"):
            if key not in d:
                raise ImpactError(f"collected.json: a dependency lacks the key {key!r}")


def validate_judged(settings: dict, collected: dict, judged: object) -> None:
    data = require_object(judged, "the content", "judged.json")
    known = {f["path"] for f in collected["files"]}
    for path, j in require_object(data.get("files", {}), "files", "judged.json").items():
        require_object(j, f"the entry of {path}", "judged.json")
        if path not in known:
            raise ImpactError(f"judged.json: path not in collected files: {path}")
        if j.get("level") not in settings["importance"]:
            raise ImpactError(f"judged.json: unknown level {j.get('level')!r} for {path}")
        if j.get("kind") not in settings["kinds"]:
            raise ImpactError(f"judged.json: unknown kind {j.get('kind')!r} for {path}")
        if "label" in j and not isinstance(j["label"], str):
            raise ImpactError(f"judged.json: the label of {path} must be a string")
    for key in ("title", "summary"):
        if key in data and not isinstance(data[key], str):
            raise ImpactError(f"judged.json: {key} must be a string")
    purposes = require_object(data.get("dependencies", {}), "dependencies", "judged.json")
    if not all(isinstance(v, str) for v in purposes.values()):
        raise ImpactError("judged.json: each dependency purpose must be a string")
    anomalies = data.get("anomalies", [])
    if not isinstance(anomalies, list):
        raise ImpactError("judged.json: anomalies must be a list")
    checked = data.get("checked", [])
    if not isinstance(checked, list) or not all(isinstance(c, str) for c in checked):
        raise ImpactError("judged.json: checked must be a list of strings")
    if len(anomalies) > collected["anomaly_count"]:
        raise ImpactError(f"judged.json: {len(anomalies)} anomalies, at most {collected['anomaly_count']} allowed")
    for a in anomalies:
        require_object(a, "an anomaly", "judged.json")
        if "file" in a and not isinstance(a["file"], str):
            raise ImpactError("judged.json: the file of an anomaly must be a string")
        for key in ("title", "text"):
            if not isinstance(a.get(key), str):
                raise ImpactError(f"judged.json: an anomaly needs a text {key!r}")
        snippet = a.get("snippet", [])
        if not isinstance(snippet, list):
            raise ImpactError("judged.json: a snippet must be a list")
        for line in snippet:
            require_object(line, "a snippet line", "judged.json")
            if line.get("type") not in ("added", "deleted", "context"):
                raise ImpactError(f"judged.json: unknown snippet line type {line.get('type')!r}")
            if not isinstance(line.get("text"), str):
                raise ImpactError("judged.json: a snippet line needs a text")


def blast_radius(settings: dict, collected: dict, files: list[dict]) -> tuple[int, dict]:
    totals = code_totals(files)
    tests = code_totals([f for f in files if f["test"]])
    defined = bool(collected["modules"])
    parts = {
        "modules": threshold_level(settings, "modules", len(collected["changed_modules"])),
        "files": threshold_level(settings, "files", totals.files),
        "lines": threshold_level(settings, "lines", totals.lines),
    }
    level = max(v for k, v in parts.items() if defined or k != "modules")
    return level, {
        "level": level_name(level),
        "modules": {"value": len(collected["changed_modules"]), "total": len(collected["modules"]),
                    "defined": defined, "level": level_name(parts["modules"]) if defined else ""},
        "files": {"value": totals.files, "level": level_name(parts["files"])},
        "lines": {"value": totals.lines, "added": totals.added, "deleted": totals.deleted,
                  "level": level_name(parts["lines"])},
        "tests": {"files": tests.files, "lines": tests.lines},
    }


def group_files(files: list[dict]) -> list[dict]:
    by_group: dict[str, list[dict]] = {}
    for f in files:
        by_group.setdefault(f["group"], []).append(f)
    groups = []
    for name, group in by_group.items():
        group.sort(key=lambda f: (-f["score"], -(f["added"] + f["deleted"]), f["path"]))
        groups.append({"name": name, "score": sum(f["score"] for f in group), "files": group})
    groups.sort(key=lambda g: (-g["score"], -len(g["files"]), g["name"]))
    return groups


def build_report(settings: dict, collected: dict, judged: dict) -> dict:
    validate_collected(settings, collected)
    validate_judged(settings, collected, judged)
    j_files = judged.get("files", {})
    files = []
    for f in collected["files"]:
        j = j_files.get(f["path"])
        pick = j or f["suggestion"]
        files.append({
            "path": f["path"], "group": f["group"], "added": f["added"], "deleted": f["deleted"],
            "test": f["test"], "doc": f["doc"], "level": pick["level"], "kind": pick["kind"],
            "label": pick.get("label", ""), "judged": j is not None,
            "score": file_score(settings, pick["level"], pick["kind"]),
        })
    blast, blast_block = blast_radius(settings, collected, files)
    impact = score_impact(settings, files)
    top = top_importance(settings)
    deps_notes = judged.get("dependencies", {})
    deps = [dict(d, purpose=deps_notes.get(d["name"], "")) for d in collected["dependencies"]]
    dep_count = sum(1 for d in deps if d["counted"])
    dep_level = threshold_level(settings, "dependencies", dep_count)
    top_score = sum(f["score"] for f in files if f["level"] == top)
    return {
        "meta": {
            "title": judged.get("title", ""), "summary": judged.get("summary", ""),
            "base": collected["base"], "head": collected["head"],
        },
        "overall": level_name(combine(impact.level, blast, dep_level)),
        "blast": blast_block,
        "impact": {
            "level": level_name(impact.level), "value": impact.total,
            "floor_applied": impact.floor_applied, "top_importance": top,
            "top_share": round(100 * top_score / impact.total) if impact.total else 0,
        },
        "dependencies": {"level": level_name(dep_level), "count": dep_count, "items": deps},
        "groups": group_files(files),
        "anomalies": judged.get("anomalies", []),
        "anomaly_count": collected["anomaly_count"],
        "checked": judged.get("checked", []),
        "unjudged": sum(1 for f in files if not f["judged"]),
        "settings": settings,
    }


def one_line(text: str) -> str:
    return BREAKING_FOOTER.sub(r"\1", " ".join(text.split()))


def counted(number: int, noun: str) -> str:
    return f"{number} {noun}" if number == 1 else f"{number} {noun}s"


def summary_text(report: dict) -> str:
    blast, impact, dependencies = report["blast"], report["impact"], report["dependencies"]
    modules, lines = blast["modules"], blast["lines"]
    size = f"{modules['value']} of {counted(modules['total'], 'module')}" if modules["defined"] else "modules not defined"
    size += f", {counted(blast['files']['value'], 'code file')}, +{lines['added']} -{lines['deleted']} lines"
    affected = ", ".join(f"`{group['name']}`" for group in report["groups"][:SUMMARY_GROUPS])
    new = ", ".join(f"`{item['name']}` {item['version']}".strip() for item in dependencies["items"])
    anomalies = [
        f"  - {one_line(anomaly['title'])}" + (f" (`{anomaly['file']}`)" if anomaly.get("file") else "")
        for anomaly in report["anomalies"]
    ]
    text = one_line(report["meta"]["summary"])
    points = [
        *([f"- A defect can break: {text}"] if text else []),
        f"- Blast radius: {blast['level']} ({size})",
        f"- Impact: {impact['level']}" + (f". Most affected: {affected}" if affected else ""),
        f"- New dependencies: {dependencies['level']} ({new})" if new else "- New dependencies: none",
        *(["- Anomalies:", *anomalies] if anomalies else ["- Anomalies: none"]),
        *([f"- Scored by path rules only, not judged: {counted(report['unjudged'], 'file')}"] if report["unjudged"] else []),
    ]
    head = f"**{report['overall']}** overall, for commit `{report['meta']['head'][:8]}`."
    return "\n".join(["## Impact", "", head, "", *points]) + "\n"


def render(directory: Path) -> dict:
    settings = load_settings()
    collected = read_json(directory / "collected.json")
    judged_path = directory / "judged.json"
    judged = read_json(judged_path) if judged_path.exists() else {}
    report = build_report(settings, collected, judged)
    payload = json.dumps(report, indent=2)
    (directory / "data.json").write_text(payload)
    embedded = payload.replace("<", "\\u003c")
    (directory / "index.html").write_text(TEMPLATE.read_text().replace(PLACEHOLDER, embedded))
    (directory / SUMMARY).write_text(summary_text(report))
    return {
        "overall": report["overall"], "blast": report["blast"]["level"],
        "impact": report["impact"]["level"], "dependencies": report["dependencies"]["level"],
    }


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(prog="impact.py")
    sub = parser.add_subparsers(dest="command", required=True)
    c = sub.add_parser("collect")
    c.add_argument("--base", required=True)
    c.add_argument("--head", required=True)
    c.add_argument("--out", required=True)
    r = sub.add_parser("render")
    r.add_argument("--dir", required=True)
    m = sub.add_parser("modules")
    m.add_argument("--rev", default="HEAD")
    m.add_argument("--marker", action="append", default=[])
    m.add_argument("--folder", action="append", default=[])
    m.add_argument("--exclude")
    args = parser.parse_args(argv)
    try:
        if args.command == "modules":
            root = repo_root()
            given = {"moduleMarkers": args.marker, "moduleFolders": args.folder, "moduleExclude": args.exclude}
            config = {"paths": given} if args.marker or args.folder else load_config()
            rules = load_rules(config)
            for folder in module_dirs(sorted(unit_dirs(tree(root, args.rev), rules)), rules):
                print(folder)
        elif args.command == "collect":
            out = Path(args.out)
            out.mkdir(parents=True, exist_ok=True)
            data = collect(repo_root(), args.base, args.head, load_config())
            (out / "collected.json").write_text(json.dumps(data, indent=2))
            print(str(out / "collected.json"))
        else:
            print(json.dumps(render(Path(args.dir))))
    except (ImpactError, OSError, re.error) as error:
        print(f"impact.py: {error}", file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main())
