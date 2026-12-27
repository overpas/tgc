# Show the status of a session in its topic: technical design

## Constraints and invariants

- Only the drivers read the hook events, the live-session records and the conversation files. Source:
  user ([0004](../../decisions/0004-package-layout.md)). Enforced by: none.
- Messages and edits go through the send queue of their group, under its limit. Why: edits and messages
  share one limit of 20 in each minute. Source: measured: 2026-12-06. Enforced by: the unit tests of
  the send queue.
- The loop never waits for an answer of Claude Code on its period. Why: one slow session would stop each
  topic. Source: measured: 2026-12-27 (the request for the current effort waits up to its time limit).
  Enforced by: none.
- The invariants of [0030](../../decisions/0030-session-status-from-the-drivers.md).

## Approach

Each driver answers with the status that it knows, at once. The loop compares it with the record of the
session on the period of the live-session list, after a command that changes a value, and at an event of
a desk session. When the text differs from the text that Telegram shows, the loop gives the new text to
the send queue. The first delivery gives the id of the message, which goes into the state, and then the
pin follows. `/status` uses the same text.

## Left to code

The text for a status with no values, the names, and where the text of the line is made.

## Assumptions

- Telegram gives the "pinned a message" line of the bot to the bot as an update. The manual check on
  real Telegram must confirm this.
- A pin and a deletion count against the message limit of the group, as an edit does.

## Decisions

- [0030. The status of a session from its driver, kept in the state](../../decisions/0030-session-status-from-the-drivers.md)

## Risks

- The tests use a stand-in for Telegram, so only the manual check shows the real pin and its line.
- The hook fields and the conversation file can change with an update of Claude Code.
