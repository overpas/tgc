# tgc roadmap: features in build order

This roadmap splits the build order of the [architecture plan](architecture-plan.md) into features.
Each feature is one run of `/feature-factory`: give it the text of the "Intent" column. The plan
stays the source for how the tool works; this file says only what to build and in which order.

## Rules for each feature

- A feature adds behavior that the owner can see in Telegram or in the terminal, because the
  feature factory settles product decisions and a slice with no visible behavior has none.
- The build must be able to check the feature with no phone and no real account, because the
  build runs with no person present. The first feature thus makes stand-ins for Telegram and for
  Claude Code, and each later feature extends them.
- Each feature ends with one manual check on a real phone, which the owner does after the build.
- Merge a feature before the next one starts, because each feature builds on the one before it.
- A feature that needs a spike starts only after that spike gives a result. The spikes are in the
  plan under "M0 spikes"; they are experiments, not features.

## Stage 1: one session through the bot

No Telegram account sign-in and no spike is necessary, so this stage can start at once. It splits
the first part of M1 of the plan.

| # | Feature | Intent | Needs |
|---|---|---|---|
| 1 | Talk to Claude from the bot chat | The owner sends a message to the tgc bot in a private chat. tgc starts a Claude Code session in a folder that the owner set, and posts the reply. A second message continues the same session. Other people get no answer. | - |
| 2 | Readable replies and progress | Replies show with formatting. A long reply comes as more than one message. While Claude uses tools, one progress message changes in place. The final answer is a new message, so that the phone alerts. | 1 |
| 3 | Approve and answer from the phone | When Claude asks for a permission or asks a question, the chat shows buttons, and the tap is the answer. The owner can stop a running turn and change the mode and the model from the chat. | 2 |

## Stage 2: one chat for each session in the Community

This stage brings in the Telegram account of the owner. It splits the remaining part of M1.

| # | Feature | Intent | Needs |
|---|---|---|---|
| 4 | Connect a Telegram account | The owner runs the setup, scans a QR code and types the two-step password. tgc keeps the sign-in safe, creates the Community with no question to the owner, and makes the bot or takes a bot that the owner gives. An uninstall command reverses each step. | 3, spike a |
| 5 | Start a session from the Main chat | The owner sends a "new session" command in the Main chat and chooses a folder. A new chat with the bot appears in the Community, and the conversation with that session runs there. | 4 |
| 6 | Many sessions and their end | The owner can list the sessions, see their state and close one. The chat of an ended session leaves the Community, and tgc deletes it after a set time. tgc obeys the limits of Telegram and knows its sessions after a restart. | 5 |
| 7 | Run in the background | tgc starts when the owner logs in to the Mac and keeps running. The setup registers it and the uninstall removes it. | 6, spike d |
| 8 | Hand a session to the desk and back | The owner can move a session from Telegram to the terminal. A message in the chat of an ended session starts that session again. | 6 |

## Stage 3: sessions that the owner starts at the desk

This stage is M2 of the plan.

| # | Feature | Intent | Needs |
|---|---|---|---|
| 9 | See desk sessions in Telegram | A session that the owner starts in the terminal or in the desktop app gets a chat after its first prompt. The chat shows the prompts as messages of the owner, and the replies and tool use of Claude. When the session ends, the chat leaves the Community. | 7 |
| 10 | Prompt a desk session from the phone | A message in the chat of a desk session runs in that live session, as if the owner typed it at the desk. | 9, spike b |
| 11 | Approve for a desk session from the phone | A permission request of a desk session shows in its chat with buttons. The first answer wins, from the phone or from the desk. | 9, spike c |

## Stage 4: later

This stage is M3 of the plan. The order inside it is open.

| # | Feature | Intent | Needs |
|---|---|---|---|
| 12 | Files and images | The owner can send a file or an image to a session, and Claude can send files back. | 3 |
| 13 | Assistant in the Main chat | Free text in the Main chat goes to an assistant that can start, list and stop sessions. | 6 |
| 14 | Isolated mode | A second Telegram account owns the Community and the chats, and the main account of the owner is only a member. | 6 |
| 15 | Release build | A signed build that carries the app id of tgc, with a way to install and to update it. | 7 |

## Assumptions

These bind nothing until the user confirms them.

- Feature 1 uses the private chat of the bot before the Community exists. That chat later becomes
  the Main chat, and its session becomes the assistant of feature 13.
- Feature 1 needs a way to know the owner before the account sign-in of feature 4 exists. Which
  way is a decision for the board of feature 1.
- Feature 15 can move before feature 4 if the protection of the stored sign-in must be complete
  from the first use, because that protection depends on a signed build.
