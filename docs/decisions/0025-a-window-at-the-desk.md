# 0025. A window at the desk through the system, outside the process of tgc

- Status: proposed
- Date: 2026-12-26
- Feature: open-at-desk

## Context

The owner opens a session of tgc in a window on the computer from Telegram (business spec, criteria
1 to 20). The owner settled on the decision board: a setting chooses a terminal or the Claude
desktop app, both macOS and Linux get the feature, and a failed opening pauses the session. The
owner did not take part in the technical planning, so this record is an assumption.

Facts measured on 2026-12-26 on macOS with Claude Code 2.1.358:

- macOS opens an executable command file in the app that the owner chose for such files, Terminal by
  default, with no permission question, and gives an error when the app is missing.
- Claude Code has a flag that continues a session in the Claude desktop app and ends within seconds.
  It keeps the id of the session. It refuses to run when its output is not a terminal.
- The `script` program of macOS gives a command a terminal and ends with the exit code of the
  command.

The unit of [0023](0023-linux-background-run-through-a-systemd-user-service.md) makes systemd kill
each process that is left in the unit when tgc stops.

## Decision

- One package opens a window for a command that the driver of sessions gives. It knows the system
  and no term of Claude Code; the driver knows the flags and no system program.
- For a terminal, tgc writes a short script that deletes itself, goes to the folder of the session
  and becomes the command. On macOS, `open` hands the script to the app for command files. On Linux,
  tgc gives the script to `xdg-terminal-exec`, else to `x-terminal-emulator`.
- For the desktop app, tgc runs the command of the driver in a terminal that `script` gives it, with
  a time limit. The last line of its output is the reason when it fails.
- On Linux, the window starts in a systemd scope of its own, and takes the display variables from
  the user manager when tgc does not have them.
- The opening runs outside the loop and reports its result to the loop. The process of tgc for the
  session ends, and the record leaves the running state, before the opening starts.
- From the start of the opening, the loop holds the topic as opening until a desk session takes it,
  the opening fails, or one minute passes. It does not save this in the state.
- A record of an ended desk session takes its conversation id as its id before the opening, as for a
  new start in [0015](0015-ended-sessions-start-again-under-tgc.md).
- The test build records each opening in a file of the stand-in folder and opens nothing. A file in
  that folder makes the opening fail with its text.

## Invariants

- The process of tgc for a session ended before the window of that session starts to open. Why: two
  processes that continue one session break the record of the conversation. Source: external: Claude
  Code (architecture plan, verified facts). Enforced by: a unit test of the loop in which the
  opening finds the session of tgc already stopped.
- While a topic is opening, nothing starts its session. Why: the same. Source: user (business spec,
  criterion 19). Enforced by: unit tests of the loop with a message, a file, the command and a tap.
- Text from Telegram never reaches the script or an argument of a system program. Why: it would run
  as a command of the owner. Source: user (business spec, security). Enforced by: a unit test of the
  script with a folder that holds quotes, spaces and a line break.
- The release build runs the system programs of the window only by absolute system paths. Why: a
  program on the search path could take their place. Source: user (architecture plan, risks).
  Enforced by: none.
- A test never opens a real window. Why: the tests run on the computer of the owner. Source: user
  (testing conventions). Enforced by: the `standin` tag of the e2e build; the unit tests replace the
  opening of the loop.
- A stop of tgc on Linux does not close a window that tgc opened. Why: the owner works in it. Source:
  user (business spec of session handoff, security). Enforced by: a unit test of the Linux command
  that finds the scope.

## Assumptions

- A terminal on Linux runs the script as its command when it gets the shell and the script as
  arguments. Only a manual check on a desktop tests it.
- The `script` program of Linux gives the exit code of the command with its flag for this.
- The Claude desktop app may not exist on Linux. The reason of Claude Code then shows in the topic.

## Left to code

The names, the text of the script beyond its three steps, the time limits, the list of display
variables, and the format of the stand-in files.

## Alternatives

- Terminal through AppleScript: a window with no file, but macOS asks for the permission to control
  Terminal, and only Terminal understands it.
- A pseudo-terminal in Go: no system program for the desktop app, but a new dependency.
- The deep link of the desktop app: no terminal is needed, but the link has no documentation, and
  the flag of Claude Code has.
- The opening state in the state file: it survives a restart of tgc in that minute, but a stale mark
  blocks a topic.
- The session as ended while the window opens: the topic would close and get a day of deletion,
  which the owner rejected on the board.

## Consequences

- After a restart of tgc in the minute of an opening, a message can start the session under tgc
  while the window still opens. The check of the live-session records then covers all but the first
  seconds.
- tgc cannot see a failure of Claude Code inside the terminal window. The session then stays paused
  or ended, and a message continues it.
- The flag for the desktop app can change with an update of Claude Code.
