# Questions, stop, mode and model

## Goal

From the phone, the owner cannot answer a question of Claude, cannot stop Claude when it goes the
wrong way, and cannot change how Claude works. After this feature, a question with options shows
with buttons and the tap is the answer, a plan shows for approval, the owner can stop a running
turn, and the owner can change the mode, the model and the effort of a session from its topic.

## Users and flows

The owner is the only user, as in [feature 1](../session-topic/business-spec.md).

- A question:
  1. Claude asks a question with options. A message "Claude asks" comes to the topic with the
     first question, its options and one button for each option.
  2. The owner taps an option, or writes an own answer as a message in the topic.
  3. The same message changes: the answer goes up as one line and the next question shows. When
     each question has an answer, Claude continues.
- A plan:
  1. In the Plan mode, Claude finishes its plan. The plan comes as a reply with formatting, with
     the buttons "Approve" and "Keep planning".
  2. The owner taps "Approve", and Claude does the work in the mode that the session had before
     Plan. Or the owner taps "Keep planning", or writes what to change, and Claude plans again.
- A stop:
  1. While Claude works, the owner taps "Stop" on the progress message or sends `/stop`.
  2. The turn ends at once. The topic says that the turn stopped. The session stays open for the
     next message.
- The mode, the model and the effort:
  1. The owner sends `/mode`, `/model` or `/effort` in the topic.
  2. The bot answers with the current value, a short line for each choice and one button for each
     choice.
  3. The owner taps a choice. The same message changes to the new value, and the session uses it
     from now on.

## Acceptance criteria

Questions:

1. When Claude asks a question with options, a new message comes to the topic. It shows "Claude
   asks", the header and the text of the first question, each option with its description, and
   one button for each option. When the request has more than one question, it also shows the
   number of the question, such as "1 of 2".
2. The question message comes before changes of progress messages, as a permission request does.
3. A tap on an option of a question with one choice is the answer to that question.
4. For a question with more than one choice, a tap on an option marks it with a check or removes
   the check, and a "Done" button sends the marked options. A tap on "Done" with no marked option
   shows a short notice and sends nothing.
5. After each answer, the same message changes: each answered question shows as one line with its
   header and its answer, and the next question shows with its buttons.
6. When each question of the request has an answer, Claude gets all answers, and the message shows
   the questions with their answers and no buttons.
7. While a question waits, the next text message of the owner in the topic is the answer to the
   current question. For a question with more than one choice, the text replaces the marked
   options. Claude gets the text as the answer.
8. A tap on a button of a question that is no longer open shows a short notice and changes nothing.

The plan:

9. When Claude asks to approve a plan, the plan comes as a new message with formatting, as a final
   answer: a long plan comes in parts, and the phone alerts. The last part has the buttons
   "Approve" and "Keep planning".
10. A tap on "Approve" lets Claude do the work. The session goes back to the mode that it had
    before Plan, and the plan message shows "Approved" and that mode, with no buttons.
11. A tap on "Keep planning" tells Claude that the owner wants to change the plan. The plan message
    shows "Not approved. Write what to change.", with no buttons.
12. While a plan waits, a text message of the owner in the topic goes to Claude as the change to
    make to the plan, and the plan message shows that it was not approved.

Stop:

13. While a turn works, the progress message has a "Stop" button. The button goes away when the
    progress message changes to "Done" or "Stopped".
14. `/stop` in a session topic, or a tap on "Stop", ends the running turn at once. The progress
    message changes to "Stopped", and the topic says "Stopped." with no error text.
15. A stop drops the messages that the owner sent while Claude worked and that wait for the end of
    the turn. The topic says how many were not sent, such as "1 waiting message was not sent.".
16. A stop while a question, a plan or a permission request waits ends that request: its message
    shows that it was not answered because the turn stopped, with no buttons.
17. After a stop, the session stays open, and the next message of the owner starts a normal turn.
18. `/stop` when no turn runs says that nothing runs. A tap on "Stop" of a turn that already ended
    shows a short notice.

The mode:

19. `/mode` in a session topic answers with the current mode, one line for each of the modes
    Default, Accept edits, Plan and Auto, and one button for each of them. The button of the current
    mode has a check.
20. A tap on a mode changes the mode of the session at once, also while a turn runs, and the same
    message changes to the new mode, with no buttons.
21. `/mode` with the name of one of the four modes changes the mode with no buttons. An unknown
    name gets the answer of `/mode`.
22. When the session cannot take the mode, the message says so and the mode stays.

The model:

23. `/model` in a session topic answers with the current model, one line for each short model name
    that Claude Code reports (such as Default, Opus, Fable, Sonnet and Haiku) with its version and
    its description, and one button for each of them. The button of the current model has a check.
24. A tap on a model changes the model of the session from the next request of Claude, also while a
    turn runs, and the same message changes to the new model, with no buttons.
25. `/model` with the name of any model that Claude Code reports, short or full, changes the model.
    An unknown name gets the answer of `/model`.

