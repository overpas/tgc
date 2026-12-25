#!/usr/bin/env python3
from __future__ import annotations

import argparse
import fnmatch
import hashlib
import json
import os
import re
import shutil
import signal
import subprocess
import sys
import time
from pathlib import Path


CONFIG = ".agent-kit/config.json"
KIT_PROTECTED = (
    ".claude/**",
    ".agent-kit/**",
    ".gitignore",
    "AGENTS.md",
    "CLAUDE.md",
    "docs/decisions/**",
    "scripts/feature-factory/**",
    "scripts/impact-analysis/**",
    "scripts/versioning/**",
    "scripts/docs-lint.py",
)
SPEC_FILES = ("business-spec.md", "tech-design.md")
DRIFT_CHECK = ".agent-kit/check.py"
SLUG = re.compile(r"[a-z0-9][a-z0-9-]*")
RUN = re.compile(r"[A-Za-z0-9][A-Za-z0-9._-]*")
ANSI = re.compile(r"\x1b\[[0-9;]*[A-Za-z]")
NOISE = re.compile(r"\b\d+(?:\.\d+)?\s?(?:ms|s|m|h)\b|\b\d{1,2}:\d{2}:\d{2}(?:\.\d+)?\b|0x[0-9a-fA-F]+")
ENV_LINE = re.compile(r"([A-Za-z_][A-Za-z0-9_]*)=(.*)")
DEFAULT_TIMEOUT = 3600
DEVICE_UP_TIMEOUT = 1800
DEVICE_TIMEOUT = 300
PORT_TIMEOUT = 120
FALLBACK_LINES = 40
WAIT_SECONDS = 540
MAX_EXCERPT_LINES = 80
MAX_EXCERPT_CHARS = 8000


class Error(Exception):
    pass


class EnvError(Exception):
    pass


def git(root, *arguments):
    completed = subprocess.run(["git", "-C", str(root), *arguments], capture_output=True, text=True)
    if completed.returncode != 0:
        raise Error(f"git {' '.join(arguments)}: {completed.stderr.strip()}")
    return completed.stdout


def repo_root():
    return Path(git(Path.cwd(), "rev-parse", "--show-toplevel").strip())


def write_json(path, value):
    temporary = path.with_name(f".{path.name}.tmp")
    temporary.write_text(json.dumps(value, indent=2) + "\n", encoding="utf-8")
    os.replace(temporary, path)


def parse_config(text, source):
    try:
        config = json.loads(text)
    except ValueError as error:
        raise Error(f"{source} is not valid JSON: {error}") from error
    if not isinstance(config, dict):
        raise Error(f"{source} must hold an object")
    ids = [gate.get("id") for gate in config.get("gates", [])]
    if "integrity" in ids or len(ids) != len(set(ids)) or not all(isinstance(gate, str) and SLUG.fullmatch(gate) for gate in ids):
        raise Error(f"{source}: each gate needs a unique id of lowercase words joined by hyphens, other than integrity")
    return config


def load_config(root):
    path = Path(root) / CONFIG
    if not path.exists():
        raise Error(f"{CONFIG} is missing: fill in the agent kit stub")
    return parse_config(path.read_text(encoding="utf-8"), CONFIG)


def gate_specs(config):
    return {gate["id"]: gate for gate in config.get("gates", [])}


def catalog(config):
    return ["integrity", *gate_specs(config)]


def ordered(gates, config):
    known = catalog(config)
    unknown = sorted(set(gates) - set(known))
    if unknown:
        raise Error(f"unknown gates: {', '.join(unknown)}")
    return [gate for gate in known if gate in gates]


def matches(path, pattern):
    target = path if "/" in pattern else path.rsplit("/", 1)[-1]
    return fnmatch.fnmatchcase(target, pattern)


def allowed(path, patterns):
    return any(matches(path, pattern) for pattern in patterns)


def pattern(config, name):
    value = config.get("integrity", {}).get(name)
    return re.compile(value) if value else None


