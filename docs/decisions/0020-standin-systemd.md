# 0020. A stand-in systemd and a hidden secret store for the e2e tests

- Status: proposed
- Date: 2026-12-15
- Feature: linux-support

## Context

The e2e tests never touch the data or the services of the owner
([0005](0005-test-build-stand-ins.md), [0008](0008-standin-launchd.md)). On Linux, the background
run of [0019](0019-linux-background-run-through-a-systemd-user-service.md) calls `systemctl` and
`notify-send`, and the setup refuses with no secret store
([0018](0018-linux-secrets-in-the-secret-service.md)). The criteria need a process that the
service manager starts, starts again after a crash and stops, and a setup that finds no store.

## Decision

- On Linux, the `standin` build takes the path of a fake `systemctl` from a test switch. With no
  switch, it records each call in a file under the stand-in folder and starts nothing. It never
  runs the real `systemctl` or `notify-send`, and writes each notification to the file of 0008.
- A fake `systemctl` program in the e2e folder reads the unit file as systemd does: it starts the
  named program with the environment and the log of the file, starts it again after an exit that
  is not a success with the wait of the file, and stops it with the stop signal.
- A second test switch makes the stand-in secret store answer as a missing store, on both systems.
- The e2e tests take the platform paths, the fake program and the switch from one file per
  system, and set `HOME`, `XDG_CONFIG_HOME` and `XDG_STATE_HOME` to temporary folders.

## Invariants

- An e2e test never loads a real systemd unit, never shows a real notification and never writes
  to the config or state folder of the owner. Why: a real unit starts again at each login.
  Source: user (testing conventions). Enforced by: the `standin` tag and the temporary folders of
  each e2e test.
- The release build has no switch of the stand-ins. Source: user (0005). Enforced by: the e2e test
  that builds tgc with no tag and finds no stand-in switch name in the binary, extended with the
  new names.

## Left to code

The names of the switches, the record formats, and the subset of the unit keys that the fake
reads.

## Alternatives

- E2E tests on macOS only, with unit tests for the Linux code: CI on Linux would not run the flows
  of setup, stop, start and uninstall, which criterion 19 of the business spec asks for.
- A real systemd in a container in CI: it needs a privileged container, and the tests would load
  real units.

## Consequences

- The fake reads only the keys that tgc writes, so a key that systemd reads in another way is
  tested only by a manual check on a Linux desktop.
