# Answer questions and plans of a desk session from the phone

## Goal

After [feature 9](../desk-approvals/business-spec.md), a permission request of a desk session
shows in its topic with buttons, but a question of Claude with options and a plan that waits for
approval show only "Waits for you at the desk". The owner must go to the Mac. After this feature,
they show with the same buttons as in a session that tgc starts
([feature 3](../questions-stop-mode-model/business-spec.md)). The dialog at the desk stays, and the
first answer wins, from the phone or from the desk. Source:
[overpas/tgc#26](https://github.com/overpas/tgc/issues/26).

## Users and flows

The owner is the only user, as in [feature 1](../session-topic/business-spec.md).

- A question from the phone:
  1. Claude, in a desk session, asks a question with options. The desk shows its dialog.
  2. The topic shows the "Claude asks" message with the buttons of feature 3, and the phone rings.
  3. The owner taps the options, or writes an own answer in the topic. When each question has an
     answer, the dialog at the desk closes and Claude continues.
- A plan from the phone:
  1. Claude, in a desk session in the Plan mode, finishes its plan. The desk shows its dialog.
  2. The topic shows the plan with the buttons "Approve" and "Keep planning".
  3. The owner taps "Approve": the dialog at the desk closes, and Claude does the work in the mode
     that the session had before Plan. Or the owner taps "Keep planning": Claude stops and waits
     for the change. Or the owner writes the change: Claude plans again with it.
- An answer at the desk:
  1. The owner answers the dialog at the desk while the buttons show in the topic.
  2. The message in the topic loses its buttons and shows what the desk answered.

## Acceptance criteria

The question:

1. A question with options of a live desk session, in the terminal or in the desktop app, shows in
   the topic of the session as the "Claude asks" message of feature 3 (criteria 1 and 2), and the
   phone rings.
2. The taps, the "Done" button, the own answer as a text message and the change of the message
   after each answer work as in feature 3 (criteria 3 to 8).
3. When each question has an answer from the phone, Claude gets all answers, the dialog at the desk
   closes, and the message shows the questions with their answers and no buttons.

The plan:

4. A plan of a live desk session that waits for approval shows in the topic as in feature 3
   (criterion 9), with the buttons "Approve" and "Keep planning", and the phone rings.
5. A tap on "Approve" lets Claude do the work, and the dialog at the desk closes. The session goes
   back to the mode that it had before Plan, and the plan message shows "Approved. Mode: <mode>."
   with no buttons. Why: the same result as in a session that tgc starts (decision board, round 1).
6. A tap on "Keep planning" closes the dialog at the desk, and Claude stops and waits for the next
   message. The plan message shows "Not approved. Write what to change." with no buttons. The next
   text message of the owner in the topic goes to the session as a normal prompt. Why: the same as
   in a session that tgc starts and as "Tell Claude what to change" at the desk (decision board,
   round 1).
7. While a plan waits, a text message of the owner in the topic goes to Claude as the change to the
   plan, the dialog at the desk closes, Claude plans again, and the plan message shows "Not
   approved." with no buttons.

Both:

8. The dialog at the desk shows at the same time as the message and stays usable.
9. While a question or a plan waits, the progress message of the turn, if the turn has [one
   step or more](../no-progress-without-steps/business-spec.md), shows "Waits for you", and
   `/list` shows the state "Waits for you" for the session. After the answer, the progress message
   shows "Working" again.
10. A text message of the owner that arrives while a question or a plan waits is the answer of
    criteria 2 and 7, and it does not wait for the end of the turn. This changes feature 8,
    criterion 13, for questions and plans only.

An answer at the desk:

11. When the owner answers a question at the desk first, the message loses its buttons and shows
    each question with the answer from the desk, then "Answered at the desk." Why: the owner sees
    on the phone what happened (decision board, round 1).
12. When the owner approves a plan at the desk first, the plan message loses its buttons and shows
    "Approved at the desk. Mode: <mode>.", with the mode that the session has after the approval.
13. When the owner refuses a plan at the desk first, the plan message loses its buttons and shows
    "Not approved at the desk."
14. When the owner closes a question at the desk with no answer, the message loses its buttons and
    shows "Closed at the desk with no answer."
15. In the terminal, the message of criteria 11 to 14 changes at once. In the desktop app, it
    changes at once after an answer or an approval, and after a refusal at the latest when Claude
    asks the next question or shows the next plan, the owner sends the next prompt, or the turn
    ends. Why: the desktop app does not tell tgc of a refusal at the desk (measured 2026-12-10 and
    2026-12-15), and a tool step of Claude can run while a question still waits (measured
    2026-12-16).
16. The first answer wins. A tap that comes after the answer of the desk never changes what happens
    at the desk. A tap on a message that lost its buttons gets the short notice of feature 3
    (criterion 8). Why: the issue asks for one answer from either side (overpas/tgc#26).

The end of a question or a plan without an answer:

17. A question or a plan waits for the phone for 24 hours. Then the message shows "Not answered
    here in time. Answer at the desk." and loses its buttons, and the dialog at the desk stays open.
18. When the session ends while a question or a plan waits, the message shows "Not answered: the
    session ended." and loses its buttons.
19. When tgc stops while a question or a plan waits, the message shows "Not answered: tgc
    stopped." and loses its buttons, and the dialog at the desk stays open and usable.

Turn it on:

20. A desk session that has the hooks of feature 9 shows the buttons for its next question or plan
    after the update of tgc, with no new `tgc setup` and no new start of the session. Why: the
    permission hook of feature 9 already gets questions and plans (measured 2026-12-15).
21. A desk session without the hooks of feature 9 shows "Waits for you at the desk" with no
    buttons, as before.

While tgc does not run:

22. A desk session works as before: the dialog at the desk shows with no delay that the owner can
    see and no error message (feature 7, criterion 26).

Earlier features stay:

23. A question and a plan of a session that tgc started show one message with buttons, as in
    feature 3, and no second message.
24. Each behavior of the earlier features that this spec does not change stays as it is.

## Scope

- In: questions with options and plans of live desk sessions in the terminal and in the desktop
  app, the buttons of feature 3, the typed answer and the typed change, the message after an answer
  at the desk, the end of a question or a plan without an answer.
- Out:
  - A second approve button for another mode, such as "Approve in Auto".
  - A stop of a running desk turn from the phone, and the commands `/mode`, `/model` and `/effort`
    for a desk session.
  - A change of `tgc setup` or of the hooks.
  - Questions and plans of background agents and of one-shot runs.

## Edge cases and errors

- The owner answers the first of two questions on the phone, then answers both at the desk: the
  answers of the desk count, and the message shows them with "Answered at the desk."
- The owner taps a button in the moment after an answer at the desk, before tgc learns of that
  answer: the message shows the answer of the phone, and the tap changes nothing at the desk. This
  can happen in the desktop app after a refusal of a plan at the desk.
- In the desktop app, the owner refuses a plan at the desk and Claude works on: until criterion 15
  closes the plan message, a text of the owner in the topic goes to that plan and does not reach
  Claude.
- The owner stops the turn at the desk while a question or a plan waits: the message shows "Closed
  at the desk with no answer." or "Not approved at the desk."
- Claude Code gives tgc no plan text: the plan message says that the plan shows at the desk, and
  the buttons work.
- tgc cannot send the message because Telegram makes the group wait: the dialog at the desk works,
  and the message comes after the wait when the question or the plan is still open.
- The owner deletes the topic while a question or a plan waits: it stays at the desk, and no
  message shows.
- A question or a plan comes from a session that has no topic: only the desk shows it.

## Security and privacy

- An answer reaches Claude only from a tap or a text message of the owner in the topic of that
  session. tgc never answers a question or a plan by itself. Why: decision 0014.
- "Approve" lets Claude change files on the Mac with the rights of the owner, in the mode that the
  session had before Plan. The approval never sets a mode that the owner did not choose.
- The topic shows the questions, the options and the plan. Bot chats are not end-to-end encrypted.
  The steps of feature 7 show the same text already.
- With no answer of the owner, and when tgc does not run, a hook changes nothing. Why: decision
  0010.

## Assumptions

- The Claude desktop app gives questions and plans to the permission hook as the terminal does. The
  build cannot test it; the manual check does.
- A refusal at the dialog of the terminal with a change text ends the wait as a refusal with no
  text does (measured for no text only).
- After the update, tgc runs the new version without a new setup, so the hooks of feature 9 reach
  the new code.

## Platforms

macOS for tgc, with Claude Code in the terminal and in the Claude desktop app. Telegram on any
device for the owner; the manual check uses Telegram for Android.

## Design

Decision board: https://claude.ai/artifact/QEQwJBrS9UP3vsHtkJhqxf. No design artifact: the feature
has no screen of its own, only messages in Telegram that feature 3 defines.

- Question: the "Claude asks" message of feature 3, with its buttons.
- Plan: the plan of feature 3, with "Approve" and "Keep planning" on its last part.
- Answered from the phone: as in feature 3.
- Question answered at the desk: each question with its answer, then "Answered at the desk."
- Question closed at the desk: "Closed at the desk with no answer."
- Plan at the desk: "Approved at the desk. Mode: <mode>." or "Not approved at the desk."
- Not answered in 24 hours, session ended, tgc stopped: the texts of feature 9.