def code_file(path, config):
    return path.endswith(tuple(config.get("integrity", {}).get("codeSuffixes", [])))


def resolve(command, root):
    if not command:
        raise Error("a port command is empty")
    head = command[0]
    if "/" in head and not os.path.isabs(head):
        head = str(Path(root) / head)
    return [head, *command[1:]]


def port(command, root, *arguments, env=None, timeout=PORT_TIMEOUT):
    try:
        return subprocess.run([*resolve(command, root), *arguments], cwd=root, capture_output=True, text=True, env=env, timeout=timeout)
    except subprocess.TimeoutExpired:
        return None
    except OSError as error:
        return subprocess.CompletedProcess(command, 127, "", str(error))


def problem_lines(completed):
    if completed is None:
        return ["the check did not finish in time"]
    if completed.returncode == 0:
        return []
    return [line for line in completed.stdout.splitlines() if line.strip()] or [completed.stderr.strip() or f"the check failed with exit code {completed.returncode}"]


def added_lines(root, base):
    path = None
    in_hunk = False
    diff = git(root, "-c", "core.quotePath=false", "diff", "-U0", "--no-color", "--no-ext-diff", f"{base}..HEAD")
    for line in diff.splitlines():
        if line.startswith("diff --git "):
            path = None
            in_hunk = False
        elif not in_hunk and line.startswith("+++ "):
            path = line[6:] if line.startswith("+++ b/") else None
        elif line.startswith("@@"):
            in_hunk = True
        elif in_hunk and line.startswith("+") and path is not None:
            yield path, line[1:]


def added_code_lines(root, base, config):
    return sum(code_file(path, config) for path, _ in added_lines(root, base))


def leaked_secrets(root, base, config):
    command = config.get("integrity", {}).get("secretScan")
    if not command:
        return []
    completed = port(command, root, "--base", base, timeout=DEFAULT_TIMEOUT)
    if completed is None:
        return ["the secret scan did not finish in time"]
    return [line for line in completed.stdout.splitlines() if line.strip()]


def drifted(root):
    if not (Path(root) / DRIFT_CHECK).exists():
        return []
    completed = subprocess.run([sys.executable, str(Path(root) / DRIFT_CHECK)], cwd=root, capture_output=True, text=True)
    return [] if completed.returncode == 0 else [line for line in completed.stdout.splitlines() if line.strip()] or ["the drift check failed"]


def integrity(root, base, slug, allow, config):
    problems = []
    status = git(root, "status", "--porcelain", "--untracked-files=all").rstrip()
    if status:
        problems.append("uncommitted changes:\n" + status)
    if git(root, "rev-parse", "HEAD").strip() == base:
        problems.append("no commits after the base")
    rules = config.get("integrity", {})
    protected = KIT_PROTECTED + tuple(rules.get("protected", [])) + tuple(f"docs/features/{slug}/{name}" for name in SPEC_FILES)
    test_path, baseline, key_file, forbidden = (pattern(config, name) for name in ("testPath", "baseline", "keyFile", "forbiddenLine"))
    changes = git(root, "-c", "core.quotePath=false", "diff", "--name-status", "-M", f"{base}..HEAD")
    for line in changes.splitlines():
        kind, *paths = line.split("\t")
        for path in paths:
            if allowed(path, protected) and not allowed(path, allow):
                problems.append(f"protected path changed: {path}")
        old, new = paths[0], paths[-1]
        if kind[0] in "DR" and test_path and test_path.search(old) and not allowed(old, allow):
            problems.append(f"test file {'deleted' if kind[0] == 'D' else 'renamed'}: {old}")
        if kind[0] in "ACR" and baseline and baseline.search(new):
            problems.append(f"baseline file added: {new}")
        if kind[0] in "ACR" and key_file and key_file.search(new):
            problems.append(f"key file added: {new}")
    if forbidden:
        for path, line in added_lines(root, base):
            if code_file(path, config) and forbidden.search(line):
                problems.append(f"forbidden line added in {path}: {line.strip()}")
    problems.extend(leaked_secrets(root, base, config))
    problems.extend(drifted(root))
    return list(dict.fromkeys(problems))


