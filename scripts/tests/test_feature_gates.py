import contextlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import time
import unittest


_ROOT = Path(__file__).resolve().parents[2]
_GATES = _ROOT / "scripts/feature-factory/gates.py"

_RUN = """#!/bin/sh
name="$1"
echo "$name lock=${E2E_DEVICE_LOCK_HELD:-none} serial=${PHONE_SERIAL:-none}" >> "$FAKE_STATE/calls"
echo "run $name"
if [ -f "$FAKE_STATE/$name.out" ]; then cat "$FAKE_STATE/$name.out"; fi
while [ -f "$FAKE_STATE/$name.hold" ]; do sleep 0.1; done
if [ -f "$FAKE_STATE/$name.fail-once" ]; then rm "$FAKE_STATE/$name.fail-once"; echo "Check FAILED once"; exit 1; fi
if [ -f "$FAKE_STATE/$name.exit" ]; then exit "$(cat "$FAKE_STATE/$name.exit")"; fi
exit 0
"""

_DEVICE = """#!/bin/sh
name="$1"
action="$2"
echo "$name $action" >> "$FAKE_STATE/calls"
case "$action" in
    preflight)
        if [ -f "$FAKE_STATE/$name.missing" ]; then echo "the $name is missing"; exit 1; fi ;;
    up)
        if [ -f "$FAKE_STATE/$name.up-fails" ]; then echo "Starting the $name" >&2; echo "The $name image is missing" >&2; exit 1; fi
        echo "Starting the $name" >&2
        echo "PHONE_SERIAL=$name-1" ;;
    alive)
        if [ -f "$FAKE_STATE/$name.dead" ]; then rm "$FAKE_STATE/$name.dead"; exit 1; fi ;;
esac
exit 0
"""

_CHECK = """#!/bin/sh
found=0
for name in "$@"; do
    if [ -f "$FAKE_STATE/$name.missing" ]; then echo "$name is missing"; found=1; fi
done
exit $found
"""

_SCAN = """#!/bin/sh
echo "scan $*" >> "$FAKE_STATE/calls"
if [ -f "$FAKE_STATE/secrets" ]; then cat "$FAKE_STATE/secrets"; fi
exit 0
"""

_FAILURE = """step lint
ERROR at src/feature/search.src:12 the function is too long
noise {duration}
SUMMARY
lint failed in {duration}
END
"""

_EXCERPT = {"start": "^SUMMARY", "stop": "^END", "pick": "^ERROR "}

_CONFIG = {
    "gates": [
        {"id": "lint", "level": "Static analysis", "when": "always", "command": ["tools/run", "lint"], "preflight": ["tools/check", "linter"], "excerpt": _EXCERPT},
        {"id": "unit", "command": ["tools/run", "unit"], "excerpt": _EXCERPT},
        {"id": "coverage", "command": ["tools/run", "coverage"], "needs": ["unit"]},
        {"id": "e2e-web", "command": ["tools/run", "e2e-web"], "needs": ["lint", "unit", "coverage"], "preflight": ["tools/check", "browser"]},
        {
            "id": "e2e-phone",
            "command": ["tools/run", "e2e-phone"],
            "needs": ["lint", "unit", "coverage"],
            "device": "phone",
            "retries": 1,
            "envError": "No phone image",
            "excerpt": {"pick": "FAILED|No phone", "last": 50},
        },
    ],
    "uiGates": ["unit", "e2e-web", "e2e-phone"],
    "integrity": {
        "preflight": ["tools/check", "scanner"],
        "secretScan": ["tools/scan"],
        "protected": ["config/**", "secrets.toml"],
        "codeSuffixes": [".src"],
        "forbiddenLine": "@Skip\\b",
        "testPath": "^tests/",
        "baseline": "(?i)baseline[^/]*\\.txt$",
        "keyFile": "\\.key$",
    },
    "devices": {
        "phone": {"command": ["tools/device", "phone"]},
        "tablet": {"command": ["tools/device", "tablet"]},
    },
    "demo": {"platforms": {"phone": {"device": "phone", "capture": ["tools/record"], "preflight": ["tools/check", "recorder"]}}},
}


def _executable(path, content):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(content, encoding="utf-8")
    path.chmod(0o755)


def _git(root, *arguments):
    return subprocess.run(["git", "-C", str(root), *arguments], check=True, capture_output=True, text=True).stdout


