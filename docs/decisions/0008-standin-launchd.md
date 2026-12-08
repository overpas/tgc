# 0008. A stand-in launchd for the e2e tests

- Status: accepted
- Date: 2026-12-08
- Feature: run-in-background

## Context

The e2e tests check each feature with no person present and never touch the data of the owner
([0005](0005-test-build-stand-ins.md)). The background run of
[0007](0007-background-run-through-launchd.md) calls `launchctl` and `osascript`. A test that
called the real `launchctl` would load an agent in the session of the owner. The criteria of the
business spec need a process that launchd starts, starts again after a crash and stops. The owner
accepted this record after the build.

## Decision

- The `standin` build takes the path of a fake `launchctl` from a test switch. With no switch, it
  records each call in a file under the stand-in folder and starts nothing. It never runs the real
  `launchctl`.
- A fake `launchctl` program in the e2e folder reads the agent file as launchd does: it starts the
  named program with the environment and the log of the file, starts it again after an exit that
  is not a success with the wait of the file, and stops it with the stop signal.
- The `standin` build writes each notification to a file under the stand-in folder in place of
  `osascript`.

## Invariants

- An e2e test never loads a real launchd agent and never shows a real notification. Why: a real agent starts again at each login of the owner. Source: user
  (testing conventions). Enforced by: the `standin` tag and the temporary HOME of each e2e test.
- The release build has no switch of the stand-ins. Source: user
  ([0005](0005-test-build-stand-ins.md)). Enforced by: the e2e test that builds tgc with no tag
  and finds no stand-in switch name in the binary.

## Left to code

The name of the switch, the file formats of the records and the notifications, and the subset of
the agent file keys that the fake reads.

## Alternatives

- A test that plays launchd itself: each test repeats the start and the restart, and no code
  checks the agent file as launchd reads it.
- An in-process stand-in that starts tgc as a child of the command: the child ends with the
  command, so no test can check a start after the end of `tgc start`.

## Consequences

- The fake reads only the keys that tgc writes, so a key that launchd reads in another way is
  tested only by the manual check.
