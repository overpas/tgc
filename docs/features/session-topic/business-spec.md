# A session topic in the group of its project

## Goal

The owner wants to work with Claude Code on the Mac from the phone. After one setup, the owner
starts a session in a project from Telegram, talks to it in its own topic in the group of that
project, answers its permission requests with buttons and closes it from the phone.

## Users and flows

The owner is the only user: the person whose Telegram account and Mac tgc uses.

- Setup, one time, in the terminal:
  1. The owner runs `tgc setup`. The terminal shows a QR code.
  2. The owner scans it in the Telegram app (Settings, Devices, Link Desktop Device) and types the
     two-step password in the terminal.
  3. With no more questions, tgc makes the bot and the Community "Claude Code", links the Main
     chat (the private chat of the bot) into the Community and writes the settings file of tgc.
     The service group that setup needs for the Community is in the
     [spec of its deletion](../delete-setup-group/business-spec.md).
  4. The terminal says that setup is complete, shows the link to the Main chat and tells the
     owner to start tgc.
- Daily use:
  1. The owner starts `tgc` in the terminal. The terminal says that tgc runs and shows the link to
     the Main chat.
  2. In the Main chat, the owner sends `/new`. The bot shows the recent projects as buttons.
  3. The owner taps a project. If the project has no group yet, a group with topics and with the
     name of the folder appears in the Community. A topic "New session" appears in the group, and
     the bot answers in the Main chat with a link to the topic.
  4. The owner writes in the topic. The message goes to a Claude Code session in that folder. The
     topic name changes to the first words of the first message. When Claude finishes the turn,
     its final text comes to the topic.
  5. When Claude asks to do an action, the topic shows the request with the buttons "Allow" and
     "Refuse". The owner taps one, and Claude continues.
  6. The owner sends `/close` in the topic. The session ends, the topic shows how to continue
     the session at the desk, and the topic closes.
  7. The owner stops tgc with Ctrl+C. Each open session ends in the same way as with `/close`.
- Sign-out: the owner runs `tgc signout` in the terminal. tgc ends its sign-in to the account,
  so the device goes from the list in the Telegram app, and deletes the stored sign-in and the
  bot token from the Mac.

## Acceptance criteria

Setup:

1. `tgc setup` shows a QR code in the terminal and shows a new one when the old one expires.
2. After the scan, setup asks for the two-step password in the terminal and does not show the
   typed text.
3. When the account has no two-step password, setup stops and tells the owner to turn it on in
   the Telegram app. Why: the architecture plan requires it, so that a stolen sign-in cannot make
   a new sign-in by itself.
4. Setup asks no other question. It ends with a bot that the owner owns, a Community "Claude
   Code" that holds the Main chat, and a settings file with the number of folders set to 10.
5. When Telegram asks tgc to wait between two creations, setup shows the wait and continues by
   itself.
6. A second setup uses the bot and the Community of the first setup and makes no new ones.

Start and stop:

7. `tgc` with no setup says that setup must run first and ends with an error code.
8. `tgc` after setup says that it runs and shows the link to the Main chat.
9. A second `tgc` while one runs says that tgc already runs and ends with an error code.
10. A settings file with a number of folders that is not a whole number from 1 to 100 stops the
    start with a message that names the setting.

The Main chat:

11. `/start` in the Main chat gives a short help text that names `/new`.
12. `/new` shows one button for each recent project, newest first, up to the number in the
    settings file. A project is the folder of a Claude Code session from the terminal or the
    desktop app; a session in a worktree counts as its repository. Folders that no longer exist
    and temporary folders of the system are not in the list.
13. With no recent project, `/new` says that the owner must first start a Claude Code session in
    a folder at the desk.
14. A tap on a project with no group makes a group with topics in the Community. Its name is the
    folder name, its description is the full path of the folder, and the bot is an admin of it.
15. A tap on a project that has a group makes no new group.
16. After the tap, a topic "New session" appears in the group of the project, and the bot
    answers in the Main chat with a link to that topic.

The session topic:

17. A text message in the topic goes to a Claude Code session that runs in the folder of the
    project, in the default permission mode of the owner.
18. After the first message, the topic name changes to the first 40 characters of that message.
19. At the end of each turn, the final text of Claude comes to the topic as plain text. A text
    longer than one Telegram message comes as more than one message, in order.
20. A message that the owner sends while Claude works runs after the current turn.
21. A turn that ends with an error shows the error in the topic.
22. A permission request shows in the topic with the name of the tool, what Claude wants to do,
    and the buttons "Allow" and "Refuse". The request waits with no time limit.
23. A tap on "Allow" lets Claude do the action; a tap on "Refuse" stops the action, and Claude
    gets the refusal. After the tap, the buttons go away and the message shows the answer.