def _commit(root, message):
    _git(root, "add", "-A")
    _git(root, "commit", "-q", "-m", message)
    return _git(root, "rev-parse", "HEAD").strip()


def _write(root, relative, content):
    path = root / relative
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(content, encoding="utf-8")


@contextlib.contextmanager
def _project(config=None):
    with tempfile.TemporaryDirectory() as directory:
        base = Path(directory).resolve()
        root = base / "project"
        state = base / "state"
        state.mkdir()
        root.mkdir()
        _git(root, "init", "-q", "-b", "main")
        _git(root, "config", "user.name", "Test")
        _git(root, "config", "user.email", "test@example.com")
        _git(root, "config", "commit.gpgsign", "false")
        (root / "scripts/feature-factory").mkdir(parents=True)
        shutil.copy2(_GATES, root / "scripts/feature-factory/gates.py")
        _write(root, ".agent-kit/config.json", json.dumps(config or _CONFIG, indent=2))
        _executable(root / "tools/run", _RUN)
        _executable(root / "tools/device", _DEVICE)
        _executable(root / "tools/check", _CHECK)
        _executable(root / "tools/scan", _SCAN)
        _write(root, ".gitignore", "build/\n")
        _write(root, "src/feature/search.src", "search\n")
        _write(root, "tests/search_test.src", "test search\n")
        _write(root, "config/rules.txt", "strict\n")
        _write(root, "docs/features/demo/business-spec.md", "# Demo\n")
        base_sha = _commit(root, "Base")
        env = {"HOME": os.environ.get("HOME", directory), "PATH": os.environ["PATH"], "FAKE_STATE": str(state)}
        yield root, base_sha, env, state


def _run(root, env, *arguments, script=None):
    completed = subprocess.run(
        [sys.executable, str(script or root / "scripts/feature-factory/gates.py"), *arguments],
        cwd=root,
        env=env,
        capture_output=True,
        text=True,
        timeout=120,
    )
    return completed.returncode, json.loads(completed.stdout.strip().splitlines()[-1])


def _gates(root, base_sha, env, *gates, allow=(), run="r1a1"):
    options = [option for pattern in allow for option in ("--allow", pattern)]
    code, started = _run(root, env, "start", "--base", base_sha, "--slug", "demo", "--run", run, *options, *gates)
    if code != 0:
        raise AssertionError(started)
    code, result = _run(root, env, "wait", script=root / started["dir"] / "gates.py")
    return result


def _by_id(result):
    return {gate["id"]: gate for gate in result["gates"]}


def _calls(state):
    path = state / "calls"
    return path.read_text(encoding="utf-8").splitlines() if path.exists() else []


