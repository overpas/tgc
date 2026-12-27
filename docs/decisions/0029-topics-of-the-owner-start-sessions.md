# 0029. A topic of the owner starts a session through its missing record

- Status: proposed
- Date: 2026-12-27
- Feature: topic-starts-session

## Context

A topic that the owner creates in a project group becomes a session at once, and a message or `/new`
in any topic of a project group with no session starts one there
([business spec](../features/topic-starts-session/business-spec.md)). The topic keeps the name of the
owner, but tgc gives the topic of a new session the first words of its first message. The owner did
not take part in the technical planning, so this record is an assumption.

From the documentation of the Bot API, not measured: the creation of a topic comes to the bot as a
service message with the name of the topic, from the account that made it. A message in a topic has
a mark for this. A reply in the General topic can have a thread id with no such mark.

## Decision

- The Bot API client gives the creation of a topic by the owner to the loop as an update of its own
  kind, apart from the messages, so that it is never a prompt.
- A topic of a project group has no session when no session record names it. tgc keeps no list of
  empty topics.
- The start of a session takes a topic. `/new` in the Main chat and in the General topic makes a topic
  first; the other causes give the topic of the owner. After a failed start, tgc closes only a topic
  that it made.
- The record of a session gets a mark that the owner named its topic. One place in the loop renames
  topics, and it leaves a topic with this mark alone. The mark is an optional field, and the state
  stays at version 2.

## Invariants

- A topic holds at most one session record. Why: the loop finds the session of a message by its
  topic, and Telegram can deliver the creation again after a crash of tgc. Source: user (business
  spec, criterion 14). Enforced by: a unit test of the loop in which the creation of a topic with a
  record starts nothing.
- A message starts a session only when Telegram marks it as a message of a topic. Why: a reply in the
  General topic can carry the id of a thread that is no topic. Source: external: Telegram (Bot API).
  Enforced by: a unit test of the loop with a reply in the General topic.
- tgc never changes the name of a topic that the owner named. Source: user (business spec, criterion
  3). Enforced by: unit tests of the loop for the first prompt and for a session that paused before
  its first prompt.
- A state file with no mark loads with no loss, and its topics count as not named by the owner. Why: an
  owner who updates tgc keeps the sessions. Source: user ([0006](0006-sessions-in-the-state.md)).
  Enforced by: a unit test of the state store.

## Left to code

The names, the texts of the notes, and how the loop shows a topic whose name it does not know.

## Alternatives

- A list of the topics that the owner created, in the state: it tells an empty topic from a leftover
  one, but the owner chose one rule for each topic with no session.
- A comparison of the recorded name with "New session" in place of the mark: no new field, but it fails
  for a topic that the owner names "New session" and for a topic whose name tgc does not know.
- The creation as a message with no text and a flag: a smaller change, but each place that handles a
  message must then know the flag.

## Consequences

- A message in a leftover topic of a session that tgc no longer knows starts a new session.
- An older tgc that writes the state file drops the marks.
