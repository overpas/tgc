# tgc architecture overview

This page shows the parts of tgc and how they connect. The reasons for the design are in the
[architecture plan](architecture-plan.md). The [decision records](decisions) change the plan where
the build needed it: where a record and the plan disagree, the record is the source. The
[roadmap](roadmap.md) says which features are built.

## The parts

```mermaid
flowchart TB
    subgraph TG["Telegram"]
        you["You, in the Telegram app"]
        community["Community 'Claude Code'<br/>Main chat, one forum group per project,<br/>one topic per session"]
        account["Your account, run by tgc"]
        bot["tgc bot"]
    end

    subgraph D["tgc: one executable, in the background from login"]
        prov["Provisioner<br/>acts as you"]
        msg["Messenger<br/>acts as the bot, one send queue per group"]
        loop["Reconciler and state<br/>project to group, session to topic"]
        owned["Driver: sessions that tgc runs"]
        attached["Driver: desk sessions"]
    end

    subgraph CC["Claude Code on the Mac"]
        records["Live-session records"]
        ownedS["Sessions that tgc runs<br/>claude processes in the background"]
        desk["Desk sessions<br/>terminal and desktop app,<br/>with the tgc hooks and add-on"]
    end

    you <--> community
    account -- "groups, desk prompts" --> community
    bot <-- "topics, replies, buttons, files" --> community
    prov --> account
    msg <--> bot
    loop --> prov
    loop <--> msg
    loop <--> owned
    loop <--> attached
    records -- "which sessions are live" --> attached
    owned <-- "prompts, answers / output, requests" --> ownedS
    desk -- "hooks: output, requests" --> attached
    attached -- "add-on: prompts, files" --> desk
```

## Two Telegram identities

- **Your account** makes few calls, so that it stays away from the abuse checks of Telegram, as
  the plan says. At setup it creates the bot, the Community and their pictures.
  It creates and links one group for each project when the project gets its first topic. It posts
  each prompt that you type at the desk as your own message in the topic of the session
  ([decision 0009](decisions/0009-desk-prompts-from-the-account.md)). It never reads the content
  of messages, as the risks part of the plan requires.
- **The bot** carries the rest: topics, replies, the progress message, buttons, commands and files
  in both directions. The plan gives the reasons why tgc needs a bot.

## Pieces that run

| Piece | What it is | When it runs |
|---|---|---|
| tgc daemon | The program that does the work. | In the background, from login. |
| `tgc setup` | The install step of the same executable. It signs in with a QR code and the two-step password, creates the bot and the Community, adds the hooks and the add-on to Claude Code and starts tgc at login. | Once, and after each new build. |
| `tgc hook` | A short mode of the same executable that Claude Code calls for an event of a desk session. One form waits for the answer to a permission request. | For each hook event. |
| tgc add-on | A Claude Code plugin, embedded in the executable. It types the prompts from Telegram into a desk session as your words, lists and runs the commands of the session, and gives each session a tool that sends a file to its topic. | Inside each Claude Code session. |
| Published plugin | A Claude Code plugin of only text and an icon, in this repository, which is its marketplace. It guides the setup and explains problems; the program and the add-on do not know it ([decision 0030](decisions/0030-a-published-plugin-beside-the-add-on.md), [submission and changes](plugin-directory.md)). | When you ask Claude to set up tgc or to find a problem. |
| `tgc status`, `start`, `stop`, `signout`, `update`, `uninstall` | Terminal commands of the same executable. `signout` and `uninstall` also end the sign-in of the account. | When you run them. |

On each system the background run, its log and its notice have one implementation behind the same
functions: launchd on macOS, a systemd user unit on Linux
([decision 0023](decisions/0023-linux-background-run-through-a-systemd-user-service.md)).

## The flows

- **A session that tgc runs.** `/new` in the Main chat or in the General topic of a project group
  starts a Claude Code process in that folder. The bot creates the topic, and the account creates
  the group first if the project has none. For a topic that the owner creates in a project group,
  the session starts in that topic. The driver has full control: prompts, stop, mode,
  model, permissions and questions. `/close` ends the process and gives the command that continues
  the session in the terminal. `/desk` ends the process and opens the session in a window on the
  computer ([decision 0025](decisions/0025-a-window-at-the-desk.md)).
- **The assistant.** A message in the Main chat that is not a command goes to one more Claude
  Code process of the driver, which has only the tools of tgc and reads no settings. Its tool
  calls come back as events, so tgc starts, lists and stops sessions on the same paths as the
  commands of the owner, and its answer goes to the Main chat
  ([decision 0026](decisions/0026-assistant-with-tools-over-the-session-pipe.md)).
- **A desk session.** tgc reads the live-session records of Claude Code and gives each live
  session with a conversation its topic. The hooks report prompts, tool use, replies and requests.
  A permission request shows buttons in the topic, and the first answer wins, from the phone or
  from the desk. A message in the topic goes to the add-on, which submits it in the session. The
  add-on also gives tgc the commands of the session and runs the one that the owner sends
  ([decision 0032](decisions/0032-session-commands-through-the-drivers.md)).
- **The status.** Each driver gives the status of its sessions to the loop, which keeps it in one
  pinned message of the topic
  ([decision 0030](decisions/0030-session-status-from-the-drivers.md)).
- **An ended session.** Its topic closes, and tgc deletes it after the keep time. A message in the
  closed topic starts the session again as a session that tgc runs
  ([decision 0015](decisions/0015-ended-sessions-start-again-under-tgc.md)). An archive of the
  session at the desk deletes the topic before the keep time
  ([decision 0031](decisions/0031-archives-from-the-marks-of-claude-code-and-the-desktop-app.md)).
- **Voice messages.** A voice message takes the path of a file: the bot downloads the recording, a
  program of the computer turns it into words, the topic shows them, and the session gets them as a
  prompt. The answer of such a turn can come as a voice message too, made on the computer
  ([decision 0027](decisions/0027-speech-through-programs-on-the-computer.md)).
- **Files.** A file that you send goes through the bot to the folder `.tgc-files` of the project,
  and the session gets its path in the prompt. A file from Claude goes from the send tool of the
  add-on through the bot to the topic
  ([decision 0016](decisions/0016-files-through-the-bot-and-the-add-on.md)).

## Secrets and the app id

- The sign-in of the account and the bot token stay in the keychain of the Mac
  ([decision 0002](decisions/0002-secrets-in-keychain.md)); on Linux they stay in the Secret Service
  of the desktop ([decision 0022](decisions/0022-linux-secrets-in-the-secret-service.md)).
- A release build carries the app id and the app hash of tgc scrambled in the executable, so a
  user needs no app id of their own. `TGC_API_ID` and `TGC_API_HASH` override it. A build from the
  source has none and needs both variables, as the README says.
- The plain app id and app hash must never be in the repo, a CI log or the executable. Why: Telegram
  blocks a published app id with `API_ID_PUBLISHED_FLOOD`. Enforced by: the plain-hash check in
  the build step of the release job and the e2e test `e2e/embedded_app_test.go`.
