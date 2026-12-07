# 0006. Sessions in the state file, version 2

- Status: proposed
- Date: 2026-12-07
- Feature: many-sessions

## Context

The state file of [0003](0003-state-and-settings-files.md) holds the owner, the bot, the Community
and the group of each project, at version 1. Sessions are not kept. Feature 4 requires that tgc
knows its sessions after a stop, a crash or a restart: it lists paused and ended sessions,
continues a paused session at the next message, deletes the topic of an ended session after the
set time, and after a crash stops a leftover process and marks the progress message "Stopped"
(business spec). The owner did not take part in the technical planning, so this record is an
assumption.

## Decision

The state file goes to version 2 and gets a list of sessions. Each record holds what a restart
needs: the session id, the folder, the chat and the topic, the name of the topic, the status
(open, paused or ended), the time of the start and of the end, the process id of the running
session and the id of the progress message while a turn works. tgc reads a version 1 file as a
version 2 file with no sessions, and writes version 2.

## Invariants

- tgc writes the record of a session before it reports the session to the owner, and writes
  each change of the status before it acts on it. Why: a crash at any moment must leave each
  session that the owner can see in the state, or the next start cannot pause it or delete its
  topic. Source: user (business spec, criteria 17 and 22). Enforced by: an e2e test that kills
  tgc while a turn works and checks the note at the next start.
- tgc reads a version 1 state with no loss of the projects. Why: an owner who updates tgc keeps
  the groups of the projects, or each project gets a second group. Source: user (business spec of
  feature 1: a project that has a group makes no new group). Enforced by: a unit test of the
  state store.
- tgc still refuses a version that it does not know. Source: user
  ([0003](0003-state-and-settings-files.md)). Enforced by: a unit test of the state store.
- The state holds no secret. Source: user ([0003](0003-state-and-settings-files.md)). Enforced
  by: the e2e test of [0002](0002-secrets-in-keychain.md).

## Left to code

The field names, the encoding of the times, and when the record of a deleted topic leaves the
file.

## Alternatives

- One file for each session in a folder of tgc: no change of the version, but a crash between two
  files can leave a session with no project, while the atomic write of one file keeps both together.
- The session records of Claude Code as the source: they hold no topic and no status of tgc, and
  only the driver may read them ([0004](0004-package-layout.md)).

## Consequences

- An older tgc refuses the new state file; the owner cannot go back to an older build without
  the loss of the state.
- tgc writes the state more often: at each start, end, pause and turn of a session. The whole file
  is small, so each write stays fast.
