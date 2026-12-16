# Progress at once

## Goal

When the owner writes to a session from Telegram, the topic can show nothing for a long time: a
resume, a compaction or a slow first answer makes no progress message, and a message that waits
for the current turn gets no sign. The owner then thinks that the session did not continue. After
this feature, the topic shows at once that the session works on the message, shows a compaction,
says after a restart that the session continues in the topic, and marks a message that waits.

## Users and flows

The owner is the only user, as in [feature 1](../session-topic/business-spec.md).

- A message to a working session:
  1. The owner writes a message in the topic of a session.
  2. The progress message appears at once, before Claude does a step. In a session that tgc runs,
     it has the Stop button.
  3. When Claude Code compacts the conversation, the progress shows it as a step.
  4. The answer comes, and the progress message stays as `Done`.
- A message to an ended desk session:
  1. The owner writes in the topic of an ended desk session.
  2. The topic says that the session continues there and that the message went to it, then the
     progress message appears.
- A message while a turn runs:
  1. The owner writes a second message while the session works on a turn.
  2. The message gets the 👀 reaction.
  3. When the session takes the message, the 👀 goes away and the progress of its turn appears.

## Acceptance criteria

The progress message:

1. When tgc gives a message from the topic to a session that tgc runs, the progress message of
   that turn appears at once, before the first step, with the header `Working · 0 steps · 0:00`
   and the Stop button. Why: issue 28, item 1.
2. A turn that ends with no step keeps its progress message after the answer as
   `Done · 0 steps · m:ss`, as a turn with steps does. Why: the owner chose "Keep it as Done" on
   the decision board.
3. When Claude Code starts a compaction of the conversation during a turn, the progress shows the
   step `Compact conversation`. This applies to a compaction that the owner asks for and to an
   automatic one, also on a resume. Why: issue 28, item 1.
4. Criteria 1 to 3 apply to each turn of a desk session too: its progress message appears when the
   session takes the prompt, typed at the desk or sent from the topic, and a compaction shows as a
   step. A desk progress message has no Stop button. Why: the owner chose "All desk turns" on the
   decision board.

The restart note:

5. When a message starts an ended desk session again, the topic gets this line before the progress
   message: "The session continues here, and your message went to it. To use it at the desk again,
   open it there." Why: the owner chose "Continue first, desk hint second" on the decision board.
6. A session that tgc ran gets no restart note. The restart rules of [decision
   0015](../../decisions/0015-ended-sessions-start-again-under-tgc.md) stay as they are.

A message that waits:

7. A message that comes while the session works on a turn gets the 👀 reaction from the bot, and
   tgc sends no note for it. This applies to a session that tgc runs and to a desk session; the
   desk note "Waits: Claude finishes the current turn first." goes away. Why: the owner chose the
   reaction for both kinds of session on the decision board.
8. When the message leaves the queue, the 👀 goes away: when the session takes it, and when Stop,
   a hand-over to the desk or a pause drops it. Why: the owner chose "Remove it" on the decision
   board.
9. A dropped message also gets the note that it was not sent, for example "1 waiting message was
   not sent."
10. Each waiting message gets its own 👀, and the session takes the messages in the order that the
    owner sent them.

## Scope

- In: the progress at the prompt, the compaction step, the text of the restart note, the reaction
  on a waiting message, for sessions that tgc runs and for desk sessions.
- Out: the restart rules, the pinned status message of a topic (issue 29), question and plan
  buttons for desk sessions (issue 26), a Stop button for desk sessions.

## Edge cases and errors

- Telegram calls for the progress, the reaction and its removal go through the send queue of tgc
  and keep its rate limits. When the turn is fast, the first progress message and the answer can
  come close together; the progress still comes first.
- When Claude Code compacts the conversation outside a turn, for example a manual compaction at the
  desk with no prompt, the topic shows nothing for it.
- When a desk turn gets no end, for example the owner interrupts it at the desk, its progress stays
  `Working` until the next prompt or the end of the session, which shows it as `Stopped`, as for a
  desk turn with steps.
- When Telegram refuses the reaction or its removal, the message still waits and goes to the
  session; tgc logs the error and sends no other sign.

## Security and privacy

- None. The feature shows only the state of a turn and a reaction on a message of the owner in the
  owner's own group.

## Assumptions

- The reaction of the bot can make a Telegram notification for the owner, by the owner's
  notification settings for reactions.

## Platforms

macOS, where tgc runs, and the Telegram apps of the owner.

## Design

Decision board: https://claude.ai/artifact/EckSq4zTD7LwUmKszSyzRf

- Progress at the prompt: header `Working · 0 steps · 0:00`, the Stop button in a session that tgc
  runs.
- Compaction: the step line `Compact conversation` in the progress.
- Turn with no step, after the answer: `Done · 0 steps · m:ss` above the answer.
- Waiting message: 👀 on the message of the owner; it goes away when the message leaves the queue.
- Restart of a desk session: the restart note line, then the progress message.
