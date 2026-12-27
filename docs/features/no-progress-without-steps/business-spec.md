# No progress message for a turn with no step

## Goal

A simple answer from a session has a line `Done · 0 steps · 0:01` above it, which tells the owner
nothing. After this feature, the progress message shows only when there is a step to show, so a
simple answer stands alone in the topic.

## Users and flows

The owner is the only user, as in [feature 1](../session-topic/business-spec.md).

- A simple question:
  1. The owner writes a message to a session, in the topic or at the desk.
  2. The topic shows no progress message.
  3. The answer comes, with nothing above it but the message of the owner.
- A task with steps:
  1. The owner writes a message to a session.
  2. When Claude does the first step, the progress message appears with that step. In a session
     that tgc runs, it has the Stop button.
  3. The progress message continues and ends as it does now.
- A turn that the owner stops before the first step:
  1. The owner sends `/stop` in the topic.
  2. The topic shows only the note `Stopped.`

## Acceptance criteria

1. The progress message of a turn appears with the first step of the turn. Before that, the topic
   shows no progress message. Why: the owner chose "Only with the first step" on the decision board.
2. A turn that ends with no step has no progress message at any time: not when it is answered, not
   when it is stopped or fails, and not when the session ends. The answer or the note of tgc, such as
   `Stopped.` or `Error: …`, is the only message. Why: the owner chose "Only the note stays" on the
   decision board.
3. A turn with one step or more keeps its progress message as now: the steps, the Stop button in a
   session that tgc runs, and the end as `Done` or `Stopped`. The time in it counts from the start of
   the turn, not from the first step.
4. A compaction during a turn is a step, so the progress message appears with
   `Compact conversation`.
5. While a turn has no step, `/stop` in the topic stops it, although there is no Stop button.
6. When a desk session waits for the owner before the first step, the topic shows no progress
   message with `Waits for you` or `Waits for you at the desk`. A question or a plan with buttons
   shows as its own message as now, and `/list` still shows the state of the session.
7. Criteria 1 to 4 apply to sessions that tgc runs and to desk sessions.

## Scope

- In: when the progress message of a turn appears, for sessions that tgc runs and for desk sessions.
  This replaces criteria 1 and 2 of [progress at once](../progress-at-once/business-spec.md) and the
  part of its criterion 4 that repeats them.
- Out: the content of the progress message, the 👀 reaction on a message that waits, the text of the
  restart note, the notes of tgc, and another sign for a slow first answer.

## Edge cases and errors

- A slow first answer, a resume that takes long or a slow start shows no sign until the first step or
  the answer. The owner accepted this with the choice of criterion 1.
- A desk session that has no buttons for a question, because it started before the setup of the
  buttons, gives no sign in the topic when its turn starts with a question. `/list` shows that it
  waits.
- When the owner interrupts a desk turn at the desk before the first step, the topic shows nothing
  for the end of that turn.
- When tgc stops or crashes during a turn with no step, there is no progress message to change. The
  notes that tgc sends in this case stay as they are.

## Security and privacy

- None. The feature shows less than before in the owner's own group.

## Assumptions

- Criterion 6 follows from the choice of criterion 1; the decision board did not show this case.

## Platforms

macOS and Linux, where tgc runs, and the Telegram apps of the owner.

## Design

Decision board: https://claude.ai/artifact/13wXNczyocyGnKD97q8myY

- Turn with no step, working: nothing below the message of the owner.
- Turn with no step, after the end: the answer, or the note `Stopped.` or `Error: …`, alone.
- Turn with a step: the progress message as now, from the first step.