def bounded(lines):
    unique = []
    for line in lines:
        if not unique or unique[-1] != line:
            unique.append(line)
    return "\n".join(unique[:MAX_EXCERPT_LINES])[:MAX_EXCERPT_CHARS]


def fingerprint(lines, root):
    prefix = f"{root}/"
    normalized = [NOISE.sub("#", ANSI.sub("", line)).replace(prefix, "").strip() for line in lines]
    text = "\n".join(line for line in normalized if line)
    return hashlib.sha256(text.encode()).hexdigest()[:16]


def excerpt(text, rule):
    rule = rule or {}
    start, stop, skip, pick = (re.compile(rule[name]) if rule.get(name) else None for name in ("start", "stop", "skip", "pick"))
    lines = ANSI.sub("", text).splitlines()
    picked = []
    inside = False
    for line in lines:
        if start and start.search(line):
            inside = True
        elif stop and stop.search(line):
            inside = False
        if skip and skip.search(line):
            continue
        if inside or (pick and pick.search(line)):
            picked.append(line)
    if rule.get("last"):
        picked = picked[-rule["last"]:]
    return picked or lines[-rule.get("fallback", FALLBACK_LINES):]


def device_spec(config, name):
    devices = config.get("devices", {})
    if name not in devices:
        raise Error(f"unknown device: {name}")
    return devices[name]


def device_preflight(root, config, name):
    return problem_lines(port(device_spec(config, name)["command"], root, "preflight"))


def preflight(root, gates, demo, config):
    problems = {}
    specs = gate_specs(config)
    for gate in gates:
        if gate == "integrity":
            command = config.get("integrity", {}).get("preflight")
            found = problem_lines(port(command, root)) if command else []
        else:
            spec = specs[gate]
            found = device_preflight(root, config, spec["device"]) if spec.get("device") else []
            if spec.get("preflight"):
                found.extend(problem_lines(port(spec["preflight"], root)))
        if found:
            problems[gate] = found
    platforms = config.get("demo", {}).get("platforms", {})
    for platform in demo:
        spec = platforms[platform]
        found = device_preflight(root, config, spec["device"]) if spec.get("device") else []
        if spec.get("preflight"):
            found.extend(problem_lines(port(spec["preflight"], root)))
        if found:
            problems[f"demo-{platform}"] = found
    return problems


def alive(pid):
    try:
        os.kill(pid, 0)
    except ProcessLookupError:
        return False
    except PermissionError:
        return True
    return True


def lock_path(root):
    return Path(git(root, "rev-parse", "--path-format=absolute", "--git-common-dir").strip()) / "e2e.lock"


def acquire_lock(root, log):
    path = lock_path(root)
    while True:
        try:
            path.mkdir()
        except FileExistsError:
            try:
                holder = int((path / "pid").read_text().strip())
            except (OSError, ValueError):
                holder = None
            if holder is not None and not alive(holder):
                shutil.rmtree(path, ignore_errors=True)
                continue
            log(f"waiting for the e2e device lock held by process {holder or 'unknown'}: {path}")
            time.sleep(10)
            continue
        (path / "pid").write_text(str(os.getpid()))
        return path


def release_lock(path):
    try:
        if (path / "pid").read_text().strip() == str(os.getpid()):
            shutil.rmtree(path, ignore_errors=True)
    except OSError:
        pass


def stop_group(process):
    try:
        os.killpg(process.pid, signal.SIGTERM)
        process.wait(timeout=30)
    except subprocess.TimeoutExpired:
        os.killpg(process.pid, signal.SIGKILL)
        process.wait()
    except ProcessLookupError:
        pass


