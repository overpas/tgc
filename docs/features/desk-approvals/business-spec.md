# Approve for a desk session from the phone

## Goal

After [feature 7](../desk-sessions/business-spec.md) and
[feature 8](../desk-prompts/business-spec.md), Telegram mirrors each live desk session and takes
prompts for it, but when Claude asks for a permission, the topic says only "Waits for you at the
desk". The owner must go to the Mac. After this feature, a permission request of a desk session
shows in its topic with the buttons "Allow" and "Refuse", as for a session that tgc starts. The
dialog at the desk stays, and the first answer wins, from the phone or from the desk.

## Users and flows

The owner is the only user, as in [feature 1](../session-topic/business-spec.md).

- Turn it on:
  1. The owner runs `tgc setup` one time after the update. Setup changes the hooks of tgc in the
     Claude Code settings.
  2. The sessions that are open then show the buttons from their next request, with no new start.
- An answer from the phone:
  1. Claude, in a desk session, asks to do an action. The desk shows its dialog.
  2. The topic of the session shows the request with the buttons "Allow" and "Refuse", and the
     phone rings.
  3. The owner taps one. The dialog at the desk closes, and Claude continues with the action or
     without it. The message shows "Allowed." or "Refused." and has no buttons.
- An answer at the desk:
  1. The owner answers the dialog at the desk while the buttons show in the topic.
  2. The message in the topic shows "Answered at the desk." and has no buttons.

## Acceptance criteria

Turn it on:

1. `tgc setup` changes the hooks of tgc in the Claude Code settings so that a permission request
   of a desk session can wait for an answer from tgc, also on a Mac where tgc was set up before.
   The hooks of other tools stay, and a second setup adds no second copy (feature 7, criterion 1).
2. A desk session that is open when setup ends shows the buttons from its next permission request,
   with no new start, and setup says nothing about a new start for them. Why: Claude Code reads
   changed hooks of its settings in a running session (manual check, 2026-12-10).
3. When tgc starts and the settings have the hooks of feature 7 but not the hooks of this feature,
   it says "Desk approvals are off. Run tgc setup to turn them on." `tgc status` says the same.
   Desk sessions then show as in features 7 and 8, with "Waits for you at the desk" and no
   buttons.
4. `tgc uninstall` removes the hooks of this feature with the other hooks of tgc.

The request:

5. A permission request of a live desk session, in the terminal or in the desktop app, shows in
   the topic of the session as a new message with the name of the tool, what Claude wants to do,
   and the buttons "Allow" and "Refuse", in the layout of feature 1 (criterion 22). Why: the
   roadmap intent of feature 9.
6. The message rings the phone, and it never waits for a change of a progress message or for
   another message of its group. Why: the owner must see a request at once, and one group allows
   about 20 messages and changes in a minute (spike e).
7. The dialog at the desk shows at the same time and stays usable.
8. While a request with buttons waits, the progress message of the turn shows "Waits for you", and
   `/list` shows the state "Waits for you" for the session.
9. Two requests that wait at the same time show as two messages, each with its own buttons.

The answer:

10. A tap on "Allow" lets Claude do the action at the desk, and the dialog at the desk closes. The
    message shows "Allowed." and loses its buttons.
11. A tap on "Refuse" stops the action, and the dialog at the desk closes. Claude gets the reason
    "The owner refused this." and continues. The message shows "Refused." and loses its buttons.
12. When the owner answers at the desk first, the message shows "Answered at the desk." and loses
    its buttons. In the terminal this happens at once. In the desktop app it happens when the
    action finished after an approval, and at the latest when Claude continues or the turn ends.
    Why: the desktop app does not tell a hook that the desk answered (measured 2026-12-10).
13. The first answer wins. A tap that comes after the answer of the desk never changes what
    happens at the desk. A tap on a message that lost its buttons gets the notice "This request is
    no longer open."
14. After an answer from the phone or from the desk, the progress message shows "Working" again.
15. A request waits for the phone for 24 hours. Then the message shows "Not answered here in time.
    Answer at the desk." and loses its buttons, and the dialog at the desk stays open. Why: Claude
    Code gives each hook a time limit, and a request of a session that tgc starts has none
    (feature 1, criterion 22).

Requests that get no buttons:

16. A desk session that started before the setup of this feature shows "Waits for you at the desk"
    with no buttons, as in feature 7, until it starts again.
