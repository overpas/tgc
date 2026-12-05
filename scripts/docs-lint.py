#!/usr/bin/env python3
from __future__ import annotations

import json
import re
import subprocess
import sys
from pathlib import Path


CONFIG = ".agent-kit/config.json"
MANIFEST = ".agent-kit/manifest.json"
BEGIN = "<!-- agent-kit:begin -->"
END = "<!-- agent-kit:end -->"
SOURCES = ("user", "external", "measured")
REASON = re.compile(
    r"\b(?:why|because|so that|since|otherwise|to avoid|or else|unless|until|so)\b", re.IGNORECASE
)
CHECKS = (
    ("version", re.compile(r"(?<![\d.])\d+\.\d+\.\d+(?![\d.]*\d)")),
    ("count", re.compile(
        r"\b(?:two|three|four|five|six|seven|eight|nine|ten|\d+) "
        r"(?:calls|methods|functions|classes|modules|screens|files|fields|properties|parameters|tables|columns)\b",
        re.IGNORECASE,
    )),
    ("now", re.compile(r"\b(?:currently|today|at the moment|for now|right now|as of now)\b", re.IGNORECASE)),
    ("transcript", re.compile(
        r"\bthe user (?:said|objected|found|told)\b|\bin the [\w -]{1,40} session\b",
        re.IGNORECASE,
    )),
)
RULE = re.compile(r"\b(?:never|always|must|do not|don't)\b", re.IGNORECASE)
BACKTICK = re.compile(r"`([^`]+)`")
QUOTED = re.compile(r"\"[^\"]*\"")
IDENTIFIER = re.compile(r"\b[A-Z][a-z0-9]+(?:[A-Z][A-Za-z0-9]*)+\b|\b[A-Z][a-z0-9]{2,}\b")
LINK = re.compile(r"\]\(([^)\s]+)\)")
SOURCE = re.compile(r"\bSource:\s*(\w+)")
ENFORCED = "Enforced by:"


def git(root, *arguments):
    return subprocess.run(["git", "-C", str(root), *arguments], capture_output=True, text=True, check=True).stdout


def docs_config(root):
    path = root / CONFIG
    return json.loads(path.read_text(encoding="utf-8")).get("docs", {}) if path.exists() else {}


def code_names(root, suffixes):
    return {Path(path).stem for path in git(root, "ls-files").splitlines() if suffixes and path.endswith(tuple(suffixes))}


def items(text):
    item = []
    fenced = False
    for number, line in enumerate(text.splitlines(), 1):
        if line.lstrip().startswith("```"):
            fenced = not fenced
            continue
        if fenced:
            continue
        starts = re.match(r"\s*(?:[-*|]|\d+\.)\s", line) or not line.strip() or line.startswith("#")
        if starts and item:
            yield item
            item = []
        if line.strip():
            item.append((number, line))
    if item:
        yield item


def code_findings(number, text, names, module):
    for code in BACKTICK.findall(text):
        if module and module.match(code):
            yield number, "code-name", code
        for word in IDENTIFIER.findall(code):
            if word in names:
                yield number, "code-name", word


def reference_findings(number, text, base):
    for target in LINK.findall(text):
        path = target.split("#", 1)[0]
        if path and not re.match(r"[a-z]+:", path) and base is not None and not (base / path).exists():
            yield number, "link", target
    for source in SOURCE.findall(text):
        if source not in SOURCES:
            yield number, "source", source


def lint(text, names, base=None, module=None):
    findings = []
    for item in items(text):
        joined = " ".join(line for _, line in item)
        enforced = False
        for number, line in item:
            plain = QUOTED.sub('""', line)
            before, marker, after = line.partition(ENFORCED)
            if marker or enforced:
                for code in BACKTICK.findall(after if marker else line):
                    if IDENTIFIER.fullmatch(code) and code not in names:
                        findings.append((number, "enforced-by", code))
            findings.extend(code_findings(number, "" if enforced else before, names, module))
            enforced = enforced or bool(marker)
            findings.extend(reference_findings(number, line, base))
            for check, pattern in CHECKS:
                findings.extend((number, check, match.group(0)) for match in pattern.finditer(plain))
        first_number, first_line = item[0]
        is_rule = RULE.search(QUOTED.sub('""', joined)) and not REASON.search(joined)
        if is_rule and not first_line.startswith(("#", "|")):
            findings.append((first_number, "no-reason", first_line.strip()))
    return sorted(set(findings))


def kit_files(root):
    path = root / MANIFEST
    return set(json.loads(path.read_text(encoding="utf-8")).get("files", {})) if path.is_file() else None


def without_kit_block(text):
    start, end = text.find(BEGIN), text.find(END)
    if start < 0 or end < start:
        return text
    return text[:start] + "\n" * text.count("\n", start, end) + text[end:]


def staged_markdown(root, kit):
    paths = git(root, "diff", "--cached", "--name-only", "--diff-filter=ACMR").splitlines()
    return [path for path in paths if path.endswith(".md") and path not in kit]


def main(argv):
    root = Path(git(Path.cwd(), "rev-parse", "--show-toplevel").strip())
    config = docs_config(root)
    names = code_names(root, config.get("codeSuffixes", []))
    module = re.compile(config["modulePattern"]) if config.get("modulePattern") else None
    if argv:
        documents = [(path, Path(path).read_text(encoding="utf-8"), Path(path).resolve().parent) for path in argv]
    else:
        kit = kit_files(root)
        documents = [(path, git(root, "show", f":{path}"), (root / path).parent) for path in staged_markdown(root, kit or set())]
        if kit is not None:
            documents = [(path, without_kit_block(text), base) for path, text, base in documents]
    for path, text, base in documents:
        for number, check, detail in lint(text, names, base, module):
            print(f"{path}:{number}: [{check}] {detail}")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