class Device:

    def __init__(self, root, config, name, log):
        self.root = root
        self.config = config
        self.name = name
        self.spec = device_spec(config, name)
        self.log = log

    def call(self, action, env=None, timeout=DEVICE_TIMEOUT):
        return port(self.spec["command"], self.root, action, env=env, timeout=timeout)

    def clear_others(self):
        for other in self.config.get("devices", {}):
            if other != self.name:
                Device(self.root, self.config, other, self.log).call("clear", timeout=self.spec.get("clearTimeout", DEVICE_TIMEOUT))

    def up(self):
        timeout = self.spec.get("upTimeout", DEVICE_UP_TIMEOUT)
        completed = self.call("up", timeout=timeout)
        if completed is None:
            raise EnvError(f"the {self.name} device did not start in {timeout} s")
        if completed.stderr.strip():
            self.log(completed.stderr.rstrip())
        if completed.returncode != 0:
            reasons = completed.stderr.strip().splitlines() or [f"exit code {completed.returncode}"]
            raise EnvError(f"the {self.name} device did not start: {reasons[-1]}")
        return dict(match.groups() for match in map(ENV_LINE.fullmatch, completed.stdout.splitlines()) if match)

    def alive(self, env):
        completed = self.call("alive", env=env)
        return completed is not None and completed.returncode == 0

    def release(self):
        self.call("release", timeout=self.spec.get("releaseTimeout", DEVICE_TIMEOUT))


def run_command(command, root, log, timeout, env):
    with open(log, "a", encoding="utf-8", errors="replace") as handle:
        handle.write(f"$ {' '.join(command)}\n")
        handle.flush()
        process = subprocess.Popen(
            command,
            cwd=root,
            stdin=subprocess.DEVNULL,
            stdout=handle,
            stderr=subprocess.STDOUT,
            env=env,
            start_new_session=True,
        )
        try:
            return process.wait(timeout=timeout)
        except subprocess.TimeoutExpired:
            stop_group(process)
            handle.write(f"\ntimed out after {timeout} s\n")
            return None


def outcome(gate, status, exit_code, lines, log, started, root):
    return {
        "id": gate,
        "status": status,
        "exitCode": exit_code,
        "durationSec": round(time.monotonic() - started),
        "log": str(log.relative_to(root)) if log is not None else None,
        "fingerprint": fingerprint(lines, root) if status == "fail" else "",
        "excerpt": bounded(lines) if status != "pass" else "",
    }


def run_on_device(spec, command, root, log, note, config):
    device = Device(root, config, spec["device"], note)
    lock = acquire_lock(root, note)
    try:
        device.clear_others()
        env = dict(os.environ, E2E_DEVICE_LOCK_HELD="1")
        env.update(device.up())
        code = run_command(command, root, log, spec.get("timeout", DEFAULT_TIMEOUT), env)
        for _ in range(spec.get("retries", 0)):
            if code in (0, None):
                break
            with open(log, "a", encoding="utf-8") as handle:
                handle.write("\nretrying once\n")
            if not device.alive(env):
                device.release()
                env.update(device.up())
            code = run_command(command, root, log, spec.get("timeout", DEFAULT_TIMEOUT), env)
        return code
    finally:
        device.release()
        release_lock(lock)


def run_plain(spec, command, root, log):
    code = run_command(command, root, log, spec.get("timeout", DEFAULT_TIMEOUT), dict(os.environ))
    for _ in range(spec.get("retries", 0)):
        if code in (0, None):
            break
        with open(log, "a", encoding="utf-8") as handle:
            handle.write("\nretrying once\n")
        code = run_command(command, root, log, spec.get("timeout", DEFAULT_TIMEOUT), dict(os.environ))
    return code


