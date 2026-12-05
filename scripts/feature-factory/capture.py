#!/usr/bin/env python3
from __future__ import annotations

import argparse
import json
import os
import re
import shutil
import subprocess
from pathlib import Path

import gates


LABEL = re.compile(r"[a-z0-9][a-z0-9-]*")
HERE = Path(__file__).resolve().parents[2]


def record(platform, test, out, label, root, config):
    spec = config["demo"]["platforms"][platform]
    env = dict(os.environ, E2E_DEVICE_LOCK_HELD="1")
    lock = gates.acquire_lock(root, print)
    device = gates.Device(HERE, config, spec["device"], print) if spec.get("device") else None
    try:
        if device is not None:
            device.clear_others()
            env.update(device.up())
        arguments = ["--test", test, "--out", str(out), "--label", label, "--root", str(root)]
        completed = gates.port(spec["capture"], HERE, *arguments, env=env, timeout=spec.get("timeout"))
    finally:
        if device is not None:
            device.release()
        gates.release_lock(lock)
    if completed is None:
        raise gates.Error(f"the {platform} capture did not finish in time")
    try:
        result = json.loads(completed.stdout.strip().splitlines()[-1])
    except (ValueError, IndexError) as error:
        raise gates.Error(f"the {platform} capture printed no JSON: {completed.stderr.strip()[-500:]}") from error
    return result


def capture(arguments):
    root = Path(arguments.root).resolve() if arguments.root else gates.repo_root()
    if not LABEL.fullmatch(arguments.label):
        raise gates.Error(f"invalid label: {arguments.label}")
    out = Path(arguments.out).resolve()
    out.mkdir(parents=True, exist_ok=True)
    try:
        result = record(arguments.platform, arguments.test, out, arguments.label, root, arguments.config)
    except gates.EnvError as error:
        result = {"status": "env-error", "message": str(error)}
    if result.get("status") == "env-error":
        print(json.dumps({"status": "env-error", "message": result.get("message", "")}))
        return 3
    video = result.get("video")
    summary = {
        "status": "captured" if video else "no-recording",
        "platform": arguments.platform,
        "test": arguments.test,
        "testExitCode": result.get("testExitCode"),
        "video": video,
        "stills": result.get("stills", []),
        "captions": result.get("captions", {}),
        "log": f"{arguments.label}-e2e.log",
    }
    (out / f"{arguments.label}.json").write_text(json.dumps(summary, indent=2) + "\n", encoding="utf-8")
    print(json.dumps(summary))
    return 0


def export(arguments):
    if not gates.SLUG.fullmatch(arguments.slug):
        raise gates.Error(f"invalid slug: {arguments.slug}")
    source = Path(arguments.dir).resolve()
    if not (source / "index.html").exists():
        raise gates.Error(f"{source} has no index.html")
    root = gates.repo_root()
    main_checkout = Path(gates.git(root, "rev-parse", "--path-format=absolute", "--git-common-dir").strip()).parent
    target = main_checkout / ".demos" / arguments.slug
    if target.exists():
        shutil.rmtree(target)
    shutil.copytree(source, target)
    print(json.dumps({"status": "exported", "path": str(target / "index.html")}))
    return 0


def main(argv=None):
    parser = argparse.ArgumentParser(description="Record feature demos on a device and export them.")
    commands = parser.add_subparsers(dest="command", required=True)
    try:
        config = gates.load_config(HERE)
    except gates.Error as error:
        print(json.dumps({"status": "error", "message": str(error)}))
        return 2
    for platform in config.get("demo", {}).get("platforms", {}):
        recorder = commands.add_parser(platform)
        recorder.add_argument("--test", required=True)
        recorder.add_argument("--out", required=True)
        recorder.add_argument("--label", required=True)
        recorder.add_argument("--root")
        recorder.set_defaults(platform=platform, handler=capture, config=config)
    publish = commands.add_parser("export")
    publish.add_argument("dir")
    publish.add_argument("--slug", required=True)
    publish.set_defaults(handler=export)
    arguments = parser.parse_args(argv)
    try:
        return arguments.handler(arguments)
    except (gates.Error, subprocess.CalledProcessError) as error:
        print(json.dumps({"status": "error", "message": str(error)}))
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