17. A question of Claude with options and a plan that waits for approval in a desk session show
    "Waits for you at the desk" with no buttons, as in feature 7.
18. A permission request of a session that tgc started shows one message with buttons, as in
    feature 1, and no second message.

The end of a request without an answer:

19. When the session ends while a request waits, the message shows "Not answered: the session
    ended." and loses its buttons.
20. When tgc stops while a request waits, the message shows "Not answered: tgc stopped." and loses
    its buttons, and the dialog at the desk stays open and usable.

While tgc does not run:

21. A desk session works as before: the dialog at the desk shows with no delay that the owner can
    see and no error message (feature 7, criterion 26).

Earlier features stay:

22. Each behavior of features 1 to 8 that this spec does not change stays as it is. A message from
    the phone that arrives while a request waits still waits with its note (feature 8, criterion
    13).

## Scope

- In: permission requests of live desk sessions in the terminal and in the desktop app, the
  buttons "Allow" and "Refuse", the answer from the phone, the removal of the buttons after an
  answer at the desk, the change of the hooks in setup and uninstall.
- Out:
  - The other choices of the dialog at the desk, such as "always allow" for a tool or a folder.
  - Questions with options and plans of a desk session from the phone.
  - A stop of a running desk turn from the phone, and the other session commands (feature 8,
    out).
  - Buttons for a desk session that started before the setup of this feature.
  - Requests of background agents and of one-shot runs.

## Edge cases and errors

- The owner taps a button in the moment after an answer at the desk, before tgc learns of that
  answer: the message shows "Allowed." or "Refused.", and the tap changes nothing at the desk.
  This can happen in the desktop app after a refusal at the desk.
- The owner stops the turn at the desk while a request waits: the message shows "Answered at the
  desk."
- tgc cannot send the request message because Telegram makes the group wait: the dialog at the
  desk works, and the message comes after the wait when the request is still open.
- The owner deletes the topic while a request waits: the request stays at the desk, and no message
  shows.
- tgc ends with an error while a request waits: the dialog at the desk stays usable. The buttons
  of the old message do nothing, and a tap on one gets "This request is no longer open."
- A request comes from a session that has no topic, for example a session with no conversation
  yet: only the desk shows it.

## Security and privacy

- A tap on "Allow" lets Claude do the action on the Mac with the rights of the owner. Only a tap
  of the owner on the buttons of that request gives an answer; tgc never answers a request by
  itself. Only the owner gets buttons that work, as in feature 1.
- The request message shows the tool and its command, file or address in Telegram. Bot chats are
  not end-to-end encrypted. The steps of feature 7 show the same data already.
- Only programs of the owner on this Mac can ask tgc for an answer or give one to Claude Code.
- This feature changes one rule of feature 7: a hook of tgc can now change the work of Claude
  Code, but only with the answer that the owner tapped. With no tap, and when tgc does not run, a
  hook changes nothing.

## Assumptions

- Claude Code reads its hooks when a session starts, so a session that was open before the setup
  keeps the old hooks until it starts again.
- The desktop app runs the permission hook of the user settings as the terminal does. The build
  cannot test it; the manual check does.
- An approval at the dialog of the terminal ends the waiting hook as a cancel at that dialog does
  (measured for the cancel only).
- 24 hours is long enough for a request to wait for the phone.

## Platforms

macOS for tgc, with Claude Code in the terminal and in the Claude desktop app. Telegram on any
device for the owner; the manual check uses Telegram for Android.

## Design

Decision board: https://claude.ai/artifact/JsF5Njqq2tzG6P2aS6q2jB. No design artifact: the feature
has no screen of its own, only messages in Telegram.

- Request: "The session asks to use Bash:" and the command, with the buttons "Allow" and "Refuse".
- Answered from the phone: the same message with "Allowed." or "Refused." below it, no buttons.
- Answered at the desk: the same message with "Answered at the desk." below it, no buttons.
- Not answered in 24 hours: "Not answered here in time. Answer at the desk." below it, no buttons.
- Session ended: "Not answered: the session ended." below it. tgc stopped: "Not answered: tgc
  stopped." below it.
- Progress message while a request waits: "Waits for you". After the answer: "Working".
- Tap on a closed request: the notice "This request is no longer open."
- Start and status without the new hooks: "Desk approvals are off. Run tgc setup to turn them on."
