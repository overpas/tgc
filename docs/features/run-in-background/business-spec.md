# Run in the background

## Goal

Before this feature, tgc works only while a terminal window runs it, so the owner loses Telegram access to the
sessions when the window closes or the Mac restarts. After this feature, tgc starts when the owner
logs in to the Mac and keeps running with no window, the owner controls it with short terminal
commands, and an uninstall command removes it again.

## Users and flows

The owner is the only user, as in [feature 1](../session-topic/business-spec.md).

- The setup:
  1. The owner runs `tgc setup`, as in feature 1. An owner who set up tgc before this feature runs
     it again; with a stored sign-in it asks no QR code.
  2. At the end, tgc starts in the background, and the setup says that tgc now starts at each
     login.
- Each day:
  1. The owner logs in to the Mac. tgc starts with no window and answers in Telegram.
  2. The owner shuts down the Mac or logs out. tgc pauses the open sessions, as at Ctrl+C in
     feature 4.
- Control from the terminal:
  1. `tgc status` says if tgc runs and where its log is.
  2. `tgc stop` stops tgc until `tgc start` or the next login.
  3. `tgc start` starts tgc, or starts it again, for example after a change of the settings or a
     new build.
- A problem:
  1. tgc stops because of a problem that only the owner can fix, for example the sign-in was ended
     from the phone.
  2. A notification on the Mac names the problem and the fix. tgc stays stopped.
  3. The owner does the fix, then runs `tgc start`.
- The uninstall:
  1. The owner runs `tgc uninstall`. It lists what it removes from the Mac and asks the owner to
     type `yes`.
  2. It names the bot, the Community and each group, and asks if it must delete them too, with all
     their messages. Return keeps them.
  3. It removes the chosen parts and lists what stays.

## Acceptance criteria

The setup:

1. At its end, `tgc setup` makes tgc start at each login of the owner and starts tgc in the
   background at once. The last message says "Setup is complete. tgc runs in the background and
   starts at each login." with the link to the Main chat, and names `tgc status`, `tgc stop` and
   `tgc start`.
2. A setup while tgc runs in the background stops it first and starts it again at the end.
3. A setup while tgc runs in a terminal says that tgc runs in a terminal and must stop with Ctrl+C
   first, and changes nothing.
4. A setup with a stored sign-in asks no QR code and no password, as in feature 1, and makes tgc
   start at login.

The run in the background:

5. When the owner logs in to the Mac, tgc starts with no terminal window and works as when the
   owner starts it in a terminal.
6. tgc in the background starts each Claude Code session with the same `claude` program and the
   same app id that the setup used in its terminal.
7. When tgc ends with no request of the owner, for example by a crash or a kill, it starts again by
   itself within 30 seconds, and the recovery of feature 4 (criterion 22) pauses the sessions.
8. When the Mac shuts down or the owner logs out, tgc pauses each open session as Ctrl+C does in
   feature 4 (criterion 16).
9. When Telegram cannot be reached at the start, for example with no network just after login,
   tgc tries again until it connects, with no notification.
10. Each line that tgc writes in a terminal goes to its log file when it runs in the background.
    The log never holds a secret.

A problem that only the owner can fix:

11. These problems stop tgc: the sign-in or the bot token is missing, Telegram ended the sign-in,
    Telegram refuses the bot token, another program reads the updates of the bot, the settings file
    has a bad value, or the app id is missing.
12. On such a problem, tgc in the background shows a macOS notification with the reason and the
    fix, such as "tgc stopped: Telegram refuses the bot token. Run tgc setup again.", and writes
    the same text in its log.
13. After such a problem, tgc does not start again by itself until `tgc start` or the next login.

The commands:

14. `tgc status` says one of: tgc runs in the background, with the time of its start; tgc is
    stopped, with the reason of the last stop when there was a problem; tgc runs in a terminal; or
    tgc is not set up. It also says where the log is, and says when tgc does not start at login.
15. `tgc stop` stops tgc in the background. The open sessions pause as at Ctrl+C. tgc stays stopped
    until `tgc start` or the next login. When tgc does not run in the background, it says so and
    changes nothing.
16. `tgc start` starts tgc in the background, or stops and starts it again when it runs. The new
    start reads the settings again and uses the tgc file as it is now.
17. `tgc start` waits until tgc in the background has read the stored secrets, so that a keychain
    question of macOS shows while the owner is at the desk. When the owner refuses the question,
    `tgc start` says so and tgc stays stopped. `tgc start` does not read the secrets itself, because
    each read can make macOS ask one more time.
18. `tgc start` when tgc is not set up says "tgc is not set up. Run tgc setup first." and starts
    nothing. When tgc runs in a terminal, it says so and changes nothing.
19. `tgc` with no verb, while tgc runs in the background, says that tgc runs in the background and
    that `tgc stop` lets it run in the terminal, and ends. When tgc does not run, `tgc` runs in the
    terminal as before.
20. An unknown verb names all verbs: setup, start, stop, status, signout, uninstall and version.

The sign-out:

21. `tgc signout` stops tgc in the background, removes its start at login, then signs out as in
    feature 1. Its message adds that tgc no longer starts at login and that `tgc setup` signs in
    again. While tgc runs in a terminal, it refuses as in feature 1.

