#!/usr/bin/env bash
set -euo pipefail
main() {
  base="https://github.com/overpas/tgc/releases/latest/download"
  dir="${TGC_INSTALL_DIR:-$HOME/.local/bin}"

  fail() {
    echo "tgc install: $1" >&2
    exit 1
  }

  case "$(uname -s)" in
    Darwin)
      system=darwin
      ;;
    Linux)
      system=linux
      ;;
    *)
      fail "tgc runs only on macOS and Linux."
      ;;
  esac

  case "$(uname -m)" in
    arm64|aarch64)
      arch=arm64
      ;;
    x86_64)
      arch=amd64
      if [ "$system" = "darwin" ] && [ "$(sysctl -n hw.optional.arm64 2>/dev/null || true)" = "1" ]; then
        arch=arm64
      fi
      ;;
    *)
      fail "unknown CPU architecture: $(uname -m)."
      ;;
  esac

  name="tgc-$system-$arch.tar.gz"
  work="$(mktemp -d)"
  trap 'rm -rf "$work"' EXIT

  echo "Downloading $name"
  curl -fsSL -o "$work/$name" "$base/$name" || fail "cannot download $base/$name"
  curl -fsSL -o "$work/checksums.txt" "$base/checksums.txt" || fail "cannot download $base/checksums.txt"

  line="$(grep -F "  $name" "$work/checksums.txt" || true)"
  [ -n "$line" ] || fail "checksums.txt has no line for $name. Nothing is installed."
  if [ "$system" = "linux" ] && command -v sha256sum >/dev/null 2>&1; then
    sum_cmd="sha256sum -c -"
  else
    sum_cmd="shasum -a 256 -c -"
  fi
  (cd "$work" && echo "$line" | $sum_cmd >/dev/null 2>&1) ||
    fail "checksum mismatch for $name. Nothing is installed."

  tar -xzf "$work/$name" -C "$work" tgc || fail "cannot unpack $name."

  mkdir -p "$dir"
  real_dir="$(cd "$dir" && pwd -P)"

  tgc_cmd="tgc"
  on_path=1
  case ":$PATH:" in
    *":$dir:"*) ;;
    *)
      tgc_cmd="$dir/tgc"
      on_path=0
      ;;
  esac

  update=0
  if [ "$system" = "darwin" ]; then
    agent="$HOME/Library/LaunchAgents/com.github.overpas.tgc.plist"
    profile="~/.zprofile"
  else
    agent="$HOME/.config/systemd/user/tgc.service"
    case "${XDG_CONFIG_HOME:-}" in
      /*) agent="$XDG_CONFIG_HOME/systemd/user/tgc.service" ;;
    esac
    if [ ! -f "$agent" ] && command -v systemctl >/dev/null 2>&1; then
      for folder in $(systemctl --user show -p UnitPath 2>/dev/null | sed -n 's/^UnitPath=//p'); do
        case "$folder" in
          "$HOME"/*/systemd/user)
            if [ -f "$folder/tgc.service" ]; then
              agent="$folder/tgc.service"
              break
            fi
            ;;
        esac
      done
    fi
    profile="~/.profile"
  fi
  if [ -f "$agent" ]; then
    if [ "$system" = "darwin" ]; then
      program="$(plutil -extract ProgramArguments.0 raw -o - "$agent" 2>/dev/null || true)"
    else
      program="$(sed -n 's/^ExecStart="\(.*\)"$/\1/p' "$agent" | head -n 1 |
        sed -e 's/\\\(.\)/\1/g' -e 's/%%/%/g' -e 's/\$\$/$/g' || true)"
    fi
    if [ "$program" = "$real_dir/tgc" ]; then
      update=1
    fi
  fi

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
    if [ "$system" = "darwin" ]; then
      echo
      echo "macOS can now ask for your login password up to two times, once for each keychain item,"
      echo "so that the new tgc can read them. Click \"Always Allow\" each time."
      echo "A click on \"Allow\" makes macOS ask more often."
      "$dir/tgc" start </dev/null ||
        fail "tgc is installed but does not run. If you clicked Deny or closed a prompt, run: $tgc_cmd start, and click Always Allow."
    else
      "$dir/tgc" start </dev/null ||
        fail "tgc is installed but does not run. Run: $tgc_cmd start"
    fi
  fi

  if [ "$on_path" = 0 ]; then
    echo
    echo "$dir is not on your PATH. Add this line to $profile:"
    echo "  export PATH=\"$dir:\$PATH\""
    echo "Until you open a new terminal, use the full path: $dir/tgc"
  fi

  echo
  if [ "$update" = 1 ]; then
    echo "Run: $tgc_cmd setup, to add what the new version needs."
  else
    echo "Next step: run $tgc_cmd setup"
  fi
}

main "$@"
