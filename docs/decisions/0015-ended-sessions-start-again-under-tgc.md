# 0015. An ended session starts again as a session of tgc

- Status: proposed
- Date: 2026-12-10
- Feature: session-handoff

## Context

A message in the topic of an ended session must start that session again, for a session that tgc
started and for a desk session (business spec, criteria 3 and 4). The record of a session of tgc
has the id that Claude Code continues. The record of a desk session has the key of
[0010](0010-desk-events-through-hooks.md) as its id, and for a desktop app session that key is
not the id that Claude Code continues. [0011](0011-desk-sessions-in-the-state.md) says in its
context that tgc never continues a desk session; this record changes that for an ended desk
session. The owner did not take part in the technical planning, so this record is an assumption.

## Decision

- The record of a desk session also holds the id of its latest conversation in Claude Code and
  the folder that the session runs in, which the desk events give. The record keeps the folder of
  the project for its group, and a session in a worktree runs in another folder. Both fields are
  optional, and the version of the state file stays 2.
- A new start, a continued pause and the desk command of an end note use the folder that the
  session runs in, and the folder of the project when the record has none.
- A new start of an ended session is a continued session of tgc, through the same path as a
  paused session of [0006](0006-sessions-in-the-state.md). The record keeps its topic. A desk
  record loses the desk mark and takes the conversation id as its id.
- When a desk session appears whose record is a session that tgc runs, tgc stops its own process
  first. The record then gets the desk mark, as 0011 says for a session of tgc that the owner
  continues at the desk.

## Invariants

- tgc starts no process for a session while a live-session record of Claude Code names its id.
  Why: two processes that continue one session break the record of the conversation. Source:
  external: Claude Code (architecture plan, verified facts). Enforced by: an e2e test in which a
  live-session record names the ended session, and the message in its topic gets the desk note
  and starts no process.
- A record that starts again under tgc has no desk mark. Why: the recovery of feature 4 must
  pause it after a crash, and 0011 keeps the recovery away from each record with the mark. Source:
  user (business spec, criterion 9). Enforced by: a unit test of the loop that starts an ended
  desk record again and checks the record.
- When a session of tgc continues at the desk, tgc stops only the process that it started for that
  session. Why: the owner works in the desk process. Source: user (business spec, security).
  Enforced by: a unit test of the loop in which the desk event names the process of the desk, and
  only the session of tgc gets the stop.
- tgc continues a session only in a folder that holds its conversation. Why: Claude Code finds a
  conversation by its folder, so a session from a worktree that starts again in the folder of the
  project finds no conversation. Source: external: Claude Code (the conversation folders that
  [0012](0012-desk-sessions-from-the-live-records.md) measured). Enforced by: a unit test of the
  driver that gives the folder only when it holds the conversation, and a unit test of the loop
  in which a session from a worktree keeps its folder through a pause and a new start.
- tgc reads a desk record with no conversation id, and does not start it again. Why: a record of
  an earlier build has no such id, and a guess can continue another conversation. Source: user
  (business spec, criterion 15). Enforced by: a unit test of the state store, and a unit test of
  the loop for the answer.

## Assumptions

- A new start never gives two records the same id: when another topic holds the conversation, the
  message gets a refusal with a link to that topic. Why (inferred): the loop finds a record by its
  id, so a second record with that id makes the status, the deletion and the live session act on
  the wrong topic. Enforced by: a unit test of the loop in which another topic holds the
  conversation.

## Left to code

The names of the fields, when the loop writes them, the text of the refusal, and how the loop
tells that a desk event belongs to a session that tgc runs.

## Alternatives

- The conversation id as the key of each desk session: one id for all records, but the desktop
  app gives a session a new conversation id while its topic must stay, which is why 0010 chose
  the key.
- A second record for the session of tgc: no change of a record, but one topic then has two
  records, and each lookup by topic must choose.
- The id from the conversation files of Claude Code when the message comes: no new field,
  but only the driver may read those files ([0004](0004-package-layout.md)), and the latest file
  of a folder can belong to another session.

## Consequences

- A desk record of an earlier build cannot start again from Telegram until a desk event of that
  session gives its conversation id.
- A session can change between a desk session and a session of tgc many times, and it keeps one
  record and one topic.
