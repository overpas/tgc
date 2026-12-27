# Generated short names for sessions that tgc starts: technical design

## Constraints and invariants

- The invariants of [0028](../../decisions/0028-titles-through-the-session-pipe.md) apply.
- The setting is one entry in the table of settings. Why: the reader, the command on the Mac and the
  command of the bot must not disagree. Source: user
  ([0021](../../decisions/0021-settings-changes-through-one-table-and-a-lock.md)). Enforced by: the
  unit test that 0021 names.
- tgc acts only on a rename from the user id of the owner. Source: user (business spec, security).
  Enforced by: a unit test of the Bot API client.
- Code outside the driver uses no term of Claude Code for the title. Source: user (architecture
  plan, other agents). Enforced by: none.

## Approach

- The driver of the sessions that tgc runs asks for the title and reports it as an event.
- The loop asks for it after it hands over the first message, when the setting is on, the message
  has a text of its own and the owner did not name the topic. It renames the topic when the event
  comes.
- The Bot API client tells a rename of a topic apart from a message. The loop writes the name and the
  mark to the record of the session, also for a desk session.
- The stand-in for Claude Code answers the title request, and the stand-in for the Bot API sends the
  rename of the owner, so that the tests need no phone and no account.

## Left to code

- The place of the setting in the list, and the way the driver tells the loop that no title comes.

## Assumptions

- The text of a voice message counts as the text of the first message, so it gets a title too.
- A task that the assistant in the Main chat gives to a new session counts as its first message.
- A long first message goes into the title request cut to its start, because the start tells what
  the session is about and the call stays small.

## Decisions

- [0028. Titles through the pipe of the running session, and names of the owner in the state](../../decisions/0028-titles-through-the-session-pipe.md)

## Risks

- No stand-in proves the title request of the real Claude Code or the rename message of the real
  Telegram. Only the manual check tests them.
