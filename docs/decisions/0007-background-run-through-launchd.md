# 0007. A background run through a launchd agent of the owner

- Status: accepted
- Date: 2026-12-08
- Feature: run-in-background

## Context

tgc must start when the owner logs in, start again after a crash, stay stopped after a problem
that only the owner can fix, and be stopped, started and removed from the terminal (business
spec). The build is not signed and is not an app bundle until the release build (roadmap feature
13). A program that launchd starts gets a minimal environment: no `PATH` of the owner and no
`TGC_API_ID` or `TGC_API_HASH`, which a source build needs. Spike d showed that `claude` runs with
no sign-in error under such an agent. The owner accepted this record after the build.

## Decision

- The setup writes a launchd agent file for the owner in the LaunchAgents folder of the user and
  loads it in the GUI domain of the owner with `/bin/launchctl`. The file names the tgc file of the
  setup, runs it at load, and starts it again only after an exit that is not a success, with a wait
  between two starts.
- The file carries the environment that tgc needs at login, taken from the terminal of the setup:
  the search path, the language, and the app id and hash of a source build. It is readable only by
  the owner.
- tgc in the background ends with success after a problem that only the owner can fix, so that
  launchd does not start it again, and shows the problem in a macOS notification through
  `/usr/bin/osascript`. Each other error ends with a failure, so that launchd starts tgc again.
- The output of tgc in the background goes to a log file in the Logs folder of the user. tgc keeps
  only the recent part of it.
- `tgc stop` unloads the agent and keeps its file, so that the next login loads it again. `tgc
  start` unloads and loads it again. `tgc signout` and `tgc uninstall` unload it and delete its
  file.
- A new package of `internal` holds the agent file, the calls of `launchctl` and `osascript`, the
  log, and their stand-ins.

## Invariants

- The agent file, the log and the notification hold no secret. Why: they are plain files and
  text, open to each agent on the Mac. Source: user ([0002](0002-secrets-in-keychain.md)).
  Enforced by: the e2e test of 0002, which searches each file under the temporary HOME after a
  setup that writes the agent file.
- The release build runs `launchctl` and `osascript` only by their absolute system paths. Why: a
  program on the search path could take their place. Source: user (architecture plan, risks: a
  Mac that runs coding agents with shell access). Enforced by: none.
- After a problem that only the owner can fix, tgc does not start again until the owner starts it
  or logs in again. Source: user (decision board, problems). Enforced by: an e2e test with the
  stand-in launchd of [0008](0008-standin-launchd.md).
- After a crash, tgc starts again within 30 seconds. Source: user (business spec, criterion 7).
  Enforced by: an e2e test with the stand-in launchd that kills tgc.

## Left to code

The label of the agent, the wait between two starts, the time that launchd gives tgc to pause the
sessions, the names of the variables in the agent file, the size of the log, the texts of the
notifications, and how tgc knows that launchd started it.

## Alternatives

- The service management framework of macOS: it needs a signed app bundle, which comes only with
  the release build.
- A login item that opens a terminal window: the window can be closed, and nothing starts tgc
  again after a crash.
- The app id and hash in the keychain: each keychain item of an unsigned build asks the owner once
  after each new build, and a source build already keeps them in a plain shell file of the owner.

## Consequences

- macOS shows its own note that a background item was added, and the owner can turn tgc off in
  System Settings.
- The notification can show under the name of the helper app of macOS until the release build.
- A move of the tgc file stops the start at login until a new setup.
- The release build can replace the agent file with the service management framework.
