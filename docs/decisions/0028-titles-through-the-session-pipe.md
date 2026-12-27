# 0028. Titles through the pipe of the running session, and names of the owner in the state

- Status: proposed
- Date: 2026-12-27
- Feature: session-titles

## Context

A session that tgc starts gets a generated title, and a name that the owner gives to a topic stays
([business spec](../features/session-titles/business-spec.md)). The owner settled on the decision
board that Claude Code makes the title with its own request, one time, for the first message, and
that Claude Code stores it. The owner did not take part in the technical planning, so the rest of
this record is an assumption.

Facts, measured on 2026-12-27 with Claude Code 2.1.358 in `claude -p` with stream-json input:

- The control request `generate_session_title`, with the text in `description`, answers with a
  `title` in 2 to 3 seconds, also while a turn works. It adds no line to the conversation that a
  turn shows.
- With `persist` as true, the title goes into the conversation file as an `ai-title` line and into
  the live-session record as the name of the session. With false, neither changes.
- For the text `hi` the answer is a success with a null title.
- In a session with the Sonnet model, Haiku made the title, with 1,223 tokens in and 21 out.
- With `from_reply` in place of `persist`, no answer came in 25 seconds, in two sessions.

From the documentation of the Bot API, not measured: a rename of a topic comes to the bot as a
service message from the account that made it, with the new name. When only the icon changes, the
message has no name.

## Decision

- The driver of the sessions that tgc runs sends the title request on the pipe of the session, after
  the first message. It does not wait for the answer: the title comes to the loop as an event of the
  session, like a reply. No answer, a refusal and an empty title give no event.
- The Bot API client gives a rename of a topic by the owner to the loop as an update of its own kind,
  apart from the messages, so that it is never a prompt and never gets an answer.
- The record of a session in the state gets a mark that the owner named its topic. One place in the
  loop renames topics, and it leaves a topic with this mark alone.
- When a rename of tgc reaches Telegram after the owner named the topic, because it waited in the
  send queue, tgc sets the name of the owner again.
- The mark is an optional field of the record, and the state stays at version 2.

## Invariants

- The request for the title never delays the first message. Source: user (issue #22, constraints).
  Enforced by: a unit test of the loop on the order of the calls to the session.
- A missing answer to the title request blocks nothing. Source: user (issue #22, constraints).
  Enforced by: a unit test of the driver in which the request gets no answer.
- tgc never changes the name of a topic that the owner named. Source: user (decision board).
  Enforced by: unit tests of the loop for the first words, the title, a name from the desk and a
  rename that waits, and an e2e test over a restart of tgc.
- A state file with no mark loads with no loss, and its topics count as not named by the owner. Why:
  an owner who updates tgc keeps the sessions. Source: user
  ([0006](0006-sessions-in-the-state.md)). Enforced by: a unit test of the state store.

## Left to code

The names, the longest text that goes into the request, and the shape of the update.

## Alternatives

- A separate `claude -p` call for each title: it uses only documented options, but it starts one
  more process for each session and needs a model name. The owner rejected it on the board.
- A call that waits for the answer outside the loop: it gives a time limit, but it needs a goroutine
  to stop at the end of the session, for the same result.
- The names of the owner in memory only: a restart of tgc loses them.
- A new version of the state: an older tgc would refuse the file, and it can ignore this field.

## Consequences

- The title request is not in the public documentation, so an update of Claude Code can remove it.
  The topics then keep the first words of the first message.
- A title can come late, because nothing ends the wait for it. It still names the topic, unless the
  owner named the topic or the session ended.
- An older tgc that writes the state file drops the marks.
- When the owner names a topic while a rename of tgc waits, the topic can show the name of tgc for a
  moment.
