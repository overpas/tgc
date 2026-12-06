# 0003. A JSON state file and a text settings file

- Status: accepted
- Date: 2026-12-06
- Feature: session-topic

## Context

tgc must remember, after a restart, the owner, the bot, the Community, the group "tgc" and the
group of each project. The owner sets the number of folders in the list of a new session in a
settings file (decision board). Sessions are not kept in this feature.

## Decision

tgc keeps a versioned JSON state file and a text settings file with lines `name: value`, both in
the folder `tgc` of the application support folder of the user.

## Invariants

- The state and the settings hold no secret. Why: they are plain files. Source: user (decision
  board). Enforced by: the e2e test of [0002](0002-secrets-in-keychain.md).
- A write of the state never leaves a half-written file. Why: a stop of tgc during a write must
  not lose the map of projects to groups, or the next session makes a second group. Source:
  user (business spec: a project that has a group makes no new group). Enforced by: a unit test
  of the state store.
- The state has a version field, and tgc refuses a state with a version that it does not know.
  Why: later features extend the state. Source: user (decision board). Enforced by: a unit test
  of the state store.
- A settings value for the number of folders that is not a whole number from 1 to 100 stops the
  start with a message that names the setting. Source: user (business spec). Enforced by: a unit
  test of the settings reader.

## Left to code

The field names, the file names, and the behavior for unknown settings names.

## Alternatives

- SQLite: a large module, and a settings file is still necessary for the owner to edit.

## Consequences

- Standard library only.
- tgc reads and writes the whole state each time, which fits some hundred projects.
