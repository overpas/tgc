# Settings command

## Goal

To change a setting of tgc, the owner must know its name, edit the settings file by hand and run
`tgc start`, and a bad value shows only at the next start. After this feature, the owner sees and
changes each setting with `tgc settings` on the Mac or with `/settings` in the Main chat of the
bot, a bad value is refused at once, and the running tgc uses a new value with no restart.

## Users and flows

The owner is the only user, as in [feature 1](../session-topic/business-spec.md).

- See the settings on the Mac:
  1. The owner runs `tgc settings`.
  2. tgc prints one `name: value` line for each setting, defaults included.
- Change a setting on the Mac:
  1. The owner runs `tgc settings keep-days 30`.
  2. tgc checks the value, writes it to the settings file and prints `keep-days: 30`.
  3. Within a few seconds, the running tgc uses the new value, in the background or in a terminal.
- Change a setting in Telegram with buttons:
  1. The owner sends `/settings` in the Main chat.
  2. The bot answers with the settings, one line for each, and one button for each setting.
  3. The owner taps `keep-days`. The same message changes to the current value, a hint that names
     the permitted values, one button for each common value and a "Cancel" button.
  4. The owner taps `30`. The same message changes to `keep-days: 30.` with no buttons, and tgc
     uses the new value at once.
- Change a setting in Telegram with a typed value:
  1. As above, the owner sends `/settings` and taps `keep-days`.
  2. The owner sends `45` as a message. tgc writes it, the settings message changes to
     `keep-days: 45.` with no buttons, and the bot answers `keep-days: 45.`.
  3. Or the owner sends `/settings keep-days 45` at any time, and the bot answers `keep-days: 45.`.

## Acceptance criteria

Names and checks:

1. The settings are `folders` and `keep-days`. No setting name holds a space.
2. `folders` is a whole number from 1 to 100, default 10. `keep-days` is a whole number from 1 to
   365 or `never`, default 14.
3. The Mac command, the Telegram command and the reader of the settings file use the same names,
   limits and messages. A bad value gives the message of the reader, which names the setting and
   the permitted values, such as
   `keep-days must be a whole number from 1 to 365, or never, not "400"`.
4. The reader also takes an old line `keep days: <value>`. A change of that setting replaces the
   old line with a `keep-days` line.

On the Mac:

5. `tgc settings` with no other words prints one `name: value` line for each setting, in a fixed
   order, with the default value when the file does not set it.
6. `tgc settings <name> <value>` checks the value. A good value goes into the settings file, the
   command prints `<name>: <value>` and ends with success.
7. A bad value, an unknown name, or a wrong number of words prints a message and ends with an
   error, and the settings file does not change. The message for an unknown name lists the names.
8. A change keeps each other line of the file as it is and replaces only the line of the named
   setting. When the file has no line for it, the change adds one.
9. `tgc settings` works before the setup: the list shows the defaults, and a change makes the tgc
   folder and the settings file. A later setup keeps that file.
10. The message for an unknown verb names `settings` with the other verbs.

The running tgc:

11. Within 10 seconds after the settings file changes, by `tgc settings` or by hand, the running
    tgc uses the new values, in the background and in a terminal, with no restart.
12. When the changed file has a bad line, the running tgc keeps the values that it uses, and one
    notice in the Main chat gives the message of the reader. The notice comes once for each
    change of the file.
13. At the start, a bad line in the settings file stops tgc with the message of the reader, as
    before.

In Telegram:

14. The command menu of the Main chat shows `/settings`.
15. `/settings` in the Main chat answers with a message that has a `name: value` line for each
    setting and one button for each setting.
16. A tap on the button of a setting changes the same message to the line `<name>: <current
    value>`, a hint with the permitted values, one button for each common value, with a check mark
    on the current value, and a "Cancel" button. The common values are 5, 10, 20 and 50 for
    `folders`, and 7, 14, 30, 90 and never for `keep-days`.
17. A tap on a value writes the settings file, and the same message changes to `<name>: <value>.`
    with no buttons. tgc uses the new value at once.
18. After a tap on a setting, tgc waits for a value: the next text message of the owner in the
    Main chat is the value. A good value changes the file and the settings message as a tap does,
    and the bot answers `<name>: <value>.`.
19. A bad typed value gives the message of the reader as an answer, changes nothing, and tgc still
    waits for a value.
20. The wait ends after a good value, a tap on "Cancel", a tap on another button of tgc, or any
    command. A tap on "Cancel" changes the settings message to `<name>: <value>. Not changed.`
    with no buttons. A text message after the wait gets the answer of a text message with no wait.
21. `/settings <name> <value>` in the Main chat sets the value at once and the bot answers
    `<name>: <value>.`. A bad value or an unknown name gives the same message as on the Mac and
    changes nothing. `/settings <name>` alone shows the values of that setting as after a tap.
22. `/settings` in a project group or a session topic answers: `Send /settings in the Main chat.`
    and changes nothing.
23. A tap on a button of a settings message that is no longer open shows a short notice and
    changes nothing.

Both:

24. A change from the Mac and a change from Telegram at the same time keep both changes.
25. A write never leaves a half-written settings file.

## Scope

- In: the `tgc settings` command, the `/settings` command and its buttons and typed values in the
  Main chat, the reload of the settings file by the running tgc, the rename of `keep days` to
  `keep-days`, and the Settings section of the README.
- Out: new settings, settings for one project or one session, the session settings `/mode`,
  `/model` and `/effort`, and free text to an assistant in the Main chat (a later feature).

## Edge cases and errors

- The file has a bad line for another setting: a change that leaves the bad line in the file is
  refused with the message of the reader. A change of the setting of the bad line repairs it.
- The file has two lines for one setting: a change replaces the first and removes the others.
- A message with no text, such as a photo, while tgc waits for a value ends the wait and goes its
  usual way.
- tgc restarts while it waits for a value: the wait is gone, and a tap on the old message shows the
  short notice.
- The settings file cannot be written: the Mac command and the bot show the error, and the running
  tgc keeps its values.

## Security and privacy

- The settings hold no secret.
- Only the owner can change the settings in Telegram: the Main chat is the private chat of the
  owner with the bot, and tgc answers no other account.

## Assumptions

- The bot answers a good typed value with a new message, because the edited settings message can
  be out of view above the typed message.
- "Cancel" shows `Not changed.` on the settings message instead of the list of settings.

## Platforms

The Mac command line and Telegram on each device of the owner. The settings file stays in the tgc
folder that the other files of tgc use.

## Design

Decision board: https://claude.ai/artifact/HujSyqNTVk3Bepj3MWdo33

- Settings list: `Settings`, then `folders: 10` and `keep-days: 14`; buttons `folders` and
  `keep-days`.
- Values of a setting: `keep-days: 14`, the hint `Tap a value or send a whole number from 1 to 365,
  or never.`, buttons `7`, `✓ 14`, `30`, `90`, `never` and `Cancel`.
- Changed: `keep-days: 30.` with no buttons.
- Cancelled: `keep-days: 14. Not changed.` with no buttons.
- Bad typed value: a new message with the message of the reader; the values message stays.
