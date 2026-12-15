# Hand a session to the desk and back

## Goal

The owner can move a session from Telegram to the desk with `/close` and the desk command of its
end note, but the way back is missing: a message in the topic of an ended session only gets the
answer that the session ended. After this feature, a message in the topic of an ended session
starts that session again with all its conversation, for a session that tgc started and for a
session from the terminal or the desktop app. A session thus moves between the phone and the desk
in both directions, and it stays in one topic.

## Users and flows

The owner is the only user, as in [feature 1](../session-topic/business-spec.md).

- From Telegram to the desk:
  1. The owner sends `/close` in the topic of a session that tgc runs. The session ends, the topic
     closes, and the end note shows the desk command and says that a message in the topic
     continues the session from Telegram.
  2. The owner runs the desk command. The same topic opens again and follows the session as a desk
     session, as in [feature 7](../desk-sessions/business-spec.md).
- From an ended session back to Telegram:
  1. The owner writes a message in the closed topic of an ended session.
  2. The topic opens again. The session starts again under tgc with all its conversation, and
     Claude answers the message.
  3. The topic works as the topic of a session from `/new`: with permission buttons, questions,
     `/stop`, `/mode`, `/model`, `/effort` and `/close`.
- From a session that tgc runs to the desk, with no `/close`:
  1. The owner continues at the desk a session that tgc runs at that moment, in the terminal or in
     the desktop app.
  2. tgc stops its own process of that session. The topic says that the session continues at the
     desk and follows it as a desk session.

## Acceptance criteria

The end note:

1. The end note of a session that tgc ran keeps the day of deletion and the desk command, and ends
   with: "Or write here to continue it from Telegram."
2. The end note of a desk session keeps the day of deletion and ends with: "Write here to continue
   it from Telegram."

A message in the topic of an ended session:

3. A text message of the owner in the topic of an ended session starts that session again: Claude
   gets the message as a prompt, with all the earlier conversation of the session, and the topic
   shows the progress message and the final answer. Why: the roadmap intent of feature 6.
4. Criterion 3 applies to a session that tgc started, to a terminal session and to a desktop app
   session. Why: the owner chose all ended sessions on the decision board.
5. The topic opens again and keeps its name. The session is no longer "Ended" in `/list`, and tgc
   does not delete its topic while the session is not ended.
6. The session then runs under tgc as a session from `/new` does: each behavior of a session topic
   of features 1 to 4 applies. `/list` shows it with no desk mark.
7. A topic of a desk session that starts again this way gets one line before the progress message:
   "The session continues here, and your message went to it. To use it at the desk again, open it
   there." The [progress at once](../progress-at-once/business-spec.md) feature sets this text.
8. When the session ends again, by `/close` or by itself, its topic closes with the end note of
   criterion 1 and a new day of deletion.
9. When tgc stops while the session runs, the session pauses and continues at the next message, as
   in [feature 4](../many-sessions/business-spec.md).

What does not start a session:

10. A message with no text in the topic of an ended session gets "Only text reaches the session.",
    and the session stays ended.
11. `/stop`, `/mode`, `/model`, `/effort` and `/close` in the topic of an ended session get "This
    session ended. Write a message here to continue it.", and the session stays ended. `/new` and
    `/list` work there as in each topic.
12. When the session is open at the desk at that moment, the topic says that the session is open
    at the desk and must be closed there first, and tgc does not start it. Why: two programs must
    never write the same conversation.
13. When the folder of the session no longer exists, the topic says so, and the session stays
    ended.
14. When Claude Code cannot continue the session, the topic says why, the session stays ended and
    its topic stays closed, with the day of deletion that it had.
15. When tgc does not know the id that Claude Code needs to continue a desk session, the topic
    says: "This session cannot continue from Telegram. Open it at the desk." The session stays
    ended.

A session that tgc runs continues at the desk:

16. When a desk session appears that continues a session that tgc runs at that moment, tgc stops
    its own process of that session. A running turn of tgc ends as Stopped. A permission request,
    a question or a plan that waits shows "Not answered: the session continues at the desk." with
    no buttons.
