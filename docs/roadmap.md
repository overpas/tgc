# tgc roadmap: features in build order

This roadmap splits the build order of the [architecture plan](architecture-plan.md) into features.
Each feature is one run of `/feature-factory`: give it the text of the "Intent" column. The plan
stays the source for how the tool works; this file says only what to build and in which order.
The results of the experiments that the plan names are in the
[spike notes](investigations/m0-spikes.md).

## Rules for each feature

- The first feature gives a minimal tool that works from the setup to a conversation, because the
  user decided that the first run must give a result that is usable.
- A feature adds behavior that the owner can see in Telegram or in the terminal, because the
  feature factory settles product decisions and a slice with no visible behavior has none.
- The build must be able to check the feature with no phone and no real account, because the
  build runs with no person present. The first feature thus makes stand-ins for the bot side of
  Telegram, for the account side of Telegram and for Claude Code, and each later feature extends
  them.
- The code that talks to a real Telegram account stays thin and follows the calls that the spike
  notes show to work, because no stand-in can prove that code and only the manual check tests it.
- Each feature ends with one manual check on a real phone, which the owner does after the build.
- Merge a feature before the next one starts, because each feature builds on the one before it.
- The Status column says if a feature is in `main`, so that a new session knows what is built and
  does not read the git history for it: `merged` or `open`. The session that merges a feature sets
  `merged` in the same branch. No check enforces this, so the merge commits in `main` decide when
  the column and the history disagree.

## Stage 1: the minimal tool

| # | Feature | Intent | Needs | Status |
|---|---|---|---|---|
| 1 | A session topic in the group of its project | The owner runs the setup one time: scans a QR code and types the two-step password. tgc creates the bot and the Community with no question to the owner. The owner then starts tgc in the terminal. In the Main chat, which is the private chat of the bot, the owner sends a "new session" command and chooses a folder from the recent projects. If the project of that folder has no group yet, a new group with topics appears in the Community, with the name of the folder. A new topic for the session appears in the group of the project. A message in that topic goes to a Claude Code session in that folder, and the reply comes back as text. When Claude asks for a permission, the topic shows buttons to allow or to refuse. The owner can close the session from its topic. Only the owner gets answers. A sign-out command removes the stored sign-in. | - | merged |

Feature 1 leaves these out, so that one run can finish it. Each one is in a later feature.

- Formatting of replies and a progress message.
- Questions with options, a stop of a running turn, and a change of the mode or the model.
- A list of the sessions, the deletion of old topics, and sessions that continue after a restart of
  tgc.
- A start at login, and sessions that the owner starts at the desk.

## Stage 2: a complete tool for sessions that tgc starts

| # | Feature | Intent | Needs | Status |
|---|---|---|---|---|
| 2 | Readable replies and progress | Replies show with formatting. A long reply comes as more than one message. While Claude uses tools, one progress message changes in place. The final answer is a new message, so that the phone alerts. | 1 | merged |
| 3 | Questions, stop, mode and model | When Claude asks a question with options, the topic shows buttons, and the tap is the answer. The owner can stop a running turn and change the mode and the model from the topic. | 2 | merged |
| 4 | Many sessions and their end | The owner can list the sessions and see their state. A "new session" command in the General topic of a project group starts a session in that project. The topic of an ended session closes, and tgc deletes the topic after a set time. tgc obeys the limits of Telegram: the sessions of one project share the message limit of its group, and a permission request or a final answer never waits for a progress message. tgc knows its sessions after a restart. | 1 | merged |
| 5 | Run in the background | tgc starts when the owner logs in to the Mac and keeps running. The setup registers it, and an uninstall command reverses each step of the setup. | 4 | merged |
| 6 | Hand a session to the desk and back | The owner can move a session from Telegram to the terminal. A message in the topic of an ended session starts that session again. | 4 | merged |

## Stage 3: sessions that the owner starts at the desk

| # | Feature | Intent | Needs | Status |
|---|---|---|---|---|
| 7 | See desk sessions in Telegram | Telegram mirrors each live session at the desk, in the terminal or in the desktop app: each project with a live session has its group, and each session that has a conversation has its topic at once, also a session that runs when tgc starts. The group is the project that the desktop app shows for the session. A session in a worktree goes to the group of its repository. The topic shows the prompts as messages of the owner, and the replies and tool use of Claude. When the session ends, the topic closes. | 5 | merged |
| 8 | Prompt a desk session from the phone | A message in the topic of a desk session runs in that live session, as if the owner typed it at the desk. | 7 | merged |
| 9 | Approve for a desk session from the phone | A permission request of a desk session shows in its topic with buttons. The first answer wins, from the phone or from the desk. | 7 | merged |

## Stage 4: later

The order inside this stage is open.

| # | Feature | Intent | Needs | Status |
|---|---|---|---|---|
| 10 | Files and images | The owner can send a file or an image to a session, and Claude can send files back. | 3 | merged |
| 11 | Assistant in the Main chat | Free text in the Main chat goes to an assistant that can start, list and stop sessions. | 4 | open |
| 13 | Release build | A signed build that carries the app id of tgc, with a way to install and to update it. | 5 | open |
| 14 | Clean prompts of desk sessions | Claude Code sends its own blocks for the model with the prompt of a desk session. The topic shows only the text that the owner typed: tgc removes the context blocks for the model and posts no message when no text stays. When a background task of the session ends, the topic shows one short service line with the result, such as completed or failed, and the name of the task, not as a message of the owner. A message that the desktop app sends in place of the owner, such as a request to create a pull request or a CI event, shows as one short service line with the full text in a folded quote. A prompt that Claude Code sends in the middle of a turn does not end the running progress. | 7 | merged |
| 15 | Voice messages | The owner can send a voice message in a session topic, and the session gets the spoken words as its prompt. | 1 | open |

## Assumptions

These bind nothing until the user confirms them.

- Feature 1 keeps the sign-in in the keychain of the Mac. The limit of that keychain item to a
  signed tgc build waits for feature 13, because that limit depends on a signed build. Feature 13
  can move forward if the protection must be complete from the first use.
- A Community needs a group at its creation, as the spike notes show. tgc can thus create the
  Community together with the group of the first project. The final choice is a decision for the
  design of feature 1.
- The owner wants a group for each project and a topic for each session, as the
  [architecture plan](architecture-plan.md) records. The [spike notes](investigations/m0-spikes.md)
  show that the edits of a progress message count against the message limit of the group, and
  that the owner can write in a closed topic.
- A session that tgc starts takes the default permission mode of the owner, as the
  [format notes](investigations/owned-session-format.md) show. With the automatic mode the topic
  shows almost no permission buttons. In which mode tgc starts a session is a decision for the
  board of feature 1.
- If one build cannot finish feature 1, the split is: first the conversation and the permission
  buttons in the Main chat with a bot that the owner gives, then the setup, the Community, the
  project groups and the session topics.
- Feature 15 does not say where the words of a voice message become text, on the Mac or in a
  service, if the topic shows the text before the prompt runs, and if Claude can answer with
  voice. These are decisions for the board of feature 15.
