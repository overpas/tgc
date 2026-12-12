# Files and images

## Goal

Before this feature, a photo or a file in a session topic gets the answer "Only text reaches the
session.", and Claude can give back only text. After this feature, the owner can send photos and
files from the phone to a session, and Claude can send files back to the topic of the session. It
works for the sessions that tgc runs and for desk sessions.

## Users and flows

The owner is the only user, as in [feature 1](../session-topic/business-spec.md).

- Turn it on:
  1. The owner runs `tgc setup` one time after the update. Setup refreshes the tgc add-on of
     [feature 8](../desk-prompts/business-spec.md), which now also carries the tool that sends
     files.
  2. Sessions that start after the setup can send files. Sessions that are open can send files
     after `/reload-plugins` at the desk or a new start, as for the messages of feature 8.
- Send a file to a session:
  1. The owner sends a photo, a file, a video, an audio clip or a GIF in a session topic, with or
     without a caption.
  2. tgc saves the file in the folder of the session and gives Claude a prompt with the caption
     and the full path of the file, for example:
     `What is wrong on this screen?` and the line
     `[File from Telegram: /Users/me/app/.tgc-files/screen.jpg]`.
  3. Claude reads the file and answers in the topic, as for a text message.
- Send several files at once:
  1. The owner sends an album of photos or files.
  2. All files of the album go to Claude in one prompt, with the caption of the album.
- Get a file from Claude:
  1. The owner asks Claude for a file, for example "send me the log" or "send me the chart".
  2. Claude uses the send tool of tgc with the path of the file.
  3. If the permission mode of the session asks for it, the topic shows Allow and Refuse buttons
     first, as for each other tool (features 3 and 9).
  4. The file shows in the topic: an image as a photo, each other file as a file. When the owner
     asks for the original image, Claude sends it as a file.

## Acceptance criteria

Turn it on:

1. `tgc setup` refreshes the tgc add-on so that it carries the send tool, also on a Mac where an
   earlier setup installed the add-on. A second setup installs no second copy.
2. `tgc uninstall` removes the add-on as in feature 8, and also deletes the received files of the
   sessions that tgc knows.

Files to a session:

3. A photo, a file (document), a video, an audio clip or a GIF that the owner sends in the topic
   of a running session reaches that session as a prompt. Why: roadmap intent of feature 10;
   owner decision on the board, kinds.
4. tgc saves each received file in the hidden folder `.tgc-files` in the folder of the session,
   and git ignores that folder: `git status` in the project shows no change. Why: owner decision
   on the board, keep-place.
5. The prompt holds the caption, when there is one, and one line with the full path of each file.
6. A file with no caption goes to Claude at once, with only the line of the file. A text that the
   owner sends after it is a second prompt. Why: owner decision on the board, file-alone.
7. The files of one album go to Claude in one prompt, with the caption of the album.
8. A saved file keeps the name that it had in Telegram, when it has one. Two files with the same
   name do not overwrite each other.
9. This works in a session that tgc runs and in a live desk session, in the terminal and in the
   desktop app. A file in the topic of a desk session runs in that session as a text message does
   in feature 8, and tgc does not post the prompt again.
10. A file message while Claude works on a turn waits and runs after it, as a text message does:
    in a desk session with the note "Waits: Claude finishes the current turn first." (feature 8).
11. A file message in the topic of an ended or a paused session starts it again with the file, as
    a text message does (features 4 and 6, decision 0015).
12. A file message while Claude waits for the answer to a question or for the approval of a plan
    is the answer, as a text message is (feature 3).
13. When the first prompt of a session that tgc runs is a file message, the topic takes its name
    from the caption, or from the name of the first file when there is no caption.
14. A caption is never a command: a caption that starts with `/` goes to Claude as text. Why:
    commands act only as text messages, and Claude Code refuses a submitted prompt that starts
    with `/` (decision 0013).

Messages that do not reach a session:

15. A file larger than 20 MB gets the answer "The file <name> is larger than 20 MB, the limit for
    files from Telegram. The message did not reach the session." Why: the Bot API downloads files
    up to 20 MB (external). When one file of an album cannot reach the session, no file of the
    album and no caption goes.
16. A voice message gets the answer "Voice messages do not reach the session yet." Why: voice
    messages are feature 15.
17. A round video message, a sticker and each other message with no text and no file get the
    answer "Only text and files reach the session."
18. When tgc cannot download or save a file, the answer is "The file <name> did not reach the
    session: <reason>." and nothing goes to the session.
