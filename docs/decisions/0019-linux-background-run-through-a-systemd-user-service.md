# 0019. A background run on Linux through a systemd user service

- Status: proposed
- Date: 2026-12-15
- Feature: linux-support

## Context

[0007](0007-background-run-through-launchd.md) runs tgc in the background through a launchd agent
on macOS. The business spec of Linux support asks for the same behavior on Linux desktops with
systemd 240 or later: start at login, start again within 30 seconds after a crash, stay stopped
after a problem that only the owner can fix, a notice of that problem, and a log that follows the
XDG base directories. The owner decided on the decision board that setup does not turn on
lingering and that the notice is a desktop notification when the desktop has a notification
service.

## Decision

- On Linux, setup writes a systemd user unit file of tgc in the user unit folder of the config
  folder of the owner, readable only by the owner, reloads the user manager and enables the unit
  for the default target of the user. tgc calls `systemctl --user` by an absolute system path.
- The unit runs the tgc file of the setup with the environment of the setup terminal (search path,
  language, app id and hash of a source build) and the marker of a background run, starts it again
  only after an exit that is not a success with a wait of 5 seconds and no limit on the number of
  starts, gives it 30 seconds to pause the sessions at a stop and sends the stop signal only to
  tgc itself, so that tgc pauses its sessions, as with launchd. Its output goes to the log by the
  append mode of systemd 240.
- `tgc stop` stops the unit and keeps it enabled, so the next login starts it. `tgc start` starts
  it again. `tgc signout` and `tgc uninstall` stop and disable it and delete its file.
- The log is `tgc/tgc.log` in the state folder of the owner: `XDG_STATE_HOME` when it is an
  absolute path, else `~/.local/state`.
- A stop notice is a desktop notification through `notify-send` at its absolute system path. When
  the program is missing or fails, tgc only writes the notice to the log and to `tgc status`.
- Code for macOS and for Linux sits in files with a build constraint of the system, behind the
  same functions of the package of the background run; the parts with no system calls (the unit
  text, the reading of the unit and of the state of systemd, the log path) build on each system,
  so that the unit tests on a Mac check them.
- The release makes Linux builds for amd64 and arm64 with no cgo. The installer and `tgc update`
  pick the archive of the system and the processor.

## Invariants

- On macOS, the agent file, the log path, the calls of `launchctl` and `osascript` and each text
  stay as they are. Source: user (issue #23, constraints). Enforced by: the e2e tests of the
  background run on macOS in CI and on the Mac of the gates.
- Setup does not turn on lingering. Source: user (decision board). Enforced by: the e2e test that
  records each `systemctl` call of setup and finds no `loginctl` call.
- The unit file, the log and the notification hold no secret. Why: they are plain files and text.
  Source: user ([0002](0002-secrets-in-keychain.md)). Enforced by: the e2e test of 0002, run on
  Linux in CI.
- The release build runs `systemctl` and `notify-send` only by absolute system paths. Why: a
  program on the search path could take their place. Source: user (architecture plan, risks).
  Enforced by: none.
- After a crash, tgc starts again within 30 seconds; after a problem that only the owner can fix,
  it does not start again by itself. Source: user (business spec, criteria 9 and 12). Enforced by:
  e2e tests with the stand-in systemd of [0020](0020-standin-systemd.md), run on Linux in CI.

## Left to code

The unit name, the escaping of the unit values, the list of `systemctl` paths that tgc tries, how
tgc reads the state of the unit, the texts of the turn-off guide on Linux, and the notification
options.

## Alternatives

- Calls to the systemd manager over D-Bus: no program call, but more code and a D-Bus module that
  tgc imports itself.
- Notifications over D-Bus: no program call, but a direct D-Bus import and its depguard entry.
- An XDG autostart entry of the desktop: no start again after a crash, and no stop or status.
- The log in the tgc config folder: mixes state with the settings; the XDG base directories put
  logs in the state folder.

## Consequences

- tgc stops at the last logout of the owner; the README says how lingering changes that.
- A desktop with no `notify-send` shows no notice; `tgc status` still names the problem.
- A move of the tgc file stops the start at login until a new setup, as on macOS.
- Linux runs of the unit and e2e tests happen only in CI; the gates on the Mac compile and lint the
  Linux files.
