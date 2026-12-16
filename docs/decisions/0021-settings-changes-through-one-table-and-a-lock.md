# 0021. Settings changes through one table, a write lock and a reload

- Status: proposed
- Date: 2026-12-16
- Feature: settings-command

## Context

Feature settings-command lets the owner change each setting with `tgc settings` on the Mac and
with `/settings` in the Main chat, and the running tgc uses a new value with no restart. The owner
did not take part in the technical planning, so this record is an assumption. The owner settled on
the board: the running tgc reads the changed file again, also after a hand edit; `keep days`
becomes `keep-days` and the reader still takes the old name; a typed value in the Main chat uses an
explicit wait.

Facts:

- The settings file of [0003](0003-state-and-settings-files.md) is a text file with `name: value`
  lines, read once at the start.
- Two processes can write the file at the same time: the command on the Mac and the running tgc.
  The atomic write of 0003 keeps the file whole, but two read-change-write rounds at the same time
  can lose one change.
- The lock file of tgc shows that tgc runs, and the running tgc holds it for its whole run, so a
  write of the settings cannot use it.

## Decision

- One table of settings in the settings store holds, for each setting, its name, its old names,
  its default, its check with the message for a bad value, its common values and its hint. The
  reader, the Mac command and the bot command take the names, the checks, the values and the
  messages only from this table.
- A change of one setting takes an exclusive lock on a settings lock file of its own in the tgc
  folder, reads the file, replaces the first line of that setting, by its name or an old name, with
  a line of the current name, removes its other lines or adds a line, checks the whole result with
  the reader, writes it atomically and releases the lock. A bad result writes nothing.
- The running tgc compares the content of the settings file with the content that it last used, on
  a timer of a few seconds. A changed good file replaces the values in use. A changed bad file
  keeps the values in use and gives one notice in the Main chat for that content. A change from
  Telegram goes through the same change call and replaces the values in use at once.
- The wait for a typed value is one explicit state of the Main chat, with the setting and the
  settings message, that the routing of a Main chat message checks first.

## Invariants

- A new setting is one entry in the table, and the reader, the Mac command and the bot command
  offer it with no other change. Why: they must not disagree. Source: user (issue #24,
  constraints). Enforced by: a unit test that walks the table through the reader, the change and
  the list.
- Two changes of different settings at the same time keep both. Source: user (issue #24,
  constraints). Enforced by: a unit test of the settings store with parallel changes.
- A bad value changes no byte of the file. Source: user (business spec, criterion 7). Enforced by:
  a unit test of the settings store.
- A bad file at run time keeps the values in use. Source: user (board, mac-apply). Enforced by: a
  unit test of the loop.

## Left to code

The table type, the file name of the settings lock, the timer period up to the 10 seconds of the
business spec, the callback data format and the names of the functions that the loop gets.

## Alternatives

- File events of the operating system for the reload: a dependency or code for each platform, and
  a timer of a few seconds meets the business spec.
- A message from the Mac command to the running tgc over a socket: a hand edit would not reach it.
- A restart after a change: the owner chose a reload on the board.
- The lock file of tgc for the writes: the running tgc holds it for its whole run.

## Consequences

- The running tgc reads a small file every few seconds.
- The next feature that sends Main chat text to an assistant must check the wait first, so that a
  typed value does not go to the assistant.
