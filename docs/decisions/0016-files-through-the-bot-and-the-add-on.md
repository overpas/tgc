# 0016. Files through the bot, and a send tool in the add-on

- Status: proposed
- Date: 2026-12-12
- Feature: files-and-images

## Context

Feature 10 moves files in both directions between a session topic and a session, for the sessions
that tgc runs and for desk sessions. The owner did not take part in the technical planning, so this
record is an assumption. The owner settled on the board: received files go into the session folder
in a folder that git ignores, Claude sends files with a tool that follows the permission mode of
the session, an image goes as a photo unless Claude asks for a file.

Facts:

- The Bot API downloads a file of an update with `getFile` and a download address, up to 20 MB,
  and sends files with `sendPhoto` (up to 10 MB) and `sendDocument` (up to 50 MB) as multipart
  uploads (external: Bot API documentation).
- The architecture plan permits no reading of message content through the account of the owner
  (AI clauses), so the larger downloads of the account API are not an option.
- Measured on 2026-12-12 with Claude Code 2.1.345 in `claude -p --input-format stream-json`: a mod
  registers a tool with `$.tool.register` at session start; the tool shows in the tool list as
  `mcp__<plugin>__<name>`; Claude calls it; the mod serves it in a `tool.run` hook, which runs after
  the permission check; the tool arguments are fields of the event; the answer `{ result: <text> }`
  reaches Claude; `$.session.id()` gives the id that `--session-id` set. Installed user plugins load
  in such a session too.
- The add-on of decision 0013 is a mod that Claude Code loads into desk sessions, and it talks to
  tgc over the prompt socket.

## Decision

- Received files: the bot client reads the attachments of a message (each kind of attachment, with
  its file id, name, size and kind) and downloads any of them by file id to a folder, with a size
  limit. The loop decides which kinds reach a session, saves the files under `.tgc-files` in the
  folder of the session, one folder for each session, and gives the session a prompt with the
  caption and the paths. It hands that prompt on the same paths as a text message: to a session
  that tgc runs, to a desk session through the add-on, to an ended or a paused session that starts
  again.
- Sent files: the add-on registers a send tool in each session that loads it, serves it at
  `tool.run`, and asks tgc over the prompt socket with the session id, the path, the caption and
  the choice of a file. The loop finds the topic of that session id, among the sessions that tgc
  runs and the desk sessions, and the send queue of the group uploads the file. The answer tells
  the tool the result.

## Invariants

- The way to get a file from Telegram takes any attachment kind, voice included, and gives the
  file to the caller without a decision about the kind. Why: feature 15 needs the voice message as
  a file. Source: user (task of feature 10). Enforced by: a unit test of the bot client that
  downloads a voice attachment.
- No file content goes through the account of the owner. Why: architecture plan, AI clauses.
  Source: user. Enforced by: none; the account package has no file call.
- The add-on serves the send tool at `tool.run`, never at `tool.call`. Why: an answer at
  `tool.call` skips the permission check, and the owner decided that the permission mode of the
  session decides each send. Source: user (board, send-ok); measured: 2026-12-12. Enforced by: a
  unit test of the embedded mod files.
- A file goes only to the topic of the session id that asks. Source: user (business spec, criterion
  21). Enforced by: a unit test of the loop with two sessions.
- `.tgc-files` holds a `.gitignore` that ignores the whole folder, and the received files and their
  folders are readable only by the owner. Source: user (business spec, criterion 4 and security).
  Enforced by: a unit test of the file store.
- The messages of one topic reach the session in the order that the owner sent them, also when a
  file message waits for its download. Source: user (feature 8, criterion 12). Enforced by: a unit
  test of the loop.

## Left to code

The route and format of the send request, the time that the tool waits, the wait that collects an
album, the name scheme of saved files, the prompt line format, and how the upload and the
attachment parsing are split into functions.

## Alternatives

- Image content blocks in the stream-json input of a session that tgc runs: Claude sees the image
  with no read, but desk sessions cannot take them, and documents still need a path.
- An MCP server in the tgc executable for the send tool: works in sessions that tgc runs with
  `--mcp-config`, but a desk session would need a second install step and a way to find its own
  session id; the add-on already has both.
- A command line `tgc send <path>` that Claude runs: the session id is not on the command line, and
  each run is a shell command with its own permission prompt.
- The account API for downloads larger than 20 MB: forbidden by the AI clauses of the architecture
  plan.

## Consequences

- A session that does not load the add-on, for example a session from before the setup or a Mac
  where setup found no `claude` command, cannot send files.
- Each session of the owner that loads the add-on lists the send tool, also a session that tgc does
  not mirror; there the tool answers that the session has no topic.
- The owner runs `tgc setup` after the update so that the add-on carries the tool.
- Only the manual check tests the tool in a real session; the build plays the add-on with requests
  to the socket.