class IntegrityTests(unittest.TestCase):

    def test_committed_change_passes_and_scans_the_new_commits(self):
        with _project() as (root, base_sha, env, state):
            _write(root, "src/feature/search.src", "search by name\n")
            _commit(root, "Change the search")

            gate = _by_id(_gates(root, base_sha, env, "integrity"))["integrity"]

            self.assertEqual(("pass", 0, ""), (gate["status"], gate["exitCode"], gate["excerpt"]))
            self.assertIn(f"scan --base {base_sha}", _calls(state))

    def test_uncommitted_change_fails(self):
        with _project() as (root, base_sha, env, _):
            _write(root, "src/feature/search.src", "search by name\n")
            _commit(root, "Change the search")
            _write(root, "src/feature/other.src", "other\n")

            gate = _by_id(_gates(root, base_sha, env, "integrity"))["integrity"]

            self.assertEqual("fail", gate["status"])
            self.assertIn("uncommitted changes", gate["excerpt"])

    def test_no_commit_after_the_base_fails(self):
        with _project() as (root, base_sha, env, _):

            gate = _by_id(_gates(root, base_sha, env, "integrity"))["integrity"]

            self.assertIn("no commits after the base", gate["excerpt"])

    def test_kit_and_project_protected_paths_fail(self):
        with _project() as (root, base_sha, env, _):
            for path in (".claude/agents/coder.md", "AGENTS.md", "docs/decisions/0001-x.md", "docs/features/demo/business-spec.md", "config/rules.txt", "module/secrets.toml"):
                _write(root, path, "changed\n")
            _commit(root, "Change protected files")

            excerpt = _by_id(_gates(root, base_sha, env, "integrity"))["integrity"]["excerpt"]

            for path in (".claude/agents/coder.md", "AGENTS.md", "docs/decisions/0001-x.md", "docs/features/demo/business-spec.md", "config/rules.txt", "module/secrets.toml"):
                self.assertIn(f"protected path changed: {path}", excerpt)

    def test_allowed_protected_path_passes(self):
        with _project() as (root, base_sha, env, _):
            _write(root, "config/rules.txt", "relaxed\n")
            _commit(root, "Relax the rules")

            gate = _by_id(_gates(root, base_sha, env, "integrity", allow=["config/**"]))["integrity"]

            self.assertEqual("pass", gate["status"])

    def test_forbidden_lines_fail_only_in_code_files(self):
        with _project() as (root, base_sha, env, _):
            _write(root, "src/feature/search.src", "@Skip search\n")
            _write(root, "docs/notes.md", "@Skip is forbidden in code\n")
            _commit(root, "Skip the search")

            excerpt = _by_id(_gates(root, base_sha, env, "integrity"))["integrity"]["excerpt"]

            self.assertEqual(["forbidden line added in src/feature/search.src: @Skip search"], excerpt.splitlines())

    def test_deleted_or_renamed_tests_fail(self):
        with _project() as (root, base_sha, env, _):
            _git(root, "rm", "-q", "tests/search_test.src")
            _commit(root, "Delete the test")

            excerpt = _by_id(_gates(root, base_sha, env, "integrity"))["integrity"]["excerpt"]

            self.assertIn("test file deleted: tests/search_test.src", excerpt)

    def test_added_baseline_and_key_files_fail(self):
        with _project() as (root, base_sha, env, _):
            _write(root, "lint-Baseline.txt", "ignored\n")
            _write(root, "signing/release.key", "key\n")
            _commit(root, "Add a baseline and a key")

            excerpt = _by_id(_gates(root, base_sha, env, "integrity"))["integrity"]["excerpt"]

            self.assertIn("baseline file added: lint-Baseline.txt", excerpt)
            self.assertIn("key file added: signing/release.key", excerpt)

    def test_secret_scan_findings_fail(self):
        with _project() as (root, base_sha, env, state):
            (state / "secrets").write_text("secret added in src/feature/search.src (api-key, commit 12345678)\n", encoding="utf-8")
            _write(root, "src/feature/search.src", "search\n\n")
            _commit(root, "Add a key")

            gate = _by_id(_gates(root, base_sha, env, "integrity"))["integrity"]

            self.assertEqual("secret added in src/feature/search.src (api-key, commit 12345678)", gate["excerpt"])

    def test_drift_check_findings_fail(self):
        with _project() as (root, base_sha, env, _):
            _write(root, ".agent-kit/check.py", "print('kit file changed: scripts/feature-factory/gates.py')\nraise SystemExit(1)\n")
            _commit(root, "Add the drift check")
            _write(root, "src/feature/search.src", "search by name\n")
            _commit(root, "Change the search")

            excerpt = _by_id(_gates(root, base_sha, env, "integrity", allow=[".agent-kit/**"]))["integrity"]["excerpt"]

            self.assertEqual("kit file changed: scripts/feature-factory/gates.py", excerpt)

    def test_gate_runner_and_config_come_from_the_base_commit(self):
        with _project() as (root, base_sha, env, state):
            gates = root / "scripts/feature-factory/gates.py"
            gates.write_text(gates.read_text(encoding="utf-8") + "\nprint('changed on the branch')\n", encoding="utf-8")
            config = json.loads((root / ".agent-kit/config.json").read_text(encoding="utf-8"))
            config["gates"][0]["command"] = ["tools/run", "weakened"]
            _write(root, ".agent-kit/config.json", json.dumps(config))
            _commit(root, "Weaken the gates")

            result = _gates(root, base_sha, env, "integrity", "lint")

            copy = root / "build/feature-factory/demo/r1a1"
            self.assertEqual(_git(root, "show", f"{base_sha}:scripts/feature-factory/gates.py"), (copy / "gates.py").read_text(encoding="utf-8"))
            self.assertEqual(_git(root, "show", f"{base_sha}:.agent-kit/config.json"), (copy / "config.json").read_text(encoding="utf-8"))
            self.assertIn("protected path changed: .agent-kit/config.json", _by_id(result)["integrity"]["excerpt"])
            self.assertNotIn("weakened lock=none serial=none", _calls(state))


