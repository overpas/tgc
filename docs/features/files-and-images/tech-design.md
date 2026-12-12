# Files and images: technical design

## Constraints and invariants

- Downloads take any attachment kind, voice included. Why: feature 15 reuses them. Source: user
  (task of feature 10). Enforced by: a unit test of the bot client.
- No file content goes through the account of the owner. Why: AI clauses of the architecture
  plan. Source: user. Enforced by: none.
- The send tool runs only after the permission check. Source: user (board, send-ok); measured:
  2026-12-12. Enforced by: a unit test of the embedded mod files.
- A file goes only to the topic of the session that asks, and a received file only to the session
  of its topic. Source: user (business spec, criteria 3 and 21). Enforced by: unit tests of the
  loop with two sessions.
- Git ignores `.tgc-files`, and only the owner can read the saved files. Source: user (business
  spec, criterion 4 and security). Enforced by: a unit test of the file store.
- The messages of one topic reach the session in the order that the owner sent them. Source: user
  (feature 8, criterion 12). Enforced by: a unit test of the loop.
- An upload holds only the later sends of its own topic. The sends of the other topics of the
  group go on during an upload, topic calls and topic checks included. Why: an upload can take
  minutes, and a new session must not stay silent for that time. Source: user (board,
  upload-holds). Enforced by: unit tests of the send queue.
- Uninstall removes the whole `.tgc-files` folder in each session folder that the state names.
  Source: user (board, stale-files; business spec, criterion 2). Enforced by: a unit test of
  uninstall.
- The size limits are 20 MB down, 50 MB up and 10 MB for a photo. Source: external: Bot API.
  Enforced by: unit tests.
- No text that starts with `/` reaches a session, also from a caption. Source: user (decision
  0013). Enforced by: a unit test of the loop.
- No test runs the real Claude Code or a real Telegram account. Source: user (decision 0005).
  Enforced by: the e2e stand-ins.

## Approach

The decisions are in [0016](../../decisions/0016-files-through-the-bot-and-the-add-on.md). It
builds on the add-on and the prompt socket of [0013](../../decisions/0013-desk-prompts-through-a-mod.md)
and on the topic deletion of feature 4.

- The bot client: attachments in the updates, a download by file id with a size limit, and file
  uploads as photo or document, through the send queue of the group.
- The loop: one path for a message with files in each kind of topic, an album wait, the order of
  the messages of one topic, the file store in the session folder, the prompt text, the topic name,
  the answers for the messages that do not reach a session, the send request of the add-on, and the
  deletion of the files with the topic and at uninstall.
- The add-on: the send tool and its request to tgc.
- The e2e stand-ins: the fake Bot API serves files and takes uploads; the tests play the add-on
  with requests to the prompt socket.

## Left to code

Names, routes, request formats, waits, the name scheme of saved files and the prompt line format.

## Assumptions

- Claude Code reads a file in the session folder with no permission question.
- A file in an album arrives as its own update with a shared album id, within about a second of
  the others.

## Decisions

- [0016. Files through the bot, and a send tool in the add-on](../../decisions/0016-files-through-the-bot-and-the-add-on.md)

## Risks

- The mod interface of Claude Code can change with an update; the send tool then breaks until
  the add-on follows.
- After a restart of tgc, the deletion of a topic can leave the received files of an older folder
  of its session. Uninstall removes the received files in each folder that the state names; the
  files in a worktree that the desk session left stay. The owner accepted this limit (board,
  stale-files).
- A slow download delays the later messages of the same topic, because they keep their order.
- A desk session that runs before the setup lists no send tool until `/reload-plugins`.
