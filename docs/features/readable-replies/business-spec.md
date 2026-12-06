# Readable replies and progress

## Goal

On the phone, the replies of Claude are hard to read as plain text, and the topic shows nothing
while Claude works. After this feature, replies show with formatting, long replies come complete
in more than one message, one silent progress message shows the work of the turn, and the final
answer alerts the phone.

## Users and flows

The owner is the only user, as in [feature 1](../session-topic/business-spec.md).

1. The owner writes in a session topic, as in feature 1.
2. When Claude starts its first tool in the turn, a progress message appears in the topic. It does
   not alert the phone. It shows "Working", the number of steps, the time since the start of the
   turn and the latest steps, one line for each.
3. Each new step and each note that Claude writes between two tools change the same progress
   message.
4. When Claude asks for a permission, the request comes as a new message with the buttons, as in
   feature 1. After the tap, the progress message above it continues to change.
5. When the turn ends, the progress message changes to "Done" with all steps folded, and the final
   answer comes as a new message with formatting. The phone alerts.

## Acceptance criteria

Formatting:

1. A reply shows bold, italic, strikethrough, inline code, code blocks, links, quotes and lists
   with the formatting of Telegram.
2. A heading shows as a bold line.
3. A table shows as a monospace code block with the columns aligned.
4. The characters `<`, `>` and `&` in a reply show as Claude wrote them.
5. When Telegram refuses the formatted text of a message, the same text comes without
   formatting, and no text is lost.

Long replies:

6. A reply longer than one Telegram message comes as more than one message, in order, and with
   no text lost.
7. A part ends at the end of a paragraph or a line when one is near. A code block that does not
   fit in one part continues as a code block in the next part.
8. Only the first part of the final answer alerts the phone.

Progress:

9. A turn with no tool shows no progress message.
10. At the first tool of a turn, a progress message appears that does not alert the phone. It
    shows "Working", the number of steps and the time since the start of the turn.
11. The progress message has one line for each step: the name of the tool and its main input,
    such as the command, the file or the search pattern. A file in the project folder shows with
    its path from that folder. A long line is cut.
12. The progress message shows the latest 8 steps, newest at the bottom. The older steps show as
    one count, such as "6 earlier steps".
13. The latest note that Claude writes between two tools shows in the progress message above the
    steps. A new note replaces the old one. A note longer than 300 characters is cut.
14. Each change of the turn goes to the same progress message. A permission request does not
    start a new progress message.
15. At the end of the turn, the progress message changes to "Done", the number of steps and the
    time, with all steps in a folded quote that opens with a tap. When the steps do not fit in one
    message, the oldest steps show as one count.
16. A turn that ends with an error changes the progress message to "Stopped" with the number of
    steps and the time, and the error comes as in feature 1.
17. When the session ends during a turn, by `/close`, by a stop of tgc or by itself, the progress
    message changes to "Stopped" before the note of the ended session.

The final answer:

18. The final answer of a turn is a new message below the progress message, and it alerts the
    phone.

The message limit of a group:

19. tgc sends at most 20 messages and changes of messages to one group in each minute. The
    topics of a group share this limit. Why: Telegram makes a bot wait after about 20 messages
    and changes in a minute to one group, for all its topics together (spike e).
20. A permission request and a final answer never wait for a change of a progress message. When
    tgc must wait for the limit, it sends permission requests first, then final answers and other
    messages, then changes of progress messages. Why: Claude waits for the answer to a permission
    request, and the final answer is what the owner waits for.
21. When a change of a progress message waits, a newer state of the same message replaces it, so
    that only the latest state is sent.
22. When Telegram asks tgc to wait, tgc waits and then sends in the same order.

Feature 1 stays:

23. Each behavior of feature 1 that this spec does not change stays as it is.

## Scope

- In: formatting of the final answer, long replies in parts, the progress message with the steps
  and the latest note, the "Done" and "Stopped" states, the shared limit of a group with the order
  of the messages.
- Out:
  - Formatting of the permission request and of the texts of tgc itself.
  - Text that streams in while Claude writes it.
  - The output of a tool, diffs and files (feature 10).
  - Questions with options, a stop of a running turn, the mode and the model (feature 3).

## Edge cases and errors

- A reply with Markdown that is not complete, such as a code block that does not close: the text
  shows with the formatting that is complete and with no text lost.
- A reply that is only a table or only a code block longer than one message: it comes in parts,
  and each part is a code block.
- Telegram refuses a change of the progress message, for example because the owner deleted it:
  tgc continues the turn and the final answer comes as usual.
- Many sessions of one project work at the same time: their messages share the limit of the group,
  and their progress messages change less often.
- A step with no main input shows the name of the tool only.

## Security and privacy

- The progress message shows commands, file paths and search patterns of the session. They go
  only to the topic of the session, in the private group of the owner, as the replies of feature 1
  do.
- The text of Claude can hold characters that Telegram reads as formatting tags; tgc shows them as
  text, so that a reply cannot add a link or a format that Claude did not write.

## Assumptions

- Only the first part of a long final answer alerts the phone, so that one answer gives one alert.
- A step of a sub-agent does not show as a step of its own; the start of the sub-agent is one
  step.
- The note in the progress message shows without formatting.
- The time in the progress message changes only when the message changes; it is not a live clock.

## Platforms

macOS for tgc. Telegram on any device for the owner; the manual check uses Telegram for Android.

## Design

Decision board: https://claude.ai/artifact/Rpgh6GBwZ7d1yk8QJKCsDX. No design artifact: the
feature has no screen of its own, only messages in Telegram.

- Progress, working: "Working · 4 steps · 0:42", the latest note in a quote, then the latest 8
  steps, one per line, with a count of the earlier steps.
- Progress, after a permission request: the same message above the request, still changing.
- Progress, done: "Done · 6 steps · 1:12" with all steps in a folded quote.
- Progress, stopped: "Stopped · 3 steps · 0:20".
- Final answer: a new message with formatting; a table as a monospace block; a long answer in
  parts.