24. `/close` in a session topic ends the session, posts the command that continues it at the
    desk (`claude --resume` with the id of the session) and closes the topic.
25. When tgc stops, each open session topic gets the same note and closes.
26. When a session ends by itself, its topic says that the session stopped, with the same
    command, and closes.
27. A message in the topic of a session that does not run gets the answer that the session is
    not running and that `/new` in the Main chat starts a new one. In a topic with no session, the
    [topic starts a session](../topic-starts-session/business-spec.md) feature changes this.

The owner only:

28. tgc answers and acts only on messages and button taps of the owner. A message or a tap of
    another person gets no answer and has no effect.

Sign-out:

29. `tgc signout` ends the sign-in at Telegram, deletes the stored sign-in and the bot token from
    the Mac, and says so. The bot, the Community and the groups stay.
30. `tgc signout` with nothing stored says that there is nothing to sign out.
31. After the sign-out, `tgc` says that setup must run first. The next setup gets the token of
    the same bot again, with no question to the owner.

## Scope

- In: setup, the start and stop of tgc in a terminal, `/new` in the Main chat, the group of each
  project, one topic for each session, text in both directions, permission buttons, `/close`, the
  settings file with the number of folders, sign-out.
- Out, each in a later feature of the roadmap:
  - Formatting of replies, a progress message, and the text between tool calls (feature 2).
  - Questions with options, a stop of a running turn, a change of the mode or the model
    (feature 3).
  - A list of the sessions, `/new` in a project group, the deletion of old topics, a send queue
    with priorities, and sessions that continue after a restart of tgc (feature 4).
  - A start at login, and an uninstall (feature 5).
  - A new start of an ended session from its topic (feature 6).
  - Sessions that the owner starts at the desk (features 7 to 9).
  - Files and images (feature 10).

## Edge cases and errors

- The scan or the password fails: setup says why and the owner runs it again. A wrong password
  can be typed again.
- The Telegram app id of tgc is not available to the build: setup stops with a message that
  says how to give it.
- A setup of an earlier run stopped in the middle: the next setup continues from the steps that
  are done.
- Telegram cannot be reached: tgc says so in the terminal and tries again; it does not stop.
- The folder of a tapped project no longer exists: the bot says so and makes no group.
- The owner deleted the group of a project in Telegram: the next session of that project makes a
  new group.
- Two projects have the same folder name: each gets its own group with the same name; the
  descriptions show the different paths.
- A tap on a folder button of an old list works as a tap on a new list.
- A tap on a permission button of a request that is no longer open shows a short notice and
  changes nothing.
- A photo, a file, a voice message or a sticker in a session topic gets the answer that only text
  reaches the session.
- `/close` in the Main chat or in the General topic gets the answer that it works only in a
  session topic.
- `tgc signout` while tgc runs tells the owner to stop tgc first.

## Security and privacy

- The sign-in of the account and the bot token are secrets. They are kept in the keychain of the
  Mac, never in a plain file, and they never show in the terminal or in a log. Why: the Mac runs
  coding agents with shell access, and a readable file is open to each of them (architecture
  plan, risks).
- The sign-in of the account has no limits, so tgc uses it only to make the bot, the Community and
  the groups, and to link chats. It never reads messages. All conversation goes through the bot.
- tgc learns the Telegram user of the owner at setup and acts only for that user.
- A message of the owner runs as a Claude Code prompt on the Mac, with the permission mode that
  the owner chose for Claude Code.
- The settings file and the record of the bot, the Community and the groups hold no secret.

## Assumptions

- The bot is named "Claude Code", and its user name is made by tgc, for example
  `tgc_3f9a2c_bot`.
- Text after `/new` is ignored.
- The folder list hides folders in the temporary folder of the system and folders inside a
  worktree folder of Claude Code.
- A button shows the folder name; when two projects in the list have the same name, the button
  also shows the parent folder.

## Platforms

macOS for tgc. Telegram on any device for the owner; the manual check uses Telegram for Android.

## Design

Decision board: https://claude.ai/artifact/9mQ2bECFZWeWHdkiswyfKQ. No design artifact: the
feature has no screen of its own, only messages in Telegram and lines in the terminal.

- Terminal, setup: QR code, password prompt, waits, "Setup is complete" with the link to the
  Main chat.
- Terminal, run: "tgc runs" with the link to the Main chat; errors for no setup, a second start
  and a bad setting.
- Main chat: help text, folder list with buttons, empty list, link to the new topic, folder gone.
- Session topic: "New session" with the full path, final text of each turn, error of a turn,
  permission request with "Allow" and "Refuse", the answered request with no buttons, the note
  of an ended session with the resume command, "not running", "only text".
