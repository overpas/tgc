# Prompt a desk session from the phone

## Goal

After [feature 7](../desk-sessions/business-spec.md), Telegram mirrors each live desk session, but
a message in its topic gets only the answer that the session runs at the desk. After this feature,
a message in the topic of a live desk session runs in that session, in the terminal or in the
desktop app, as if the owner typed it at the desk. The topic then shows the work and the answer of
that turn as for a prompt typed at the desk.

## Users and flows

The owner is the only user, as in [feature 1](../session-topic/business-spec.md).

- Turn it on:
  1. The owner runs `tgc setup` one time after the update. Setup installs the tgc add-on into
     Claude Code next to the hooks of feature 7.
  2. Setup says that the sessions that are open now take messages from Telegram after
     `/reload-plugins` at the desk or a new start of the session.
- A message to an idle session:
  1. The owner writes a message in the topic of a desk session.
  2. The session at the desk starts a turn with the text of the message, as a prompt of the owner.
  3. The topic shows the progress message and then the final answer of that turn, as in
     feature 7. The message of the owner is the prompt of the turn; tgc does not post it again.
- A message while Claude works:
  1. The owner writes a message while Claude works on a turn of the session.
  2. The bot replies to it with a silent note: "Waits: Claude finishes the current turn first."
  3. When the turn ends, the message runs as the next turn. More messages run one after another,
     in the order that the owner sent them.
- A session that cannot take messages:
  1. The owner writes in the topic of a session that started before the setup of this feature.
  2. The bot answers: "This session cannot take messages from Telegram yet. At the desk, type
     /reload-plugins or start the session again." The message goes nowhere.

## Acceptance criteria

Turn it on:

1. `tgc setup` installs the tgc add-on into Claude Code for the owner, also on a Mac where tgc was
   set up before. A second setup installs no second copy.
2. At its end, setup says: "Sessions that are open now take messages from Telegram after
   /reload-plugins at the desk or a new start of the session."
3. `tgc uninstall` removes the add-on, and nothing of it stays in the Claude Code settings.
4. tgc changes the Claude Code settings and its list of plugins only in `tgc setup` and
   `tgc uninstall`, as in feature 7.

A message to a desk session:

5. A text message of the owner in the topic of a live desk session runs in that session as a prompt
   of the owner, in the terminal and in the desktop app. Why: the roadmap intent of feature 8.
6. When the session is idle, the turn starts within a few seconds of the message.
7. The topic shows the progress message and the final answer of that turn, below the message of
   the owner, as for a prompt typed at the desk (feature 7, criteria 16 and 17).
8. tgc does not post the text of the message again as a prompt of the owner's account or of the
   bot. Why: the message of the owner already is the prompt in the topic.
9. A prompt that the owner types at the desk shows in the topic as before (feature 7, criterion
   14), also when it has the same text as an earlier message from the phone.

A message while Claude works:

10. A message that arrives while Claude works on a turn of the session waits and runs as the next
    turn when that turn ends. Why: each turn keeps one prompt, one progress message and one answer
    (owner decision on the board, busy).
11. The bot replies to such a message with the silent note "Waits: Claude finishes the current turn
    first." A message to an idle session gets no note. Why: owner decision on the board,
    waiting-note.
12. Many messages run one after another, in the order that the owner sent them, each as its own
    turn.
13. A message that arrives while Claude waits at the desk for a permission or an answer waits in
    the same way, with the same note.

Messages that do not run:

14. In the topic of a desk session that runs without the tgc add-on, a message gets the answer
    "This session cannot take messages from Telegram yet. At the desk, type /reload-plugins or
    start the session again." and goes nowhere. Why: Claude Code loads the add-on only into a
    session that starts after the install or reloads its plugins (measured 2026-12-09; owner
    decision on the board, cannot-take).
15. A text that starts with `/`, and the commands `/stop`, `/mode`, `/model`, `/effort` and `/close`
    in a desk topic, get the answer "This command works only at the desk for this session." and
    go nowhere. `/list` and `/new` work as before. Why: owner decision on the board, commands.
16. A message with no text, such as a photo or a sticker, gets the answer "Only text reaches the
    session.", as in a topic of a session that tgc starts.
17. In the topic of a desk session that ended, a message gets the answer "This session ended at
    the desk." and goes nowhere.
18. When the session cannot take the message for another reason, for example because it ended
    a moment before, the bot answers "The message did not reach the session." tgc never sends the
    message to another session.

Earlier features stay:

19. Each behavior of features 1 to 7 that this spec does not change stays as it is. The answer
    "This session runs at the desk. Type there. Prompts from Telegram come in a later version."
    is gone.

## Scope

- In: the tgc add-on and its install and removal, text messages from the phone to live desk
  sessions in the terminal and in the desktop app, the waiting note, the answers for the messages
  that do not run.
- Out:
  - A stop of a running desk turn from the phone, and the other session commands for desk
    sessions (owner decision on the board, commands).
  - Claude Code commands such as `/compact` from the phone.
  - Files and images (feature 10).
  - Permission buttons for desk sessions (feature 9).
  - A message that starts an ended desk session again (feature 6).

## Edge cases and errors

- tgc does not run when the owner writes: the message does not reach the session; what tgc does
  with it at its next start stays as in features 1 to 7.
- tgc restarts while the add-on of a session waits for messages: the add-on connects again
  without a step of the owner, and the session takes messages again.
- The owner types at the desk while a message from the phone waits: both run, each as its own
  turn, in the order in which they reached the session.
- The owner sends a message to a session whose topic the owner deleted: no topic, no message.
- A message longer than one prompt can be: Telegram limits a message to 4096 characters, so each
  message fits in one prompt.
- The desk shows a mark above a prompt that came from the phone: in the terminal, the line
  "Prompt from the tgc plugin". This mark comes from Claude Code.

## Security and privacy

- A message from Telegram runs with the full rights of the owner in the desk session, in the
  permission mode of that session. Only the messages of the owner reach a session, as in feature 1.
- Only programs of the owner on this Mac can take messages from tgc: the add-on and tgc talk
  through a socket that only the owner can open, as the hooks of feature 7 do.
- The add-on only takes the messages for its own session and submits them. It sends no content of
  the session to tgc; the content still goes through the hooks of feature 7.
- The account of the owner posts nothing for a message from the phone.

## Assumptions

- The desktop app shows a prompt from the add-on as a prompt of the owner (spike b saw no mark of
  the add-on there).
- A desk session that tgc found when it started and that has no add-on is a session that started
  before the install; its answer is criterion 14.
- The add-on is a Claude Code plugin named "tgc", so the desk shows "Prompt from the tgc plugin".

## Platforms

macOS for tgc, with Claude Code in the terminal and in the Claude desktop app. Telegram on any
device for the owner; the manual check uses Telegram for Android.

## Design

Decision board: https://claude.ai/artifact/ECL9GkpSpdbKVQVH1KiRfm. No design artifact: the feature
has no screen of its own, only messages in Telegram.

- Message to an idle session: the owner's message, then the progress message and the answer of
  the turn.
- Message while Claude works: the owner's message, a silent reply "Waits: Claude finishes the
  current turn first.", then, after the current turn, the progress message and the answer of the
  new turn.
- Session with no add-on: "This session cannot take messages from Telegram yet. At the desk, type
  /reload-plugins or start the session again."
- Command in a desk topic: "This command works only at the desk for this session."
- Ended desk session: "This session ended at the desk."
- Setup: "Sessions that are open now take messages from Telegram after /reload-plugins at the
  desk or a new start of the session."
