# Open a session at the desk from Telegram

## Goal

To move a session from Telegram to the computer, the owner must copy a command or a session id from
the phone, or find the session in a list at the desk. After this feature, one action in Telegram
opens the session in a window on the computer, with all its conversation, and the topic follows it.

## Users and flows

The owner is the only user, as in [feature 1](../session-topic/business-spec.md).

- From a running session:
  1. The owner sends `/desk` in the topic of a session that tgc runs.
  2. tgc stops its own work on the session. A window with the session opens on the computer.
  3. The topic stays open and follows the session as a desk session, as in
     [session handoff](../session-handoff/business-spec.md).
- From an ended session:
  1. The owner sends `/close`. The end note has the button "Open at desk".
  2. The owner taps the button, then or later. A window with the session opens on the computer.
  3. The topic opens again and follows the session as a desk session.
- To choose the window: the owner sets `open-at-desk` once, in the Main chat with `/settings` or on
  the computer with `tgc settings`.

## Acceptance criteria

The command `/desk`:

1. In the topic of a session that tgc runs and that does no work, `/desk` ends the process of tgc
   first, and then opens a window that continues the same conversation, in the folder that the
   session runs in, a worktree included. The topic says "Opening this session at the desk." and
   stays open.
2. When the session shows at the desk, the same topic follows it as a desk session, keeps its name,
   and `/list` shows it with the desk mark.
3. While Claude works on a turn, `/desk` gets "This session opens at the desk when the turn ends."
   The window opens after the answer of that turn and of each message that waits. A second `/desk`
   in that time gets the same text and opens no second window.
4. `/stop` in that time stops the turn as before, and the window then opens.
5. `/close` in that time ends the session as before, and no window opens. When tgc stops in that
   time, the session pauses as before, and no window opens at the next start.
6. In the topic of a paused session, `/desk` opens the window as in criterion 1.
7. In the topic of an ended session, `/desk` opens the window, also for a session that ended by
   itself or at the desk. The topic opens again when the session shows at the desk.
8. In the topic of a session that is open at the desk, `/desk` gets "This session is already open at
   the desk." and opens no window.
9. In a session that got no message yet, `/desk` gets "This session has no conversation yet. Write a
   message here first." and the session stays as it is.
10. In the Main chat and in a General topic, `/desk` gets "/desk works only in a session topic." The
    command menu of the project groups shows `/desk` with "Open this session at the desk".

The button:

11. The end note after `/close` keeps its text, with the command, and has one button "Open at desk".
    No other message has this button. A session with no conversation gets no button.
12. A tap does the same as `/desk` in that topic. After the window opened, the button is gone. A tap
    on the button of a session that is not ended any more opens no window.

The setting:

13. The setting `open-at-desk` takes `terminal` or `desktop-app`, and `terminal` is the default.
    `/settings` and `tgc settings` show it and change it as the other settings.
14. With `terminal` on macOS, the session opens in the app that macOS uses for command files, which
    is Terminal unless the owner changed it. On Linux it opens in the default terminal of the
    desktop.
15. With `desktop-app`, the session opens in the Claude desktop app.

When it does not work:

16. When the window cannot open for a session that tgc ran or that was paused, the session is paused
    and its topic stays open with "Cannot open the session at the desk: <reason>. To continue there:
    <command>. Or write here to continue it from Telegram."
17. When the window cannot open for an ended session, the topic gets the same text, the session stays
    ended with its day of deletion, and the button of its end note stays.
18. When the folder of the session no longer exists, or tgc does not know its conversation, the topic
    says so, no window opens, and the session keeps its state.

Never two at once:

19. From the moment the window opens until the session shows at the desk, but for one minute at most,
    a message, a file, `/desk` or a tap for that session gets "This session is opening at the desk.
    Try again in a moment." It starts nothing. Why: two programs must never write the same
    conversation.
20. When the session did not show at the desk in that minute, a message in the topic continues it
    from Telegram, as for a paused or an ended session.

Earlier features stay:

21. Each behavior of the earlier features that this spec does not change stays as it is.

## Scope

- In: `/desk`, the button on the end note after `/close`, the setting, macOS and Linux, and the
  README text for them.
- Out:
  - A button on other messages.
  - A setting for each terminal app.
  - A move of the window to the front of another app, or a window on another computer.
  - The start of a new session at the desk from the phone.

## Edge cases and errors

- The window opens, but the session fails in it, for example because the owner must sign in to Claude
  Code: tgc cannot see this. Criterion 20 applies.
- The owner closes the window before the session shows: criterion 20 applies.
- A permission request, a question or a plan waits when the owner sends `/desk`: the turn did not
  end, so the owner answers it first, in the topic.
- The screen of the computer is locked: the window waits behind the lock.
- On Linux, no default terminal is found, or the desktop is not reachable: criterion 16 or 17 applies
  and the reason names it.
- The Claude desktop app is missing, or Claude Code is too old to open it: criterion 16 or 17 applies
  with the reason that Claude Code gives.
- The owner changes the setting while a `/desk` waits for the end of a turn: the new value counts.
- An end note from before this feature has no button. `/desk` works in its topic.

## Security and privacy

- Only the owner can open a session at the desk, by the command and by the button (feature 1).
- Telegram gives only the choice of the session. The folder and the id come from the records of tgc,
  so no text from Telegram becomes a command on the computer.
- What tgc writes to open the window holds the folder and the id of the session and no secret, and
  only the owner can read it. It does not stay after the window opened.
- The session at the desk uses the permission settings of the owner at the desk, not those of the
  topic.

## Assumptions

- The background run of tgc on macOS can open a window as a program in the login session can. The
  tests of 2026-12-26 opened both kinds of window from another program in that session. Only a
  manual check with an installed tgc tests it.
- The window on a real Linux desktop is not tested. Only stand-ins test it before the release.
- iTerm2, Ghostty and other terminal apps open command files as Terminal does.

## Platforms

macOS and Linux desktops for tgc, as in [Linux support](../linux-support/business-spec.md).
Telegram on any device for the owner.

## Design

Decision board: https://claude.ai/artifact/JzdSnCAveGT59KwWEkPcVJ. No design artifact: the feature
has no screen of its own, only messages in Telegram.

- End note after `/close`: the text of session handoff, with the button "Open at desk" below it.
- `/desk` when nothing runs: "Opening this session at the desk."
- `/desk` during a turn: "This session opens at the desk when the turn ends."
- The window cannot open: "Cannot open the session at the desk: <reason>. To continue there:
  `cd '/Users/you/project' && claude --resume <id>`. Or write here to continue it from Telegram."
