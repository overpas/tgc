import contextlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest


_ROOT = Path(__file__).resolve().parents[2]

_DEVICE = """#!/bin/sh
echo "$1 $2" >> "$FAKE_STATE/calls"
if [ "$2" = up ]; then
    if [ -f "$FAKE_STATE/up-fails" ]; then echo "The phone image is missing" >&2; exit 1; fi
    echo "PHONE_SERIAL=phone-1"
fi
exit 0
"""

_RECORD = """#!/bin/sh
echo "record $* lock=$E2E_DEVICE_LOCK_HELD serial=$PHONE_SERIAL" >> "$FAKE_STATE/calls"
if [ -f "$FAKE_STATE/no-phone" ]; then echo '{"status": "env-error", "message": "no phone image"}'; exit 3; fi
echo "recording"
echo '{"testExitCode": 0, "video": "after.mp4", "stills": ["after-step-01.png"], "captions": {"after-step-01.png": "Open the list"}}'
"""

_CONFIG = {
    "devices": {"phone": {"command": ["tools/device", "phone"]}, "tablet": {"command": ["tools/device", "tablet"]}},
    "demo": {"platforms": {"phone": {"device": "phone", "capture": ["tools/record"]}}},
}


def _git(root, *arguments):
    subprocess.run(["git", "-C", str(root), *arguments], check=True, capture_output=True)


def _executable(path, content):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(content, encoding="utf-8")
    path.chmod(0o755)


@contextlib.contextmanager
def _project():
    with tempfile.TemporaryDirectory() as directory:
        base = Path(directory).resolve()
        root = base / "project"
        state = base / "state"
        state.mkdir()
        shutil.copytree(_ROOT / "scripts/feature-factory", root / "scripts/feature-factory", ignore=shutil.ignore_patterns("__pycache__"))
        (root / ".agent-kit").mkdir()
        (root / ".agent-kit/config.json").write_text(json.dumps(_CONFIG), encoding="utf-8")
        _executable(root / "tools/device", _DEVICE)
        _executable(root / "tools/record", _RECORD)
        _git(root, "init", "-q", "-b", "main")
        env = dict(os.environ, FAKE_STATE=str(state))
        yield root, base, state, env


def _capture(root, env, *arguments):
    completed = subprocess.run(
        [sys.executable, "scripts/feature-factory/capture.py", *arguments], cwd=root, env=env, capture_output=True, text=True, timeout=60
    )
    return completed.returncode, json.loads(completed.stdout.strip().splitlines()[-1])


class RecordTests(unittest.TestCase):

    def test_records_on_the_platform_device_and_writes_the_summary(self):
        with _project() as (root, base, state, env):
            out = base / "media"

            code, result = _capture(root, env, "phone", "--test", "ListTest", "--out", str(out), "--label", "after")

            self.assertEqual(0, code)
            self.assertEqual(
                {
                    "status": "captured",
                    "platform": "phone",
                    "test": "ListTest",
                    "testExitCode": 0,
                    "video": "after.mp4",
                    "stills": ["after-step-01.png"],
                    "captions": {"after-step-01.png": "Open the list"},
                    "log": "after-e2e.log",
                },
                result,
            )
            self.assertEqual(result, json.loads((out / "after.json").read_text(encoding="utf-8")))
            self.assertEqual(
                ["tablet clear", "phone up", f"record --test ListTest --out {out} --label after --root {root} lock=1 serial=phone-1", "phone release"],
                (state / "calls").read_text(encoding="utf-8").splitlines(),
            )

    def test_root_option_records_another_worktree(self):
        with _project() as (root, base, state, env):
            _git(root, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-q", "--allow-empty", "-m", "Base")
            other = base / "before"
            _git(root, "worktree", "add", "-q", "--detach", str(other))

            _capture(root, env, "phone", "--test", "ListTest", "--out", str(base / "media"), "--label", "before", "--root", str(other))

            self.assertIn(f"--root {other} ", (state / "calls").read_text(encoding="utf-8"))

    def test_environment_error_of_the_recorder_is_reported(self):
        with _project() as (root, base, state, env):
            (state / "no-phone").write_text("", encoding="utf-8")

            code, result = _capture(root, env, "phone", "--test", "ListTest", "--out", str(base / "media"), "--label", "after")

            self.assertEqual((3, {"status": "env-error", "message": "no phone image"}), (code, result))
            self.assertEqual("phone release", (state / "calls").read_text(encoding="utf-8").splitlines()[-1])

    def test_device_that_does_not_start_is_an_environment_error(self):
        with _project() as (root, base, state, env):
            (state / "up-fails").write_text("", encoding="utf-8")

            code, result = _capture(root, env, "phone", "--test", "ListTest", "--out", str(base / "media"), "--label", "after")

            self.assertEqual((3, "env-error"), (code, result["status"]))
            self.assertIn("the phone device did not start: The phone image is missing", result["message"])
            self.assertNotIn("record", (state / "calls").read_text(encoding="utf-8"))

    def test_invalid_label_is_rejected(self):
        with _project() as (root, base, _, env):

            code, result = _capture(root, env, "phone", "--test", "ListTest", "--out", str(base / "media"), "--label", "After List")

            self.assertEqual((2, "error"), (code, result["status"]))


class ExportTests(unittest.TestCase):

    def test_demo_lands_in_the_main_checkout(self):
        with tempfile.TemporaryDirectory() as directory:
            main = Path(directory).resolve() / "main"
            shutil.copytree(_ROOT / "scripts/feature-factory", main / "scripts/feature-factory", ignore=shutil.ignore_patterns("__pycache__"))
            (main / ".agent-kit").mkdir()
            (main / ".agent-kit/config.json").write_text(json.dumps(_CONFIG), encoding="utf-8")
            _git(main, "init", "-q", "-b", "main")
            _git(main, "add", "-A")
            _git(main, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-q", "-m", "Base")
            worktree = main / ".claude/worktrees/search"
            _git(main, "worktree", "add", "-q", "-b", "search", str(worktree))
            demo = worktree / "build/feature-factory/search/demo"
            demo.mkdir(parents=True)
            (demo / "index.html").write_text("<title>Search demo</title>\n", encoding="utf-8")

            completed = subprocess.run(
                [sys.executable, str(worktree / "scripts/feature-factory/capture.py"), "export", str(demo), "--slug", "search"],
                cwd=worktree,
                capture_output=True,
                text=True,
                timeout=60,
            )

            result = json.loads(completed.stdout)
            self.assertEqual(str(main / ".demos/search/index.html"), result["path"])
            self.assertEqual("<title>Search demo</title>\n", (main / ".demos/search/index.html").read_text(encoding="utf-8"))


if __name__ == "__main__":
    unittest.main()