def run_gate(gate, request, run_dir, config):
    root = Path(request["root"])
    log = run_dir / f"{gate}.log"
    started = time.monotonic()

    def note(message):
        with open(log, "a", encoding="utf-8") as handle:
            handle.write(f"{message}\n")

    if gate == "integrity":
        problems = integrity(root, request["base"], request["slug"], request["allow"], config)
        log.write_text("".join(f"{problem}\n" for problem in problems), encoding="utf-8")
        lines = [line for problem in problems for line in problem.splitlines()]
        return outcome(gate, "fail" if problems else "pass", 1 if problems else 0, lines, log, started, root)
    spec = gate_specs(config)[gate]
    command = resolve(spec["command"], root)
    try:
        code = run_on_device(spec, command, root, log, note, config) if spec.get("device") else run_plain(spec, command, root, log)
    except EnvError as error:
        note(str(error))
        return outcome(gate, "env-error", None, [str(error)], log, started, root)
    text = log.read_text(encoding="utf-8", errors="replace")
    if code == 0:
        return outcome(gate, "pass", 0, [], log, started, root)
    lines = excerpt(text, spec.get("excerpt"))
    if spec.get("envError") and re.search(spec["envError"], text):
        return outcome(gate, "env-error", None, lines, log, started, root)
    return outcome(gate, "fail", 124 if code is None else code, lines, log, started, root)


def skip_reason(gate, results, config):
    def failed(other):
        return other in results and results[other]["status"] != "pass"

    if gate == "integrity":
        return None
    if failed("integrity"):
        return "skipped: integrity failed"
    needs = gate_specs(config)[gate].get("needs", [])
    if any(failed(other) for other in needs):
        return f"skipped: {needs[0]} failed" if len(needs) == 1 else "skipped: an earlier gate failed"
    return None


def skipped(gate, reason):
    return {"id": gate, "status": "skipped", "exitCode": None, "durationSec": 0, "log": None, "fingerprint": "", "excerpt": reason}


def work(run_dir):
    request = json.loads((run_dir / "request.json").read_text(encoding="utf-8"))
    config = parse_config((run_dir / "config.json").read_text(encoding="utf-8"), "config.json")
    root = Path(request["root"])
    results = {}
    problems = preflight(root, request["gates"], [], config)
    for gate in request["gates"]:
        write_json(run_dir / "status.json", {"status": "running", "run": request["run"], "gate": gate, "done": list(results)})
        if gate in problems:
            results[gate] = {**skipped(gate, "\n".join(problems[gate])), "status": "env-error"}
        elif problems:
            results[gate] = skipped(gate, "skipped: the environment is not ready")
        elif skip_reason(gate, results, config):
            results[gate] = skipped(gate, skip_reason(gate, results, config))
        else:
            results[gate] = run_gate(gate, request, run_dir, config)
    write_json(
        run_dir / "result.json",
        {
            "status": "done",
            "run": request["run"],
            "base": request["base"],
            "head": request["head"],
            "addedLines": added_code_lines(root, request["base"], config),
            "gates": list(results.values()),
        },
    )


def start(arguments):
    root = repo_root()
    if not SLUG.fullmatch(arguments.slug):
        raise Error(f"invalid slug: {arguments.slug}")
    if not RUN.fullmatch(arguments.run):
        raise Error(f"invalid run label: {arguments.run}")
    base = git(root, "rev-parse", "--verify", f"{arguments.base}^{{commit}}").strip()
    config_text = git(root, "show", f"{base}:{CONFIG}")
    gates = ordered(arguments.gates, parse_config(config_text, f"{CONFIG} of the base"))
    run_dir = root / "build" / "feature-factory" / arguments.slug / arguments.run
    if run_dir.exists():
        shutil.rmtree(run_dir)
    run_dir.mkdir(parents=True)
    (run_dir / "gates.py").write_text(git(root, "show", f"{base}:scripts/feature-factory/gates.py"), encoding="utf-8")
    (run_dir / "config.json").write_text(config_text, encoding="utf-8")
    request = {
        "root": str(root),
        "base": base,
        "head": git(root, "rev-parse", "HEAD").strip(),
        "slug": arguments.slug,
        "run": arguments.run,
        "gates": gates,
        "allow": arguments.allow,
    }
    write_json(run_dir / "request.json", request)
    write_json(run_dir / "status.json", {"status": "running", "run": arguments.run, "gate": None, "done": []})
    with open(run_dir / "runner.log", "w", encoding="utf-8") as handle:
        process = subprocess.Popen(
            [sys.executable, str(run_dir / "gates.py"), "run", str(run_dir)],
            cwd=root,
            stdin=subprocess.DEVNULL,
            stdout=handle,
            stderr=subprocess.STDOUT,
            start_new_session=True,
        )
    (run_dir / "worker.pid").write_text(str(process.pid), encoding="utf-8")
    relative = run_dir.relative_to(root)
    print(json.dumps({"status": "started", "run": arguments.run, "dir": str(relative), "wait": f"python3 {relative}/gates.py wait"}))
    return 0


