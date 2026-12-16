# Linux support: technical design

## Constraints and invariants

- The behavior on macOS does not change: the same keychain items, agent file, log path, system
  calls and texts. Why: macOS owners use tgc now. Source: user (issue #23, constraints). Enforced
  by: the unit and e2e tests on macOS in CI and in the gates.
- Each system service on Linux stays behind the same functions as on macOS, with a stand-in, and
  each new behavior has a test with the stand-ins. Source: user (issue #23, constraints;
  [0005](../../decisions/0005-test-build-stand-ins.md)). Enforced by: the e2e tests on Linux in CI.
- No secret of tgc is in a file on Linux. Source: user (decision board). Enforced by: see
  [0022](../../decisions/0022-linux-secrets-in-the-secret-service.md).
- The tgc folder on Linux is the one that the existing path code of the state gives (the config
  folder of the user). Why: the settings command of #24 writes there in parallel. Source: user
  (release coordination of the milestone). Enforced by: none.

## Approach

- Secrets: [0022](../../decisions/0022-linux-secrets-in-the-secret-service.md). The secret
  package gets a Linux implementation and a check that the store answers; setup calls the check
  before the QR code.
- Background run, log and notice:
  [0023](../../decisions/0023-linux-background-run-through-a-systemd-user-service.md). The
  background package keeps its functions and gets one implementation per system.
- Stand-ins and e2e tests on both systems: [0024](../../decisions/0024-standin-systemd.md).
- Texts: each text that names the Mac, macOS, the keychain or System Settings gets a Linux form,
  chosen by the system at build time; the macOS form stays.
- The Telegram device of the sign-in names the system of the build.
- The process lookup of the desk sessions uses the process list options that Linux `ps` takes on
  Linux, and keeps the macOS options on macOS.
- Release, installer and update: the archive name holds the system and the processor; the release
  job also makes the Linux archives with no cgo; the installer accepts Linux on x86-64 and ARM64.
- CI runs the static analysis, the unit tests and the e2e tests on an Ubuntu runner and on macOS.
- The README gets the Linux requirements, steps, paths and limits.

## Left to code

File layout per system, names of helpers and switches, the unit name, the escaping of unit values,
the texts of the Linux forms within the words of the business spec, and the order of the CI jobs.

## Assumptions

- `github.com/keybase/go-keychain/secretservice` and its D-Bus module build and work with the Go
  version of the project on the supported desktops. The cross build for Linux arm64 succeeded on
  2026-12-15; the real store is untested.
- `/usr/bin/notify-send` or `/bin/notify-send` exists on common desktops (libnotify).
- GitHub Ubuntu runners run the e2e tests with the fake `claude`, as macOS runners do.

## Decisions

- [0022. Secrets on Linux in the Secret Service](../../decisions/0022-linux-secrets-in-the-secret-service.md)
- [0023. A background run on Linux through a systemd user service](../../decisions/0023-linux-background-run-through-a-systemd-user-service.md)
- [0024. A stand-in systemd and a hidden secret store for the e2e tests](../../decisions/0024-standin-systemd.md)

## Risks

- The Mac of the gates cannot run the Linux code: Linux faults show only in CI or on a Linux
  desktop.
- The e2e suite holds many macOS paths and launchd records; making it run on both systems touches
  many test files.
- Other branches of the milestone can take the same decision numbers; this branch merges last and renumbers
  on its rebase.