19. In the topic of a desk session that cannot take messages, a file message gets the same answer
    as a text message in feature 8.

Files from Claude:

20. Each session that loads the tgc add-on has a tool that sends a file of the Mac to the topic of
    that session, with an optional caption. Why: roadmap intent of feature 10.
21. The file goes only to the topic of the session that sent it, never to another chat. Why: each
    topic shows only its own session (feature 8, criterion 18, for the other direction).
22. The tool follows the permission mode of the session, as each other tool: in the default mode
    the topic shows the request with Allow and Refuse buttons before the file goes out. Why: owner
    decision on the board, send-ok.
23. An image (PNG, JPEG, GIF or WebP) up to 10 MB shows as a photo. Claude can ask to send it as
    a file instead, and does so when the owner asks for the original. Each other file, and an
    image larger than 10 MB, comes as a file. Why: owner decision on the board, image-form; the
    Bot API sends photos up to 10 MB (external).
24. The tool tells Claude the result: sent, or why not. The reasons: the file does not exist or
    cannot be read; the file is larger than 50 MB (the Bot API limit, external); tgc does not run;
    the session has no topic.
25. A file from Claude shows in the topic in the order that Claude sent it, among the progress
    message and the replies of the turn, and alerts the phone as a new message does.

Retention:

26. When tgc deletes the topic of a session (feature 4), it also deletes the files that it saved
    for that session. A `.tgc-files` folder that has no more files goes too.

Earlier features stay:

27. Each behavior of features 1 to 9 and 14 that this spec does not change stays as it is. The
    answer "Only text reaches the session." is gone.

## Scope

- In: photos, files, videos, audio and GIFs from the owner to a session; files from Claude to the
  topic; the send tool in the tgc add-on; the answers for the messages that do not reach a
  session; the deletion of received files.
- Out:
  - Voice messages (feature 15). The way that tgc gets a file from Telegram must serve them later.
  - Images that the owner pastes into a session at the desk: the topic shows the text of that
    prompt as before.
  - Files larger than the Bot API limits: 20 MB to a session, 50 MB from Claude.
  - Files in the Main chat and in the General topic of a project group: they get the answers
    that they got before this feature.

## Edge cases and errors

- tgc does not run when the owner sends a file: it does not reach the session, as a text message
  does not.
- The owner deletes a received file or the `.tgc-files` folder: Claude cannot read it; tgc does
  not save it again.
- The session folder no longer exists: the answer of criterion 18.
- Claude sends the same file two times: it shows two times.
- A caption longer than Telegram allows for a file from Claude (1024 characters): tgc cuts it to
  the limit.
- A session that does not load the add-on, for example one that started before the setup: Claude
  has no send tool there; the owner gets text only.

## Security and privacy

- Only the messages of the owner reach a session, as in feature 1. A file from Telegram reaches
  Claude as a file to read, with the rights and the permission mode of the session.
- Received files are readable only by the owner of the Mac, and git ignores them, so they do not
  go into a commit by mistake.
- A file that Claude sends leaves the Mac for the servers of Telegram. The permission mode of the
  session decides about each send (criterion 22), and the file goes only to the topic of its
  session, which only the owner and the bot see.
- The add-on sends tgc only the path of the file, the caption and the session id. tgc reads the
  file itself.
- The account of the owner does not read or send any file: all files go through the bot, as all
  content does (architecture plan, AI clauses).

## Assumptions

- Claude Code reads a file in the folder of the session with no permission question, so Claude
  can open a received file at once.
- A desk session in a worktree saves files in its worktree, because that is its folder.
- The owner runs `tgc setup` after each update of tgc that changes the add-on, as for feature 8.

## Platforms

macOS for tgc, with Claude Code in the terminal and in the Claude desktop app. Telegram on any
device for the owner; the manual check uses Telegram for Android.

## Design

Decision board: https://claude.ai/artifact/TBiV4hJBV4E3Jvmori68st. No design artifact: the feature
has no screen of its own, only messages in Telegram.

- File to a session: the owner's photo or file with its caption, then the progress message and the
  answer of the turn.
- File from Claude: a photo or a file in the topic, with its caption, between the progress message
  and the final answer.
- Too large: "The file <name> is larger than 20 MB, the limit for files from Telegram. The message
  did not reach the session."
- Voice message: "Voice messages do not reach the session yet."
- Other attachment: "Only text and files reach the session."
- Download failed: "The file <name> did not reach the session: <reason>."
