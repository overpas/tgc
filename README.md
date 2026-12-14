# tgc

[![CI](https://github.com/overpas/tgc/actions/workflows/ci.yml/badge.svg)](https://github.com/overpas/tgc/actions/workflows/ci.yml)

> **Test builds.** The releases are unsigned, and the behavior can change between
> releases. Open work is in the [issues](https://github.com/overpas/tgc/issues).

tgc mirrors Claude Code on a Mac to Telegram. Each project with a live session is a group in one
Community, and each session is a topic in that group. From the phone you read the sessions, send
prompts and files, answer permission requests, get files from Claude and start new sessions.
tgc uses the Telegram API and is not an official Telegram app.

## Install

You need macOS 13 or later, Claude Code, and a Telegram account with two-step verification turned on.

1. Run the installer:

   ```bash
   curl -fsSL https://github.com/overpas/tgc/releases/latest/download/install.sh | bash
   ```

   It downloads the build for your Mac, checks it against the checksums of the release, and puts
   `tgc` in `~/.local/bin`. It needs no `sudo`. Set `TGC_INSTALL_DIR` to use another folder. Keep
   the file where it is, because the start at login uses that file. If the folder is not on your
   `PATH`, the installer prints the line to add to `~/.zprofile`.
2. Run `tgc setup`. Scan the QR code in Telegram (Settings → Devices → Link Desktop Device), then
   type your two-step password.

Setup makes a bot and the Community "Claude Code" in your account, puts a picture on both, adds
hooks and an add-on to your Claude Code settings, and starts tgc now and at each login. A Claude Code session that was
open during the setup takes prompts from Telegram only after `/reload-plugins` or a new start.

## Update

tgc tells you in the Main chat and in `tgc status` when a new version is out. Run `tgc update` at
the Mac. It downloads the new file, checks its checksum, stops tgc, replaces the file and starts
tgc again. macOS can then ask for your login password up to two times, once for each keychain item,
so that the new tgc can read them. Click "Always Allow" each time. If you click "Deny" or close a
prompt, `tgc update` puts the old file back and starts it again. Run `tgc update` again and click
"Always Allow".

A tgc that is older than the update command has no `tgc update`, and a failed update leaves the
old file. In both cases run the install line again, then `tgc setup`. The install line stops tgc,
replaces the file and starts tgc again, with the same keychain prompts. If you click "Deny" or
close a prompt, run `tgc start` and click "Always Allow". `tgc setup` asks for no new QR scan and
adds what the new version needs.

## Build from the source

A source build has no app id. Get an app id and an app hash from <https://my.telegram.org> and set
them in the terminal as `TGC_API_ID` and `TGC_API_HASH`. The same two variables override the app id
of a release build.

With Go at the version in `go.mod`, build tgc and put the file where it will stay:

```bash
go build -o tgc ./cmd/tgc
```

Then run `tgc setup` as above. After you build a newer version to the same place, run
`tgc setup` again.

## Use it in Telegram

| Where | What you can do |
|---|---|
| Main chat (the chat of the bot) | `/new` starts a session in a recent project. `/list` shows all sessions and their state. |
| A project group, each topic | `/new` starts a session in this project. `/list` works too. |
| A session topic | A message is a prompt. A photo, a file or an album is a prompt with the path of each file. A permission request or a question shows buttons; the first answer wins, from the phone or from the desk. |
| The closed topic of an ended session | A message starts that session again. |

The sessions are of two kinds, and the commands in a topic depend on the kind.

- **A session that tgc runs** (from `/new`, or started again from a closed topic): `/stop`,
  `/mode`, `/model`, `/effort` and `/close` work in its topic. `/close` also gives the command
  that continues the session in the terminal.
- **A session at the desk** (the terminal or the desktop app): the topic takes text only. A message
  that you send while Claude works waits for the end of the turn. Commands work only at the desk.

A line that starts with ⚙️ and is in italic is from tgc itself, not from Claude. tgc also writes
such a line in the place of a prompt that the desktop app sends for you, such as "Create PR" or a
CI event, with the full text in a collapsed quote, and when a background task of the session
ends.

tgc saves the files that you send in the folder `.tgc-files` of the project, which git ignores.
Claude can send a file back to the topic with the send tool of the tgc add-on: an image up to
10 MB comes as a photo, each other file as a file.

tgc closes the topic of an ended session and deletes it and its received files 14 days later.

## Commands in the terminal

| Command | Effect |
|---|---|
| `tgc status` | Says if tgc runs, and the last problem if it stopped. It also names a newer version when tgc found one. |
| `tgc update` | Installs the latest version, when there is a newer one. It does not run while tgc runs in a terminal. |
| `tgc stop` | Stops tgc until `tgc start` or the next login. The sessions that tgc runs pause. |
| `tgc start` | Starts tgc in the background, or starts it again. |
| `tgc signout` | Stops tgc, removes the start at login and ends the sign-in. The chats stay. |
| `tgc uninstall` | Removes all that setup added to the Mac. It asks before it deletes the bot, the Community and the groups, and deletes them only if you type `delete`. |

## Settings

The file `~/Library/Application Support/tgc/settings` has one `name: value` on each line. Run
`tgc start` after a change.

| Name | Value | Default |
|---|---|---|
| `folders` | How many recent projects `/new` shows, from 1 to 100. | 10 |
| `keep days` | Days until tgc deletes the topic of an ended session, from 1 to 365, or `never`. | 14 |

To use your own picture, save it as `picture.png` or `picture.jpg` in the same folder before the
setup. Setup does not replace a picture that the bot or the Community already has: remove that
picture in Telegram first, then run `tgc setup` again.

## When something is wrong

- A notification on the Mac names each problem that stops tgc, and the fix. `tgc status` shows it
  again.
- The log is `~/Library/Logs/tgc/tgc.log`.

## Limits

- One owner: tgc answers only the account that ran the setup.
- A session at the desk shows nothing for the time when tgc did not run.
- A shell command that you run with `!` at the desk does not show in the topic.
- A file from Telegram can be 20 MB at most, and a file from Claude 50 MB at most: the limits of
  the Bot API.
- Voice messages do not reach the session yet: they are an open roadmap feature.
- The build is not signed with an Apple Developer ID. Each keychain item trusts only the build that
  stored it, so after each update macOS asks once for each item.

The specs of each feature are in [docs/features](docs/features), and the reasons for the design
are in the [architecture plan](docs/architecture-plan.md), the
[architecture overview](docs/architecture.md) and [docs/decisions](docs/decisions).

## License

[MIT](LICENSE)
