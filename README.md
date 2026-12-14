# tgc

[![CI](https://github.com/overpas/tgc/actions/workflows/ci.yml/badge.svg)](https://github.com/overpas/tgc/actions/workflows/ci.yml)

tgc mirrors Claude Code on a Mac to Telegram. Each project that has a session is a group in one
Community, and each session is a topic in that group. From the phone you read the sessions, send
prompts and files, answer permission requests, get files from Claude and start new sessions.

tgc uses the Telegram API and is not an official Telegram app.

> [!NOTE]
> tgc is at version 0.x: it is early, and the behavior can change between releases. The build is
> not signed with an Apple Developer ID. Open work is in the
> [issues](https://github.com/overpas/tgc/issues).

## Install

You need macOS 13 or later, Claude Code, and a Telegram account.

> [!IMPORTANT]
> Setup needs two-step verification on your Telegram account. Turn it on in Telegram first:
> Settings → Privacy and Security → Two-Step Verification.

1. Run the installer:

   ```bash
   curl -fsSL https://github.com/overpas/tgc/releases/latest/download/install.sh | bash
   ```

   It downloads the build for your Mac, checks it against the checksums of the release, and puts
   `tgc` in `~/.local/bin`, with no `sudo`. Keep the file there: the start at login uses it. If
   that folder is not on your `PATH`, the installer prints the line to add to `~/.zprofile`.
2. Run `tgc setup`. Scan the QR code in Telegram (Settings → Devices → Link Desktop Device), then
   type your two-step password.

> [!WARNING]
> Setup signs in to your full Telegram account, as a new desktop device does. Telegram has no
> limited sign-in for an account, so tgc keeps the sign-in in the macOS keychain, never in a file.
> `tgc signout` ends it.

Setup makes a bot and the Community "Claude Code" in your account, puts a picture on both, adds
hooks and an add-on to your Claude Code settings, and starts tgc now and at each login.

> [!TIP]
> A Claude Code session that was open during the setup takes prompts from Telegram only after
> `/reload-plugins` or a new start.

<details>
<summary>Install to another folder</summary>

Set `TGC_INSTALL_DIR` for the installer:

```bash
curl -fsSL https://github.com/overpas/tgc/releases/latest/download/install.sh | TGC_INSTALL_DIR="$HOME/bin" bash
```

</details>

## Use it in Telegram

| Where | What you can do |
|---|---|
| Main chat (the chat of the bot) | `/new` starts a session in a recent project. `/list` shows all sessions and their state. |
| A project group, each topic | `/new` starts a session in this project. `/list` shows the sessions of this project. |
| A session topic | A message is a prompt. A photo, a file or an album is a prompt with the path of each file. A permission request shows buttons. |
| The closed topic of an ended session | A message starts that session again. |

The sessions are of two kinds, and the commands in a topic depend on the kind.

- **A session that tgc runs** (from `/new`, or started again from a closed topic): `/stop`,
  `/mode`, `/model`, `/effort` and `/close` work in its topic. A question or a plan of Claude shows
  buttons. When the session ends, the topic gets the command that continues it in the terminal.
- **A session at the desk** (the terminal or the desktop app): the topic takes text and files, but
  no commands. A message that you send while Claude works waits for the end of the turn. A
  permission request takes the first answer, from the phone or from the desk. A question or a plan
  of Claude waits at the desk.

A line that starts with ⚙️ in italic is from tgc itself, not from Claude: for example in the place
of a prompt that the desktop app sends for you ("Create PR", a CI event), or when a background task
of the session ends.

Files:

- tgc saves the files that you send in the folder `.tgc-files` of the project, which git ignores.
- Claude sends a file back to the topic with the send tool of the tgc add-on. An image (PNG, JPEG,
  GIF or WebP) up to 10 MB comes as a photo, each other file as a file.

tgc closes the topic of an ended session and deletes it and its received files 14 days later. The
setting `keep days` changes this: see [Settings](#settings).

## Commands in the terminal

| Command | Effect |
|---|---|
| `tgc status` | Says if tgc runs, and the last problem if it stopped. It also names a newer version when tgc found one. |
| `tgc update` | Installs the latest version, when there is a newer one. See [Update](#update). |
| `tgc stop` | Stops tgc until `tgc start` or the next login. The sessions that tgc runs pause, and the next message in a topic continues its session. |
| `tgc start` | Starts tgc in the background, or starts it again. |
| `tgc signout` | Stops tgc, removes the start at login and ends the sign-in. The chats stay. |
| `tgc uninstall` | Removes all that setup added to the Mac after you type `yes`. Then it deletes the bot, the Community and the groups only if you type `delete`. The `tgc` file stays: delete it yourself. |
| `tgc version` | Shows the version. |

## Update

tgc tells you in the Main chat and in `tgc status` when a new version is out. Run at the Mac:

```bash
tgc update
```

> [!IMPORTANT]
> After each update, macOS asks for your login password once for each keychain item, up to two
> times, so that the new tgc can read them. Click **Always Allow**. If you click **Deny** or close
> a prompt, `tgc update` puts the old version back. Run `tgc update` again.

`tgc update` does not run while tgc runs in a terminal: stop it with Ctrl+C first.

<details>
<summary>Update without <code>tgc update</code></summary>

A test build that has no `tgc update`, or a `tgc update` that keeps failing, updates through the
install line: run it again (with the same `TGC_INSTALL_DIR`, if you set one), then `tgc setup`. It
asks for no new QR scan. If you click **Deny** at a keychain prompt, run `tgc start` and click
**Always Allow**.

</details>

## Settings

The file `~/Library/Application Support/tgc/settings` has one `name: value` on each line. Run
`tgc start` after a change.

| Name | Value | Default |
|---|---|---|
| `folders` | How many recent projects `/new` shows, from 1 to 100. | 10 |
| `keep days` | Days until tgc deletes the topic of an ended session, from 1 to 365, or `never`. | 14 |

<details>
<summary>Use your own picture</summary>

Before the setup, save a picture of up to 10 MB as `picture.png` or `picture.jpg` in the folder
`~/Library/Application Support/tgc`. Setup does not replace a picture that the bot or the
Community already has: remove that picture in Telegram first, then run `tgc setup` again.

</details>

## When something is wrong

- When a known problem stops tgc in the background, a notification on the Mac names it and the
  fix. `tgc status` shows the last problem again.
- The log is `~/Library/Logs/tgc/tgc.log`.

## Limits

- One owner: tgc answers only the account that ran the setup.
- A session at the desk shows nothing for the time when tgc did not run.
- A file from Telegram can be 20 MB at most, and a file from Claude 50 MB at most: the limits of
  the Bot API.
- Voice messages do not reach the session yet: they are an open [roadmap](docs/roadmap.md) feature.
- The build is not signed with an Apple Developer ID. Each keychain item trusts only the build that
  stored it, so after each update macOS asks once for each item: see [Update](#update).

## Build from the source

> [!NOTE]
> A source build has no app id. Get an app id and an app hash from <https://my.telegram.org> and
> set them in the terminal as `TGC_API_ID` and `TGC_API_HASH` before `tgc setup`. The same two
> variables override the app id of a release build.

With Go at the version in `go.mod`, build tgc and put the file where it will stay:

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
