# TGC

[![CI](https://github.com/overpas/tgc/actions/workflows/ci.yml/badge.svg)](https://github.com/overpas/tgc/actions/workflows/ci.yml)

Work with Claude Code on your Mac or Linux computer from Telegram on your phone: follow each
session, send prompts, voice messages and files, answer permission requests and questions, get files
from Claude and start new sessions.

TGC uses the Telegram API and is not an official Telegram app.

> [!NOTE]
> TGC is at version 0.x: it is early, and the behavior can change between releases. Open work is
> in the [issues](https://github.com/overpas/tgc/issues).

## Install

> [!NOTE]
> The README on the `main` branch describes the development version, which can have features that
> are not released yet. The install line installs the latest release. The
> [notes of the latest release](https://github.com/overpas/tgc/releases/latest) link to the README of
> that version.

You need Claude Code, a Telegram account and one of these:

- macOS 13 or later.
- A Linux desktop on x86-64 or ARM64 with systemd 240 or later and a Secret Service (GNOME Keyring,
  KWallet or another), for example Ubuntu 22.04, Debian 12 or Fedora 39 or later. `tgc setup` stops
  before the QR code when no secret store answers.

> [!IMPORTANT]
> Setup needs two-step verification on your Telegram account. Turn it on in Telegram first:
> Settings → Privacy and Security → Two-Step Verification.

1. Run the installer:

   ```bash
   curl -fsSL https://github.com/overpas/tgc/releases/latest/download/install.sh | bash
   ```

   It downloads the build for your computer, checks it against the checksums of the release, and
   puts `tgc` in `~/.local/bin`, with no `sudo`. Keep the file there: the start at login uses it.
   If that folder is not on your `PATH`, the installer prints the line to add to `~/.zprofile`
   (macOS) or `~/.profile` (Linux).
2. Run `tgc setup`. Scan the QR code in Telegram (Settings → Devices → Link Desktop Device), then
   type your two-step password.

> [!WARNING]
> Setup signs in to your full Telegram account, as a new desktop device does. `tgc signout` ends
> this sign-in.

Setup changes these things:

- **Telegram:** a bot and the Community "Claude Code" in your account.
- **Claude Code:** hooks in `~/.claude/settings.json`, which send the events of each session to
  TGC, and the TGC add-on (a Claude Code plugin), which takes prompts from Telegram and lets Claude
  send files.
- **The computer:** TGC starts now and at each login. On Linux this is a systemd user unit,
  `tgc.service`. Setup does not turn on lingering.

`tgc uninstall` removes them.

> [!TIP]
> A Claude Code session that was open during the setup takes prompts from Telegram only after
> `/reload-plugins` or a new start. The same applies to commands after an update of TGC.

<details>
<summary>Install to another folder</summary>

Set `TGC_INSTALL_DIR` for the installer:

```bash
curl -fsSL https://github.com/overpas/tgc/releases/latest/download/install.sh | TGC_INSTALL_DIR="$HOME/bin" bash
```

</details>

### Guided setup in Claude Code

A plugin guides the setup and helps when TGC stopped. It is separate from the TGC add-on that
`tgc setup` installs and `tgc uninstall` removes. In Claude Code, run:

```text
/plugin install tgc --marketplace overpas/tgc
```

Then type `/tgc:setup`. The plugin only helps with the setup and with problems: it does not replace
the installer, and you run each command yourself.

The add-on and this plugin both have the name `tgc`. So on a computer where `tgc setup` has added
the add-on, a copy of this plugin that you added on claude.ai does not load in terminal sessions.
To use `/tgc:setup` there after the setup, install the plugin with the line above. `tgc status`
works with or without the plugin.

To remove it, run `/plugin uninstall tgc@tgc` and `/plugin marketplace remove tgc`. A copy that you
added on claude.ai is removed on claude.ai. `tgc uninstall` leaves this plugin.

## Use it in Telegram

The Community "Claude Code" holds your sessions: each project that has a session is a group, and
each session is a topic in that group.

After the first message of a session that TGC runs, its topic gets a short generated title. Each
title is one small call to your Claude account, and the setting `readable-titles` turns the titles
off. A name that you give to a topic stays.

| Where | What you can do |
|---|---|
| Main chat (the chat of the bot) | `/new` starts a session in a recent project. `/list` shows all sessions and their state. `/settings` shows and changes the settings. A message in plain words goes to the [assistant](#the-assistant), and `/model` changes its model. |
| A project group, each topic | A topic that you create there is a new session at once. `/new` starts a session in this project: in a topic with no session it starts there, and in any other it makes a new topic. A message in a topic with no session starts one there. `/list` shows the sessions of this project. |
| A session topic | `/status` shows the model, effort, mode and branch of the session. `/commands` lists the [skills and commands](#skills-and-commands-of-a-session) of the session. A message is a prompt. A [voice message](#voice-messages) is a prompt, once you turn voice messages on. A photo, a file or an album is a prompt with the path of each file. A permission request shows buttons. |
| The closed topic of an ended session | A message starts that session again. |

The pinned message at the top of a session topic shows the model, the effort, the mode and the git
branch of the session, and stays current. A value that is not known is left out. When you unpin the
message, TGC does not pin it again. `/status` answers with the same line, also for a paused or an
ended session, with its last known values.

The sessions are of two kinds, and the commands in a topic depend on the kind.

- **A session that TGC runs** (from `/new`, from a topic that you create, or started again from a
  closed topic): `/stop`, `/mode`, `/model`, `/effort`, `/status`, `/desk`, `/commands` and
  `/close` work in its topic. A question or a plan of Claude shows buttons. When the session ends,
  the topic gets the command that continues it in the terminal.
- **A session at the desk** (the terminal or the desktop app): the topic takes text and files, and
  the commands `/status`, `/commands` and those of the session, but `/stop`, `/mode`, `/model`,
  `/effort` and `/close` work only at the desk. A message that you send while Claude works waits for
  the end of the turn. A permission request takes the first answer, from the phone or from the desk.
  A question or a plan of Claude waits at the desk.

`/desk` opens the session in a window on the computer, with all its conversation, and the topic
follows it as a session at the desk. While Claude works on a turn, the window opens after it. After
`/close`, the button "Open at desk" below the end note does the same. `/desk` also works in the
topic of a paused or an ended session. The setting `open-at-desk` chooses a terminal or the Claude
desktop app. On Linux, `terminal` works only when the desktop has a default terminal
(`xdg-terminal-exec` or `x-terminal-emulator`).

A line that starts with ⚙️ in italic is from TGC itself, not from Claude: for example in the place
of a prompt that the desktop app sends for you ("Create PR", a CI event), or when a background task
of the session ends.

Files:

- TGC saves the files that you send in the folder `.tgc-files` of the project. TGC puts a
  `.gitignore` in that folder, so git does not track the files.
- Claude sends a file back to the topic with the send tool of the TGC add-on. An image (PNG, JPEG,
  GIF or WebP) up to 10 MB comes as a photo, each other file as a file.

TGC closes the topic of an ended session and deletes it and its received files 14 days later. The
setting `keep-days` changes this: see [Settings](#settings). When you archive a session at the desk,
in Claude Code or in the Claude desktop app, TGC deletes its topic and its received files at once,
or when the session ends if it still runs. With `keep-days never`, an archive deletes nothing.

### Skills and commands of a session

`/commands` in the topic of a running session shows its skills and commands in the groups Skills
(yours and those of the project), Plugins (with MCP servers), Claude and tgc. A tap on a command
shows its description and a Run button. `/commands deploy` shows the commands with "deploy" in
their name or description.

You can also send the name of a command, with arguments, such as `/ops:deploy prod`. A command of
TGC wins over a skill of the same name: send `//list` to run the skill `list`.

At the desk, your skills, the commands of plugins and MCP servers, and the Claude commands that
finish on their own run from the topic. A command that can open a window on the computer, such as
`/config`, is refused.

`/clear` starts a fresh conversation in the same topic. Claude no longer knows the earlier one.

### The assistant

Write in the Main chat what you want, for example "start a session in api and fix the login test"
or "stop the session that runs the tests". The assistant is a Claude Code process that starts,
lists and stops sessions, and does nothing else: it cannot read files, run commands or open web
pages. It starts with the Haiku model at your first message, and it remembers the conversation
until TGC stops.

Its limits:

- It does not get the conversations of your sessions, and it cannot send a message to a running
  session or answer its questions. A session at the desk can be closed only at the desk.
- It takes text only: no files and no voice messages.
- It reads no Claude Code settings. If you sign in to Claude only through a settings file, for
  example with a key helper, the assistant does not work.

## Voice messages

To use voice messages as prompts:

- **macOS:** install [Homebrew](https://brew.sh), then run `tgc voice on`.
- **Linux:** install [whisper.cpp](https://github.com/ggml-org/whisper.cpp) 1.7.6 or later, `ffmpeg`
  and `espeak-ng`, then run `tgc voice on`.

## Commands in the terminal

| Command | Effect |
|---|---|
| `tgc setup` | Signs in to Telegram and makes the changes of [Install](#install). Run it again after an update with the install line: it adds what the new version needs and asks for no new QR scan. |
| `tgc settings` | Shows the settings, or changes one: `tgc settings keep-days 30`. See [Settings](#settings). |
| `tgc voice` | Shows if [voice messages](#voice-messages) are on and what is missing. `tgc voice on` turns them on and downloads a speech model of about 490 MB. `tgc voice off` turns them off and deletes the model. |
| `tgc status` | Says if TGC runs, and the last problem if it stopped. It also names a newer version when TGC found one. |
| `tgc update` | Installs the latest version, when there is a newer one. See [Update](#update). |
| `tgc stop` | Stops TGC until `tgc start` or the next login. The sessions that TGC runs pause, and the next message in a topic continues its session. |
| `tgc start` | Starts TGC in the background, or starts it again. |
| `tgc signout` | Stops TGC, removes the start at login and ends the sign-in. The chats stay. |
| `tgc uninstall` | Removes all that setup added to the computer after you type `yes`, the speech model included. Then it deletes the bot, the Community and the groups only if you type `delete`. The `tgc` file stays, and so do the speech programs: delete them yourself. |
| `tgc version` | Shows the version. |

## Update

TGC tells you in the Main chat and in `tgc status` when a new version is out. Run on the computer:

```bash
tgc update
```

> [!IMPORTANT]
> On macOS, after each update, macOS asks for your login password up to two times, so that the
> new version can read the Telegram sign-in that setup saved. Click **Always Allow** each time.
> A click on **Allow** makes macOS ask more often.
> If you click **Deny** or close the window, `tgc update` puts the old version back. Run
> `tgc update` again.

On Linux, an update asks for nothing. `tgc update` does not run while TGC runs in a terminal: stop
it with Ctrl+C first.

<details>
<summary>Update without <code>tgc update</code></summary>

A test build that has no `tgc update`, or a `tgc update` that keeps failing, updates through the
install line: run it again (with the same `TGC_INSTALL_DIR`, if you set one), then `tgc setup`. It
asks for no new QR scan. If you click **Deny** when macOS asks for your password, run `tgc start`
and click **Always Allow**.

</details>

## Settings

Change a setting in one of two ways. A running TGC uses the new value within a few seconds, with no
restart.

- On the computer: `tgc settings` shows each setting, and `tgc settings keep-days 30` changes one.
- In the Main chat: `/settings` shows the settings with a button for each one. Tap a setting, then
  tap a value or send one as a message. `/settings keep-days 30` changes one at once.

TGC refuses a bad value and shows what is allowed. The settings are in the file
`~/Library/Application Support/tgc/settings` (Linux: `~/.config/tgc/settings`), with one
`name: value` on each line. After you edit the file by hand, a running TGC uses it too, and tells
you in the Main chat when a line is bad.

| Name | Value | Default |
|---|---|---|
| `folders` | How many recent projects `/new` shows, from 1 to 100. | 10 |
| `keep-days` | Days until TGC deletes the topic of an ended session, from 1 to 365, or `never`. An archive at the desk deletes it at once, except with `never`. | 14 |
| `readable-titles` | `on` or `off`: the topic of a new session gets a short generated title after its first message. | on |
| `voice-answers` | `on` or `off`: the answer to a [voice message](#voice-messages) comes as a voice message too, after the text. | off |
| `open-at-desk` | Where `/desk` opens a session: `terminal` or `desktop-app`. | `terminal` |

<details>
<summary>Use your own picture</summary>

Before the setup, save a picture of up to 10 MB as `picture.png` or `picture.jpg` in the folder
`~/Library/Application Support/tgc` (Linux: `~/.config/tgc`). Setup does not replace a picture
that the bot or the Community already has: remove that picture in Telegram first, then run
`tgc setup` again.

</details>

## When something is wrong

- When a known problem stops TGC in the background, a notification on the computer names it and
  the fix. `tgc status` shows the last problem again. On Linux the notification needs
  `notify-send`; without it the reason is only in the log and in `tgc status`.
- The log is `~/Library/Logs/tgc/tgc.log` on macOS and `~/.local/state/tgc/tgc.log` on Linux (under
  `XDG_STATE_HOME` when it is set).

## Limits

- One owner: TGC answers only the account that ran the setup.
- A session at the desk shows nothing for the time when TGC did not run.
- A file from Telegram can be 20 MB at most, and a file from Claude 50 MB at most: the limits of
  the Bot API.
- Voice messages reach session topics only, not the Main chat or the General topic. A voice answer
  speaks about the first two minutes of a long answer and leaves out code and tables.
- The build is not signed with an Apple Developer ID, so macOS lets only the version that saved the
  Telegram sign-in read it. That is why macOS asks for your password after each update: see
  [Update](#update).
- On Linux, TGC keeps the Telegram sign-in and the bot token in the secret store of the desktop,
  and any program of your user can read them while the store is open. A locked store stops TGC.
  Run `tgc start` after you unlock it.
- On Linux, sessions at the desk come only from the terminal.
- On Linux, TGC stops when you log out. `loginctl enable-linger` keeps it running after logout,
  but after a boot the secret store is locked until you log in, so TGC stops. Run `tgc start`
  after you log in.

## Build from the source

> [!NOTE]
> A source build has no app id. Get an app id and an app hash from <https://my.telegram.org> and
> set them in the terminal as `TGC_API_ID` and `TGC_API_HASH` before `tgc setup`. The same two
> variables override the app id of a release build.

With Go at the version in `go.mod`, build TGC and put the file where it will stay:

```bash
go build -o tgc ./cmd/tgc
```

Then run `tgc setup` as above. A source build has no `tgc update` and no new-version message:
after you build a newer version to the same place, run `tgc setup` again.

## Design docs

- The specs of each feature: [docs/features](docs/features).
- The reasons for the design: the [architecture plan](docs/architecture-plan.md), the
  [architecture overview](docs/architecture.md) and [docs/decisions](docs/decisions).

## License

[MIT](LICENSE)