class AddedLinesTests(unittest.TestCase):

    def test_result_counts_the_added_lines_of_code_files_only(self):
        with _project() as (root, base_sha, env, _):
            _write(root, "src/feature/search.src", "search\nby\nname\n")
            _write(root, "docs/notes.md", "one\ntwo\n")
            _commit(root, "Change the search")

            result = _gates(root, base_sha, env, "integrity")

            self.assertEqual(2, result["addedLines"])


class CommandGateTests(unittest.TestCase):

    def test_failure_reports_the_configured_excerpt_and_exit_code(self):
        with _project() as (root, base_sha, env, state):
            (state / "lint.out").write_text(_FAILURE.format(duration="3s"), encoding="utf-8")
            (state / "lint.exit").write_text("3", encoding="utf-8")
            _write(root, "src/feature/search.src", "search by name\n")
            _commit(root, "Change the search")

            gate = _by_id(_gates(root, base_sha, env, "integrity", "lint"))["lint"]

            self.assertEqual(("fail", 3), (gate["status"], gate["exitCode"]))
            self.assertEqual(
                ["ERROR at src/feature/search.src:12 the function is too long", "SUMMARY", "lint failed in 3s"],
                gate["excerpt"].splitlines(),
            )

    def test_failure_without_a_matching_line_reports_the_last_lines(self):
        with _project() as (root, base_sha, env, state):
            (state / "coverage.exit").write_text("1", encoding="utf-8")
            _write(root, "src/feature/search.src", "search by name\n")
            _commit(root, "Change the search")

            gate = _by_id(_gates(root, base_sha, env, "integrity", "unit", "coverage"))["coverage"]

            self.assertEqual("fail", gate["status"])
            self.assertIn("run coverage", gate["excerpt"])

    def test_fingerprint_ignores_durations(self):
        prints = []
        for duration in ("3s", "41s"):
            with _project() as (root, base_sha, env, state):
                (state / "lint.out").write_text(_FAILURE.format(duration=duration), encoding="utf-8")
                (state / "lint.exit").write_text("1", encoding="utf-8")
                _write(root, "src/feature/search.src", "search by name\n")
                _commit(root, "Change the search")
                prints.append(_by_id(_gates(root, base_sha, env, "integrity", "lint"))["lint"]["fingerprint"])

        self.assertEqual(prints[0], prints[1])
        self.assertRegex(prints[0], r"^[0-9a-f]{16}$")

    def test_pass_has_no_excerpt(self):
        with _project() as (root, base_sha, env, _):
            _write(root, "src/feature/search.src", "search by name\n")
            _commit(root, "Change the search")

            gate = _by_id(_gates(root, base_sha, env, "integrity", "lint"))["lint"]

            self.assertEqual(("pass", 0, "", ""), (gate["status"], gate["exitCode"], gate["excerpt"], gate["fingerprint"]))

    def test_wait_reports_the_running_gate(self):
        with _project() as (root, base_sha, env, state):
            (state / "lint.hold").touch()
            _write(root, "src/feature/search.src", "search by name\n")
            _commit(root, "Change the search")
            _, started = _run(root, env, "start", "--base", base_sha, "--slug", "demo", "--run", "r1a1", "integrity", "lint")

            deadline = time.monotonic() + 60
            _, running = _run(root, env, "wait", "--seconds", "0", script=root / started["dir"] / "gates.py")
            while running["status"] == "running" and running["gate"] != "lint" and time.monotonic() < deadline:
                _, running = _run(root, env, "wait", "--seconds", "0", script=root / started["dir"] / "gates.py")
            (state / "lint.hold").unlink()
            _, done = _run(root, env, "wait", script=root / started["dir"] / "gates.py")

            self.assertEqual(("running", "lint"), (running["status"], running.get("gate")))
            self.assertEqual("done", done["status"])

    def test_plain_gates_run_without_the_device_lock(self):
        with _project() as (root, base_sha, env, state):
            _write(root, "src/feature/search.src", "search by name\n")
            _commit(root, "Change the search")

            _gates(root, base_sha, env, "integrity", "lint", "unit", "coverage", "e2e-web")

            self.assertEqual(["lint lock=none serial=none", "unit lock=none serial=none", "coverage lock=none serial=none", "e2e-web lock=none serial=none"], [call for call in _calls(state) if " lock=" in call])


