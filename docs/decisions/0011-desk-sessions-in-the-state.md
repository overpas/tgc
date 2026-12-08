# 0011. Desk sessions in the state file

- Status: proposed
- Date: 2026-12-08
- Feature: desk-sessions

## Context

[0006](0006-sessions-in-the-state.md) keeps each session of tgc in the state file at version 2.
Desk sessions need the same: a topic to reopen, a time of the end for the deletion, an entry in
`/list`, and a progress message to mark after a crash (business spec, criteria 19, 20, 23 and
27). A desk session differs: tgc did not start it, must never stop it, and never continues it. The
owner did not take part in the technical planning, so this record is an assumption.

## Decision

A desk session is a session record of version 2 with a mark "desk", which an older file does not
have. Its id is the key of [0010](0010-desk-events-through-hooks.md), and its process id is the
process of Claude Code. The version stays 2. A record of a session of tgc that the owner continues
at the desk gets the mark and keeps its topic.

## Invariants

- tgc reads a version 2 file with no mark as a file with no desk session. Why: an owner who updates
  tgc keeps the sessions of feature 4. Source: user ([0006](0006-sessions-in-the-state.md)).
  Enforced by: a unit test of the state store.
- The recovery of feature 4 never pauses, stops or continues a desk record. Why: the owner works
  in that session at the desk. Source: user (business spec, security). Enforced by: the unit test of the recovery in
  [0010](0010-desk-events-through-hooks.md).

## Left to code

The name of the mark and when a desk record leaves the file.

## Alternatives

- A version 3 file: an older tgc then refuses the file, with no gain, because an older tgc ignores
  the mark.
- No record for desk sessions: the topic of a session that ended while tgc did not run stays open,
  and `/list` cannot show desk sessions.

## Consequences

- An older tgc that reads a file with desk records sees them as its own sessions; going back to an
  older build after this feature can pause desk topics, and can stop a desk process whose command
  line names the session id.