The uninstall:

22. `tgc uninstall` lists what it removes from the Mac: the start at login, the sign-in of tgc in
    Telegram, the sign-in and the bot token in the keychain, and the folder of tgc with the state,
    the settings and the log. It asks the owner to type `yes`. Another answer removes nothing and
    says so.
23. When tgc knows a bot, the Community or groups, uninstall names each of them and asks "Also
    delete them in Telegram with all their messages? Type delete to delete them, or press Return
    to keep them." Return or another answer keeps them.
24. With `delete`, uninstall deletes each project group, a setup group that setup left, if there is
    one, the Community and the bot, before it ends the sign-in.
25. Then uninstall stops tgc, removes its start at login, ends the sign-in of tgc in Telegram,
    deletes both keychain items and deletes the folder of tgc and the log. The last message says
    what stays: the tgc file itself, and the bot, the Community and the groups when the owner kept
    them.
26. After an uninstall, `tgc status` says that tgc is not set up, and tgc does not start at the
    next login.
27. When a part is already gone, for example after a sign-out or a group that the owner deleted by
    hand, uninstall skips that part with no error. When nothing of tgc is on the Mac, it says
    "There is nothing to uninstall."
28. When a deletion in Telegram fails, uninstall stops, keeps the sign-in and the files, says what
    it deleted and what failed, and tells the owner to run `tgc uninstall` again.
29. While tgc runs in a terminal, uninstall says that tgc must stop with Ctrl+C first, and changes
    nothing.

Earlier features stay:

30. Each behavior of features 1 to 4 that this spec does not change stays as it is.

## Scope

- In: the start at login and the restart after a crash, the log, the notification of a problem,
  `tgc status`, `tgc stop`, `tgc start`, `tgc uninstall`, the changes of `tgc setup`,
  `tgc signout` and `tgc` with no verb.
- Out:
  - A signed build and a limit of the keychain items to it (feature 13).
  - The hooks and the mod of desk sessions (features 7 to 9); their uninstall comes with them.
  - The removal of the tgc file itself, and automatic updates.
  - A menu bar icon or another window.
  - More than one owner on one Mac.

## Edge cases and errors

- The owner moves or deletes the tgc file that the setup used: tgc does not start at login, and
  `tgc status` from the new place names the missing file and tells to run `tgc setup` again.
- The owner makes a new build at the same place: `tgc start` uses it. A new build that macOS does
  not trust yet makes the keychain ask for each stored secret while `tgc start` waits.
- The owner restarts the Mac after a new build with no `tgc start`: macOS asks for the keychain at
  login, and tgc waits until the owner answers.
- macOS shows its own note that a background item was added. When the owner turns tgc off in
  System Settings, macOS does not start tgc, and `tgc start` says where to turn it on again, when
  macOS reports the block.
- The settings file has a bad value at login: the notification names the setting, as the terminal
  does in feature 4.
- tgc crashes again and again just after each start: macOS waits between the starts, and the
  owner can `tgc stop` it.
- `tgc stop` while a turn works: the turn ends as Stopped, as at Ctrl+C in feature 4.
- The owner answers the uninstall questions with no terminal, for example from a pipe: the answers
  come from the input as typed lines, and an empty input removes nothing.
- The Community or a group was deleted by hand before the uninstall: uninstall skips it.

## Security and privacy

- The sign-in and the bot token stay in the keychain, as in feature 1. The start at login, the log
  and the notification hold no secret.
- The log holds what tgc writes in a terminal: the link to the Main chat, the states of tgc and
  error messages. It holds no message of a conversation. It is readable only by the owner.
- The notification names the problem and the fix, never the content of a message.
- The uninstall deletes the secrets from the keychain and ends the sign-in in Telegram, so that no
  copy of the sign-in stays on the Mac or in the device list of the account.
- The deletion in Telegram happens only after the owner types `delete`, because Telegram has no
  undo.

## Assumptions

- The log keeps only its recent part, so that it does not fill the disk.
- tgc runs only while the owner is logged in, not before the first login after a start of the Mac.
- The notification can show under the name of a macOS helper app until the release build gives tgc
  its own name.
- The deletion of a Community with no chat, of a group and of a bot works as in spike a; the
  manual check on the real phone confirms it for the chats that tgc makes.
- A source build keeps for the start at login the app id that the setup used, because the start at
  login has no terminal settings.

## Platforms

macOS for tgc. Telegram on any device for the owner; the manual check uses Telegram for Android.

## Design

Decision board: https://claude.ai/artifact/Qmi6ZVtiF9nEyqkZzXw373. No design artifact: the feature
has no screen of its own, only terminal messages and one macOS notification.

- Setup end: "Setup is complete. tgc runs in the background and starts at each login.", the Main
  chat link, and the names of `tgc status`, `tgc stop` and `tgc start`.
- `tgc status`: "tgc runs in the background since 09:14." or "tgc is stopped." with the reason of
  the last problem, then the path of the log.
- Notification: "tgc stopped: <reason>. <fix>."
- `tgc uninstall`: the list of what it removes, "Type yes to continue:", then the names in
  Telegram and "Also delete them in Telegram with all their messages? Type delete to delete them,
  or press Return to keep them.", then the list of what stays.
