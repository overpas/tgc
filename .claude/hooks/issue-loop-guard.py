#!/usr/bin/env python3
from __future__ import annotations

import json
import re
import shlex
import sys
from pathlib import Path


START_SESSION = "mcp__ccd_session__start_session"
READY = "agent:ready"
HANDLE = "/handle"
SEPARATORS = re.compile(r"[;&|()]+")
BODY_PREFIX = re.compile(r"(?:--body=|-b|body=)")
LABEL_OPTIONS = ("--add-label", "--label", "-l")
OFFER = "Do not offer work that is outside the task. Search the open GitHub issues, create an issue from the template if there is none, and continue the task"
APPROVAL = "Only the user approves an issue. Do not post /handle and do not set agent:ready: tell the user that the issue waits for the approval"


def deny(reason):
    print(json.dumps({"hookSpecificOutput": {"hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": reason}}))


def segments(command):
    lexer = shlex.shlex(command.replace("\n", " ; "), posix=True, punctuation_chars=True)
    lexer.whitespace_split = True
    segment = []
    for word in lexer:
        if SEPARATORS.fullmatch(word):
            yield segment
            segment = []
        else:
            segment.append(word)
    yield segment


def gh_arguments(segment):
    for index, word in enumerate(segment):
        if word.rsplit("/", 1)[-1] == "gh":
            return segment[index + 1:]
    return []


def sets_ready(arguments):
    if arguments[:1] == ["api"]:
        return any(READY in argument for argument in arguments) and any(
            argument.startswith(("-f", "-F", "-X", "--field", "--raw-field", "--method", "--input")) for argument in arguments
        )
    if arguments[1:2] not in (["edit"], ["create"]):
        return False
    pairs = zip(arguments, arguments[1:] + [""])
    return any(
        READY in (following if argument in LABEL_OPTIONS else argument)
        for argument, following in pairs
        if argument in LABEL_OPTIONS or argument.startswith(tuple(f"{option}=" for option in LABEL_OPTIONS))
    )


def is_handle(word, folder):
    if BODY_PREFIX.sub("", word, count=1).strip() == HANDLE:
        return True
    path = folder / word.split("=", 1)[-1].lstrip("@")
    try:
        return path.stat().st_size < 100 and path.read_text(encoding="utf-8").strip() == HANDLE
    except (OSError, ValueError):
        return False


def approves(command, folder):
    try:
        parts = list(segments(command))
    except ValueError:
        parts = [command.split()]
    calls = [arguments for arguments in map(gh_arguments, parts) if arguments]
    if any(sets_ready(arguments) for arguments in calls):
        return True
    if not any("comment" in arguments[1:2] or arguments[0] == "api" for arguments in calls):
        return False
    lines = [line for line in command.splitlines() if line.strip() == HANDLE]
    return bool(lines) or any(is_handle(word, folder) for part in parts for word in part)


def main():
    try:
        event = json.loads(sys.stdin.read())
    except ValueError:
        return 0
    if not isinstance(event, dict):
        return 0
    values = event.get("tool_input") or {}
    if event.get("tool_name") == START_SESSION and values.get("initiation") == "own_initiative":
        deny(OFFER)
    elif event.get("tool_name") == "Bash" and approves(values.get("command") or "", Path(event.get("cwd") or ".")):
        deny(APPROVAL)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