17. The topic then gets "This session continues at the desk." and follows the desk session, as in
    features 7 to 9. `/list` shows it with the desk mark. The topic stays open and keeps its name.

Earlier features stay:

18. A paused session continues at the next message, as in feature 4. A message in the topic of a
    live desk session runs in that session, as in
    [feature 8](../desk-prompts/business-spec.md).
19. Each behavior of features 1 to 5 and 7 to 9 that this spec does not change stays as it is.

## Scope

- In: the new start of an ended session from its topic, for sessions of tgc and for desk sessions;
  the new sentences of the end notes; the stop of the process of tgc when the same session
  continues at the desk.
- Out:
  - A command `/handoff`. The owner chose `/close` as the move to the desk on the decision board.
  - A way to start, from the phone, a session in a terminal window or in the window of the desktop
    app.
  - A new start of a session whose topic tgc deleted, or that tgc has no record of.
  - Files and images in the message that starts a session (feature 10).

## Edge cases and errors

- The owner writes two messages quickly in the topic of an ended session: the first one starts the
  session, and the second one waits for the end of the first turn, as in a session topic.
- The first message is a command that Claude Code does not know, such as `/foo`: it starts the
  session, as free text does in a session topic.
- The owner deleted the topic of an ended session by hand: tgc has no topic to get a message from,
  and forgets the session as in feature 4.
- A desktop app session got a new conversation in the app before its end (the clear command of
  Claude Code): the message continues the latest conversation of that session.
- A desktop app session that the phone started again: the window of the app shows the new messages
  only after the owner opens that session in the app again. That opening is the flow "with no
  `/close`" above.
- The desk session ended a short time ago and its process still ends: criterion 12 applies, and
  the next message a few seconds later starts the session.
- The session ends by itself a moment after its new start, for example because Claude Code no
  longer has its conversation: the topic closes again with the end note, as for each session that
  ends by itself.
- The owner continues at the desk a paused or an ended session of tgc: the topic follows the desk
  session, as in feature 7.

## Security and privacy

- Only the owner can start a session again (feature 1).
- tgc never starts a session that is open at the desk, and stops its own process when the same
  session continues at the desk, so that two programs do not write the same conversation.
- tgc stops only a process that it started itself, never a process of the desk, because the owner
  works in a desk process (feature 4, security).
- The state file holds, for a desk session, one more id of Claude Code. It is no secret.
- A session that starts again takes the default permission mode of the owner, as a session from
  `/new` does.

## Assumptions

- A new start of a session uses the default mode, model and effort of the owner, as a continued
  session does in feature 4.
- Claude Code can continue the conversation of a desktop app session and of a terminal session
  from a process that tgc starts. Only the manual check tests it.
- The desktop app continues the same conversation when the owner opens there a session that the
  phone started again. Only the manual check tests it.
- Between the moment a desk session continues a session of tgc and the moment tgc stops its
  process, a few seconds can pass. A turn of tgc that runs in that time can write to the same
  conversation.

## Platforms

macOS for tgc. Telegram on any device for the owner; the manual check uses Telegram for Android.

## Design

Decision board: https://claude.ai/artifact/HPSR7wRNK4bvavNkP5uHEa. No design artifact: the
feature has no screen of its own, only messages in Telegram.

- End note of a session of tgc: "Session ended. This topic will be deleted on 24 Dec. To continue
  at the desk: `cd '/Users/you/project' && claude --resume <id>`. Or write here to continue it
  from Telegram."
- End note of a desk session: "The session ended at the desk. This topic will be deleted on
  24 Dec. Write here to continue it from Telegram."
- A message in a closed topic: the topic opens, then the progress message and the answer.
- A desk session that starts again: "The session continues here, and your message went to it. To
  use it at the desk again, open it there."
- A command in a closed topic: "This session ended. Write a message here to continue it."
- Open at the desk: "This session is open at the desk. Close it there first, then write here
  again."
- A session of tgc that continues at the desk: "This session continues at the desk."
