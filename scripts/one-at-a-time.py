#!/usr/bin/env python3
from __future__ import annotations

import fcntl
import os
import sys


def main(command: list[str]) -> int:
    if len(command) < 2:
        print("usage: one-at-a-time.py <lock name> <command> [<argument> ...]", file=sys.stderr)
        return 2
    name, *command = command
    lock = os.open(f"/tmp/tgc-{name}-{os.getuid()}.lock", os.O_CREAT | os.O_RDWR, 0o600)
    fcntl.flock(lock, fcntl.LOCK_EX)
    os.set_inheritable(lock, True)
    os.execvp(command[0], command)


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