def wait(arguments):
    run_dir = Path(__file__).resolve().parent
    if not (run_dir / "request.json").exists():
        raise Error("wait runs only from the copy in a run directory, as printed by start")
    run = json.loads((run_dir / "request.json").read_text(encoding="utf-8"))["run"]
    deadline = time.monotonic() + arguments.seconds
    while True:
        result = run_dir / "result.json"
        if result.exists():
            print(json.dumps(json.loads(result.read_text(encoding="utf-8"))))
            return 0
        pid = int((run_dir / "worker.pid").read_text(encoding="utf-8"))
        if not alive(pid) and not result.exists():
            log = (run_dir / "runner.log").read_text(encoding="utf-8", errors="replace").splitlines()[-20:]
            print(json.dumps({"status": "error", "run": run, "message": "the gate runner stopped without a result", "log": "\n".join(log)}))
            return 0
        if time.monotonic() >= deadline:
            print(json.dumps(json.loads((run_dir / "status.json").read_text(encoding="utf-8"))))
            return 0
        time.sleep(2)


def preflight_command(arguments):
    root = repo_root()
    config = load_config(root)
    demo = [platform for platform in arguments.demo.split(",") if platform]
    unknown = sorted(set(demo) - set(config.get("demo", {}).get("platforms", {})))
    if unknown:
        raise Error(f"unknown demo platforms: {', '.join(unknown)}")
    problems = preflight(root, ordered(arguments.gates, config), demo, config)
    print(json.dumps({"status": "env-error" if problems else "ok", "problems": problems}))
    return 3 if problems else 0


def catalog_command(arguments):
    config = load_config(repo_root())
    gates = [{"id": "integrity", "level": "Process", "when": "always"}]
    gates.extend({"id": gate["id"], "level": gate.get("level", ""), "when": gate.get("when", "")} for gate in config.get("gates", []))
    print(json.dumps({"gates": gates, "uiGates": config.get("uiGates", []), "demoPlatforms": list(config.get("demo", {}).get("platforms", {}))}))
    return 0


def run_command_line(arguments):
    run_dir = Path(arguments.dir)
    try:
        work(run_dir)
    except Exception as error:
        write_json(run_dir / "result.json", {"status": "error", "run": run_dir.name, "message": f"{type(error).__name__}: {error}"})
        raise
    return 0


def main(argv=None):
    parser = argparse.ArgumentParser(description="Run the mandatory verification gates of a feature build.")
    commands = parser.add_subparsers(dest="command", required=True)
    check = commands.add_parser("preflight")
    check.add_argument("--demo", default="")
    check.add_argument("gates", nargs="*")
    commands.add_parser("catalog")
    begin = commands.add_parser("start")
    begin.add_argument("--base", required=True)
    begin.add_argument("--slug", required=True)
    begin.add_argument("--run", required=True)
    begin.add_argument("--allow", action="append", default=[])
    begin.add_argument("gates", nargs="+")
    hold = commands.add_parser("wait")
    hold.add_argument("--seconds", type=int, default=WAIT_SECONDS)
    worker = commands.add_parser("run")
    worker.add_argument("dir")
    arguments = parser.parse_args(argv)
    handlers = {"preflight": preflight_command, "catalog": catalog_command, "start": start, "wait": wait, "run": run_command_line}
    try:
        return handlers[arguments.command](arguments)
    except Error as error:
        print(json.dumps({"status": "error", "message": str(error)}))
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