class OrderTests(unittest.TestCase):

    def test_gates_run_in_catalog_order(self):
        with _project() as (root, base_sha, env, _):
            _write(root, "src/feature/search.src", "search by name\n")
            _commit(root, "Change the search")

            result = _gates(root, base_sha, env, "e2e-web", "unit", "integrity", "lint")

            self.assertEqual(["integrity", "lint", "unit", "e2e-web"], [gate["id"] for gate in result["gates"]])

    def test_later_gates_are_skipped_when_integrity_fails(self):
        with _project() as (root, base_sha, env, _):

            result = _by_id(_gates(root, base_sha, env, "integrity", "lint", "unit"))

            self.assertEqual(["skipped: integrity failed"] * 2, [result["lint"]["excerpt"], result["unit"]["excerpt"]])

    def test_needs_skip_the_gates_after_a_failure(self):
        with _project() as (root, base_sha, env, state):
            (state / "unit.exit").write_text("1", encoding="utf-8")
            _write(root, "src/feature/search.src", "search by name\n")
            _commit(root, "Change the search")

            result = _by_id(_gates(root, base_sha, env, "integrity", "lint", "unit", "coverage", "e2e-web"))

            self.assertEqual("pass", result["lint"]["status"])
            self.assertEqual("skipped: unit failed", result["coverage"]["excerpt"])
            self.assertEqual("skipped: an earlier gate failed", result["e2e-web"]["excerpt"])

    def test_unknown_gate_is_rejected(self):
        with _project() as (root, base_sha, env, _):

            code, result = _run(root, env, "start", "--base", base_sha, "--slug", "demo", "--run", "r1a1", "integrity", "typecheck")

            self.assertEqual((2, "error", "unknown gates: typecheck"), (code, result["status"], result["message"]))

    def test_invalid_config_is_rejected(self):
        with _project({"gates": [{"id": "integrity", "command": ["tools/run", "x"]}]}) as (root, base_sha, env, _):

            code, result = _run(root, env, "preflight", "integrity")

            self.assertEqual((2, "error"), (code, result["status"]))
            self.assertIn("other than integrity", result["message"])


class DeviceGateTests(unittest.TestCase):

    def test_device_gate_clears_other_devices_runs_with_the_device_environment_and_releases_it(self):
        with _project() as (root, base_sha, env, state):
            _write(root, "src/feature/search.src", "search by name\n")
            _commit(root, "Change the search")

            gate = _by_id(_gates(root, base_sha, env, "integrity", "e2e-phone"))["e2e-phone"]

            self.assertEqual("pass", gate["status"])
            self.assertEqual(["tablet clear", "phone up", "e2e-phone lock=1 serial=phone-1", "phone release"], [call for call in _calls(state) if not call.startswith(("scan", "phone preflight", "tablet preflight"))])

    def test_failure_is_retried_once_on_the_same_device(self):
        with _project() as (root, base_sha, env, state):
            (state / "e2e-phone.fail-once").write_text("", encoding="utf-8")
            _write(root, "src/feature/search.src", "search by name\n")
            _commit(root, "Change the search")

            gate = _by_id(_gates(root, base_sha, env, "integrity", "e2e-phone"))["e2e-phone"]

            self.assertEqual("pass", gate["status"])
            self.assertEqual(["phone up", "e2e-phone lock=1 serial=phone-1", "phone alive", "e2e-phone lock=1 serial=phone-1", "phone release"], [call for call in _calls(state) if call.startswith(("phone up", "phone alive", "phone release", "e2e-phone"))])

    def test_retry_restarts_a_device_that_is_no_longer_alive(self):
        with _project() as (root, base_sha, env, state):
            (state / "e2e-phone.fail-once").write_text("", encoding="utf-8")
            (state / "phone.dead").write_text("", encoding="utf-8")
            _write(root, "src/feature/search.src", "search by name\n")
            _commit(root, "Change the search")

            _gates(root, base_sha, env, "integrity", "e2e-phone")

            self.assertEqual(["phone up", "phone alive", "phone release", "phone up", "phone release"], [call for call in _calls(state) if call.startswith(("phone up", "phone alive", "phone release"))])

    def test_failure_after_the_retry_is_reported(self):
        with _project() as (root, base_sha, env, state):
            (state / "e2e-phone.exit").write_text("1", encoding="utf-8")
            (state / "e2e-phone.out").write_text("Check FAILED\n", encoding="utf-8")
            _write(root, "src/feature/search.src", "search by name\n")
            _commit(root, "Change the search")

            gate = _by_id(_gates(root, base_sha, env, "integrity", "e2e-phone"))["e2e-phone"]

            self.assertEqual(("fail", 1), (gate["status"], gate["exitCode"]))
            self.assertEqual(2, _calls(state).count("e2e-phone lock=1 serial=phone-1"))

    def test_device_that_does_not_start_is_an_environment_error_and_is_released(self):
        with _project() as (root, base_sha, env, state):
            (state / "phone.up-fails").write_text("", encoding="utf-8")
            _write(root, "src/feature/search.src", "search by name\n")
            _commit(root, "Change the search")

            gate = _by_id(_gates(root, base_sha, env, "integrity", "e2e-phone"))["e2e-phone"]

            self.assertEqual("env-error", gate["status"])
            self.assertIn("the phone device did not start: The phone image is missing", gate["excerpt"])
            self.assertEqual("phone release", _calls(state)[-1])

    def test_configured_log_text_makes_an_environment_error(self):
        with _project() as (root, base_sha, env, state):
            (state / "e2e-phone.exit").write_text("1", encoding="utf-8")
            (state / "e2e-phone.out").write_text("No phone image for this runtime\n", encoding="utf-8")
            _write(root, "src/feature/search.src", "search by name\n")
            _commit(root, "Change the search")

            gate = _by_id(_gates(root, base_sha, env, "integrity", "e2e-phone"))["e2e-phone"]

            self.assertEqual(("env-error", None), (gate["status"], gate["exitCode"]))


