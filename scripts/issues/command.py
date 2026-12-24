from __future__ import annotations

import os
import subprocess


class Failure(Exception):
    pass


def run(*command: str, timeout: int = 120, env: dict[str, str] | None = None) -> str:
    name = os.path.basename(command[0])
    try:
        completed = subprocess.run(
            command,
            capture_output=True,
            text=True,
            timeout=timeout,
            stdin=subprocess.DEVNULL,
            env={**os.environ, **(env or {})},
        )
    except FileNotFoundError as error:
        raise Failure(f"{name} is not installed or not on the PATH") from error
    except subprocess.TimeoutExpired as error:
        raise Failure(f"{name} gave no answer in {timeout} s") from error
    if completed.returncode != 0:
        detail = (completed.stderr.strip() or completed.stdout.strip()).splitlines()
        raise Failure(f"{name} {command[1] if len(command) > 1 else ''} failed: {detail[-1] if detail else completed.returncode}")
    return completed.stdout
