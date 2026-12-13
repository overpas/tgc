#!/usr/bin/env bash
set -euo pipefail
main() {
  base="https://github.com/overpas/tgc/releases/latest/download"
  dir="${TGC_INSTALL_DIR:-$HOME/.local/bin}"

  fail() {
    echo "tgc install: $1" >&2
    exit 1
  }

  [ "$(uname -s)" = "Darwin" ] || fail "tgc runs only on macOS."

  case "$(uname -m)" in
    arm64)
      arch=arm64
      ;;
    x86_64)
      arch=amd64
      if [ "$(sysctl -n hw.optional.arm64 2>/dev/null || true)" = "1" ]; then
        arch=arm64
      fi
      ;;
    *)
      fail "unknown CPU architecture: $(uname -m)."
      ;;
  esac

  name="tgc-darwin-$arch.tar.gz"
  work="$(mktemp -d)"
  trap 'rm -rf "$work"' EXIT

  echo "Downloading $name"
  curl -fsSL -o "$work/$name" "$base/$name" || fail "cannot download $base/$name"
  curl -fsSL -o "$work/checksums.txt" "$base/checksums.txt" || fail "cannot download $base/checksums.txt"

  line="$(grep -F "  $name" "$work/checksums.txt" || true)"
  [ -n "$line" ] || fail "checksums.txt has no line for $name. Nothing is installed."
  (cd "$work" && echo "$line" | shasum -a 256 -c - >/dev/null 2>&1) ||
    fail "checksum mismatch for $name. Nothing is installed."

  tar -xzf "$work/$name" -C "$work" tgc || fail "cannot unpack $name."

  agent="$HOME/Library/LaunchAgents/com.github.overpas.tgc.plist"
  update=0
  if [ -f "$agent" ] && grep -qxF "<string>$dir/tgc</string>" "$agent"; then
    update=1
  fi

  mkdir -p "$dir"
  if [ "$update" = 1 ] && [ -e "$dir/tgc" ]; then
    "$dir/tgc" stop </dev/null ||
      fail "cannot stop tgc in the background. Nothing is installed."
  fi

  cp "$work/tgc" "$dir/.tgc.new.$$"
  chmod 755 "$dir/.tgc.new.$$"
  mv -f "$dir/.tgc.new.$$" "$dir/tgc"

  echo
  echo "tgc is installed at $dir/tgc"
  echo "Keep it there: the start at login uses that file."

  if [ "$update" = 1 ]; then
    echo
    echo "macOS now asks for your login password, so that the new tgc can read its keychain items."
    echo "Click \"Always Allow\"."
    "$dir/tgc" start </dev/null || fail "tgc is installed but does not run. If you clicked Deny or closed the prompt, run: tgc start, and click Always Allow."
  fi

  setup_cmd="tgc"
  case ":$PATH:" in
    *":$dir:"*) ;;
    *)
      setup_cmd="$dir/tgc"
      echo
      echo "$dir is not on your PATH. Add this line to ~/.zprofile:"
      echo "  export PATH=\"$dir:\$PATH\""
      echo "Until you open a new terminal, use the full path: $dir/tgc"
      ;;
  esac

  echo
  echo "Next steps:"
  echo "  1. Get an app id and an app hash from https://my.telegram.org."
  echo "  2. Set them in the terminal as TGC_API_ID and TGC_API_HASH."
  echo "  3. Run: $setup_cmd setup"
  echo "After an update, run $setup_cmd setup again, to add what the new version needs."
}

main "$@"
