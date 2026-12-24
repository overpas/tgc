from __future__ import annotations

import os
import plistlib
import shlex
import shutil
import signal
import sys
from pathlib import Path

from command import Failure, run
from github import URL, branch


LABEL = "com.github.overpas.tgc-issues"
DESKTOP_APP = "/Claude.app/Contents/MacOS/Claude"
NO_TERMINAL = "??"
NOTIFICATION = "on run argv\ndisplay notification (item 1 of argv) with title \"tgc issue loop\"\nend run"


def main_checkout() -> Path:
    common = run("git", "-C", str(Path(__file__).resolve().parent), "rev-parse", "--path-format=absolute", "--git-common-dir")
    return Path(common.strip()).parent


def identity(pid: str) -> str:
    try:
        return run("ps", "-o", "pid=,lstart=", "-p", pid, env={"LC_ALL": "C"}).strip()
    except Failure:
        return ""


class Machine:
    def __init__(self, root: Path, folder: Path, projects: Path) -> None:
        self.root = root
        self.folder = folder
        self.projects = projects

    def worktree(self, number: int) -> Path:
        return self.root / ".claude/worktrees" / branch(number)

    def process_file(self, number: int) -> Path:
        return self.folder / f"{branch(number)}.process"

    def process(self, path: Path) -> int | None:
        saved = path.read_text(encoding="utf-8").strip() if path.is_file() else ""
        if not saved:
            return None
        pid = saved.split()[0]
        return int(pid) if identity(pid) == saved else None

    def running(self, number: int) -> bool:
        return self.process(self.process_file(number)) is not None

    def stop(self, number: int) -> None:
        pid = self.process(self.process_file(number))
        if pid is not None:
            os.kill(pid, signal.SIGTERM)

    def claude_open(self) -> bool:
        own = {self.process(path) for path in self.folder.glob("*.process")}
        for line in run("ps", "-axo", "pid=,tty=,comm=").splitlines():
            pid, terminal, command = line.split(None, 2)
            if command.endswith(DESKTOP_APP):
                return True
            if os.path.basename(command) == "claude" and terminal != NO_TERMINAL and int(pid) not in own:
                return True
        return False

    def last_activity(self, session: str, started: float) -> float:
        files = [*self.projects.glob(f"*/{session}.jsonl"), *self.projects.glob(f"*/{session}/**/*")]
        return max([started, *(path.stat().st_mtime for path in files if path.is_file())])

    def check_claude(self) -> None:
        run("claude", "auth", "status")

    def git(self, *arguments: str, folder: Path | None = None) -> str:
        return run("git", "-C", str(folder or self.root), *arguments, timeout=300)

    def ensure_worktree(self, number: int) -> Path:
        path = self.worktree(number)
        if path.is_dir():
            return path
        name = branch(number)
        if self.git("branch", "--list", name).strip():
            self.git("worktree", "add", str(path), name)
            return path
        self.git("fetch", URL, "+refs/heads/main:refs/remotes/origin/main")
        self.git("worktree", "add", "--no-track", "-b", name, str(path), "origin/main")
        return path

    def remove_worktree(self, number: int, pull: int) -> bool:
        path = self.worktree(number)
        if not path.is_dir():
            return True
        if self.git("status", "--porcelain", folder=path).strip():
            return False
        self.git("fetch", URL, f"refs/pull/{pull}/head", folder=path)
        if self.git("rev-list", "HEAD", branch(number), "--not", "FETCH_HEAD", folder=path).strip():
            return False
        self.git("worktree", "remove", str(path))
        self.git("branch", "-D", branch(number))
        return True

    def session_script(self, number: int, session: str) -> Path:
        claude = shutil.which("claude")
        if claude is None:
            raise Failure("claude is not installed or not on the PATH")
        self.folder.mkdir(parents=True, exist_ok=True)
        process = self.process_file(number)
        process.unlink(missing_ok=True)
        script = self.folder / f"{branch(number)}.command"
        command = [claude, "--session-id", session, "--permission-mode", "auto", f"/handle-issue {number}"]
        script.write_text(
            "#!/bin/zsh\n"
            f"cd {shlex.quote(str(self.worktree(number)))} || exit 1\n"
            f"LC_ALL=C ps -o pid=,lstart= -p $$ > {shlex.quote(str(process))}\n"
            f"exec {shlex.join(command)}\n",
            encoding="utf-8",
        )
        script.chmod(0o700)
        return script

    def open_session(self, number: int, session: str) -> None:
        self.ensure_worktree(number)
        run("open", "-a", "Terminal", str(self.session_script(number, session)))

    def notify(self, text: str) -> None:
        run("osascript", "-e", NOTIFICATION, text)


class LaunchAgent:
    def __init__(self, root: Path, log: Path) -> None:
        self.root = root
        self.log = log
        self.path = Path.home() / "Library/LaunchAgents" / f"{LABEL}.plist"
        self.domain = f"gui/{os.getuid()}"

    def install(self) -> None:
        script = self.root / "scripts/issues/loop.py"
        if not script.is_file():
            raise Failure(f"{script} does not exist. Merge the branch and update the main checkout first")
        folders = []
        for program in ("gh", "claude"):
            found = shutil.which(program)
            if found is None:
                raise Failure(f"{program} is not installed or not on the PATH")
            folders.append(os.path.dirname(found))
        self.log.parent.mkdir(parents=True, exist_ok=True)
        self.path.parent.mkdir(parents=True, exist_ok=True)
        with open(self.path, "wb") as handle:
            plistlib.dump(
                {
                    "Label": LABEL,
                    "ProgramArguments": [sys.executable, str(script), "tick"],
                    "EnvironmentVariables": {"PATH": ":".join([*folders, "/usr/bin", "/bin", "/usr/sbin", "/sbin"])},
                    "RunAtLoad": True,
                    "StartInterval": 60,
                    "StandardOutPath": str(self.log),
                    "StandardErrorPath": str(self.log),
                },
                handle,
            )
        self.unload()
        run("launchctl", "bootstrap", self.domain, str(self.path))

    def unload(self) -> None:
        try:
            run("launchctl", "bootout", f"{self.domain}/{LABEL}")
        except Failure:
            return

    def uninstall(self) -> None:
        self.unload()
        self.path.unlink(missing_ok=True)
