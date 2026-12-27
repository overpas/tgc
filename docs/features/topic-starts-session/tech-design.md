# Start a session by creating a topic: technical design

## Constraints and invariants

- tgc never runs two processes that continue one session. Why: two processes break the record of the
  conversation. Source: external: Claude Code
  ([0015](../../decisions/0015-ended-sessions-start-again-under-tgc.md)). Enforced by: the checks that
  0015 names; a new session has a new id.
- A prompt that tgc posts from the account of the owner for a desk session never starts a session. Why:
  it comes back to the bot as a message of the owner. Source: external: Telegram
  ([0009](../../decisions/0009-desk-prompts-from-the-account.md)). Enforced by: a unit test of the loop
  with such a message in a topic that has no session.
- The invariants of [0029](../../decisions/0029-topics-of-the-owner-start-sessions.md).

## Approach

The client of the Bot API tells the creation of a topic apart from a message. The loop has one start
of a session in a given topic, and each cause uses it: the creation, a text, a file, a voice message
and `/new`. The prompt then goes the way of each prompt in a live session. The record keeps that the
owner named the topic.

## Left to code

The texts, the names, and where a file waits while its session starts.

## Assumptions

- The mark of a message in a topic and the event of a new topic come as the Bot API documents them.
  The manual check on real Telegram must confirm this.
- A message in a topic can also carry the name of the topic. When it does not, `/list` uses the first
  words of the first message.

## Decisions

- [0029. A topic of the owner starts a session through its missing record](../../decisions/0029-topics-of-the-owner-start-sessions.md)

## Risks

- The tests use a stand-in for Telegram, so only the manual check shows the real events.
- A branch for generated session titles adds the same mark to the record. The branch that lands second
  must keep one mark and one place that renames topics.
