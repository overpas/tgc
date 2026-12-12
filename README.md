# tgc

tgc mirrors Claude Code on a Mac to Telegram. Each project with a live session is a group in one
Community, and each session is a topic in that group. From the phone you read the sessions, send
prompts, answer permission requests and start new sessions.

## Install

You need macOS, Go at the version in `go.mod`, Claude Code, and a Telegram account with two-step
verification turned on.

1. Get an app id and an app hash from <https://my.telegram.org>. Set them in the terminal as
   `TGC_API_ID` and `TGC_API_HASH`.
2. Build tgc and put the file where it will stay, because the start at login uses that file:

   ```bash
   go build -o tgc ./cmd/tgc
   ```

3. Run `tgc setup`. Scan the QR code in Telegram (Settings → Devices → Link Desktop Device), then
   type your two-step password.

Setup makes a bot and the Community "Claude Code" in your account, puts a picture on both, adds
hooks and an add-on to your Claude Code settings, and starts tgc now and at each login. A Claude Code session that was
open during the setup takes prompts from Telegram only after `/reload-plugins` or a new start.

After you build a new version to the same place, run `tgc setup` again. It asks for no new QR
scan, adds what the new version needs and starts tgc again.

## Use it in Telegram

| Where | What you can do |
|---|---|
| Main chat (the chat of the bot) | `/new` starts a session in a recent project. `/list` shows all sessions and their state. |
| A project group, each topic | `/new` starts a session in this project. `/list` works too. |
| A session topic | A message is a prompt. A permission request or a question shows buttons; the first answer wins, from the phone or from the desk. |
| The closed topic of an ended session | A message starts that session again. |

The sessions are of two kinds, and the commands in a topic depend on the kind.

- **A session that tgc runs** (from `/new`, or started again from a closed topic): `/stop`,
  `/mode`, `/model`, `/effort` and `/close` work in its topic. `/close` also gives the command
  that continues the session in the terminal.
- **A session at the desk** (the terminal or the desktop app): the topic takes text only. A message
  that you send while Claude works waits for the end of the turn. Commands work only at the desk.

A line that starts with ⚙ and is in italic is from tgc itself, not from Claude. tgc also writes
such a line in the place of a prompt that the desktop app sends for you, such as "Create PR" or a
CI event; the full text of that prompt is in the collapsed quote below the line.

tgc closes the topic of an ended session and deletes it 14 days later.

## Commands in the terminal

| Command | Effect |
|---|---|
| `tgc status` | Says if tgc runs, and the last problem if it stopped. |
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
- No files or images, and no signed build. The [roadmap](docs/roadmap.md) lists what comes later.

The specs of each feature are in [docs/features](docs/features), and the reasons for the design
are in the [architecture plan](docs/architecture-plan.md) and [docs/decisions](docs/decisions).