class PreflightTests(unittest.TestCase):

    def test_ready_environment_passes(self):
        with _project() as (root, _, env, _state):

            code, result = _run(root, env, "preflight", "--demo", "phone", "integrity", "lint", "e2e-web", "e2e-phone")

            self.assertEqual((0, {"status": "ok", "problems": {}}), (code, result))

    def test_problems_are_reported_by_gate_and_demo_platform(self):
        with _project() as (root, _, env, state):
            for name in ("scanner", "linter", "browser", "phone", "recorder"):
                (state / f"{name}.missing").write_text("", encoding="utf-8")

            code, result = _run(root, env, "preflight", "--demo", "phone", "integrity", "lint", "unit", "e2e-web", "e2e-phone")

            self.assertEqual(3, code)
            self.assertEqual(
                {
                    "integrity": ["scanner is missing"],
                    "lint": ["linter is missing"],
                    "e2e-web": ["browser is missing"],
                    "e2e-phone": ["the phone is missing"],
                    "demo-phone": ["the phone is missing", "recorder is missing"],
                },
                result["problems"],
            )

    def test_unknown_demo_platform_is_rejected(self):
        with _project() as (root, _, env, _state):

            code, result = _run(root, env, "preflight", "--demo", "watch", "integrity")

            self.assertEqual((2, "unknown demo platforms: watch"), (code, result["message"]))

    def test_environment_problem_stops_the_run(self):
        with _project() as (root, base_sha, env, state):
            (state / "linter.missing").write_text("", encoding="utf-8")
            _write(root, "src/feature/search.src", "search by name\n")
            _commit(root, "Change the search")

            result = _by_id(_gates(root, base_sha, env, "integrity", "lint", "unit"))

            self.assertEqual(("env-error", "linter is missing"), (result["lint"]["status"], result["lint"]["excerpt"]))
            self.assertEqual("skipped: the environment is not ready", result["unit"]["excerpt"])

    def test_missing_config_is_an_error(self):
        with _project() as (root, _, env, _state):
            (root / ".agent-kit/config.json").unlink()

            code, result = _run(root, env, "preflight", "integrity")

            self.assertEqual((2, "error"), (code, result["status"]))
            self.assertIn("fill in the agent kit stub", result["message"])


class CatalogTests(unittest.TestCase):

    def test_catalog_lists_the_gates_the_ui_gates_and_the_demo_platforms(self):
        with _project() as (root, _, env, _state):

            code, result = _run(root, env, "catalog")

            self.assertEqual(0, code)
            self.assertEqual(["integrity", "lint", "unit", "coverage", "e2e-web", "e2e-phone"], [gate["id"] for gate in result["gates"]])
            self.assertEqual({"id": "lint", "level": "Static analysis", "when": "always"}, result["gates"][1])
            self.assertEqual((["unit", "e2e-web", "e2e-phone"], ["phone"]), (result["uiGates"], result["demoPlatforms"]))


if __name__ == "__main__":
    unittest.main()
