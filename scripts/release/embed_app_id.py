#!/usr/bin/env python3
from __future__ import annotations

import argparse
import json
import os
import re
import secrets
import sys
from pathlib import Path


VALUES_FILE = "cmd/tgc/embedded_values.go"
TEMPLATE = (
    "package main\n\nconst (\n\tscrambleKey = {key}\n\tappIDScrambled = {app_id}\n"
    "\tappHashScrambled = {app_hash}\n)\n"
)


def scramble(value: str, key: bytes) -> str:
    data = value.encode()
    return bytes(byte ^ key[index % len(key)] for index, byte in enumerate(data)).hex()


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--repo", required=True)
    parser.add_argument("--out", required=True)
    parser.add_argument("--key")
    args = parser.parse_args(argv)

    app_id = os.environ.get("TGC_API_ID", "")
    app_hash = os.environ.get("TGC_API_HASH", "")
    if not app_id or not app_hash:
        print("::error::The secrets TGC_API_ID and TGC_API_HASH must both be set.")
        return 1
    if not re.fullmatch(r"[1-9][0-9]*", app_id):
        print("::error::The secret TGC_API_ID must be digits only, without a leading zero.")
        return 1

    if not re.fullmatch(r"[0-9a-f]{32}", app_hash):
        print("::error::The secret TGC_API_HASH must be 32 lowercase hex characters.")
        return 1

    key = bytes.fromhex(args.key) if args.key else secrets.token_bytes(32)
    out = Path(args.out)
    scrambled_hash = scramble(app_hash, key)
    values = out / "embedded_values.go"
    values.write_text(
        TEMPLATE.format(
            key=json.dumps(key.hex()),
            app_id=json.dumps(scramble(app_id, key)),
            app_hash=json.dumps(scrambled_hash),
        ),
        encoding="utf-8",
    )
    (out / "app_hash_scrambled.txt").write_text(scrambled_hash, encoding="utf-8")
    target = str(Path(args.repo).resolve() / VALUES_FILE)
    (out / "overlay.json").write_text(json.dumps({"Replace": {target: str(values)}}), encoding="utf-8")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