The effort:

26. `/effort` in a session topic answers with the current effort and one button for each effort
    level of the current model. The button of the current level has a check.
27. A tap on a level changes the effort of the session from the next request of Claude, and the
    same message changes to the new effort, with no buttons.
28. `/effort` with the name of a level of the current model changes the effort. An unknown level
    gets the answer of `/effort`.
29. When the current model has no effort setting, `/effort` says so.

Commands:

30. The command menu of each project group has `/stop`, `/mode`, `/model` and `/effort` next to
    `/close`.
31. `/stop`, `/mode`, `/model` and `/effort` in the Main chat, in the General topic or in the group
    "tgc" answer that they work only in a session topic.
32. A change of the mode, the model or the effort lasts for the session only. A new session starts
    with the defaults of the owner.
33. A tap on a button of `/mode`, `/model` or `/effort` in the topic of a session that no longer
    runs shows a short notice and changes nothing.

The message limit of a group:

34. A question, a plan, the answer to a stop and the changes of a question message after a tap
    never wait for a change of a progress message. Why: Claude waits for the answer, and the owner
    waits for the result of the tap.

Earlier features stay:

35. Each behavior of features 1 and 2 that this spec does not change stays as it is.

## Scope

- In: questions with options and an own answer, the plan approval, the stop of a turn with the
  command and the button, the drop of waiting messages at a stop, `/mode` with four modes,
  `/model` with the short names and any typed name, `/effort` with the levels of the model.
- Out:
  - The modes Don't ask and Bypass permissions. Why: Don't ask makes work fail with no question,
    and Claude Code refuses Bypass permissions in a running session (decision board).
  - A default mode, model or effort for new sessions.
  - The extra choices of a permission request, such as "always allow".
  - Fast mode and the output style.
  - A list of the sessions and their state (feature 4).
  - Sessions that the owner starts at the desk (features 7 to 9).

## Edge cases and errors

- The session ends while a question, a plan or a picker waits: the question and the plan show
  that they were not answered because the session ended, as a permission request does (feature
  1); a later tap shows a short notice.
- The owner sends `/mode`, `/model` or `/effort` twice: each message works; a tap on the older
  one also works.
- A question with long text: the message shows the text with no loss up to the limit of one
  Telegram message; a longer description is cut.
- A sub-agent asks a question: it shows in the topic of its session as any question does.
- `/stop` while Claude starts its first tool: the turn ends, and the progress message, if one
  shows, changes to "Stopped".
- A model change to a model that does not have the current effort: Claude Code chooses the effort.
- Claude Code refuses a change of the model or the effort: the message says so and the value stays.

## Security and privacy

- Only the owner can answer, stop and change a session (feature 1). A tap or a command of another
  person has no effect.
- A question, its answers and the plan go only to the topic of the session, in the private group of
  the owner, as the replies of feature 1 do.
- The plan shows with formatting from the text of Claude; tgc shows tags in it as text, so that a
  plan cannot add a link or a format that Claude did not write (feature 2).
- The Plan, Default and Accept edits modes make Claude ask more often; Auto lets Claude decide by
  itself, as the default of the owner can do already. tgc offers no mode that skips the checks.

## Assumptions

- The header line of a question message is "Claude asks", with "1 of 2" only when the request has
  more than one question.
- The first message of a session topic also shows the mode and the model of the session.
- After a stop, Claude keeps the work that it did before the stop, as at the desk.
- `/mode`, `/model` and `/effort` accept the name with any letter case.
- The answer of a question with more than one choice is the list of the marked labels.

## Platforms

macOS for tgc. Telegram on any device for the owner; the manual check uses Telegram for Android.

## Design

Decision board: https://claude.ai/artifact/98E4ijtYQwSn6a2UBpBKdh. No design artifact: the feature
has no screen of its own, only messages and buttons in Telegram.

- Question, first: "Claude asks · 1 of 2", the header and the question, the options with their
  descriptions, one button for each option.
- Question, more than one choice: options with a check after a tap, and a "Done" button.
- Question, answered: "Claude asked" with each header and its answer, no buttons.
- Question, not answered: the questions with "Not answered: the turn stopped." or "Not answered:
  the session ended.".
- Plan: "Plan for approval" and the plan with formatting, "Approve" and "Keep planning"; after the
  tap "Approved. Mode: Auto." or "Not approved. Write what to change.".
- Progress, working: the progress message of feature 2 with a "Stop" button.
- Stop: the progress message "Stopped", then "Stopped." and the count of the waiting messages
  that were not sent.
- `/mode`: "Mode: Auto", a line for each mode, buttons in two rows with a check on the current
  mode; after the tap "Mode: Plan.".
- `/model`: "Model: Opus 5.5", a line for each short name with its version and description, the
  buttons; after the tap "Model: Sonnet 5.5.".
- `/effort`: "Effort: high", one button for each level; after the tap "Effort: max.".
