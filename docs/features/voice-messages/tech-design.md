# Voice messages: technical design

## Constraints and invariants

- The recording and the words stay on the computer, apart from Telegram and the session. Source: user
  (board, engine; business spec, security). Enforced by: none; the speech package opens a network
  connection only to download the models.
- The words do not go into the log. Why: a log can end up in a public bug report. Source: user
  (business spec, security). Enforced by: a unit test of the loop.
- No prompt that starts with `/` reaches a session, also from spoken words. Source: user (decision
  0013; business spec, criterion 14). Enforced by: a unit test of the loop.
- A text answer never waits for its voice. Source: user (business spec, criterion 27). Enforced by: a
  unit test of the loop.
- With voice messages off, tgc starts no speech program and downloads no voice message. Source: user
  (board, engine). Enforced by: a unit test of the loop.
- No test runs a real speech program or downloads a real model. Source: user (decision 0005).
  Enforced by: the e2e stand-ins.
- The invariants of [0025](../../decisions/0025-speech-through-programs-on-the-computer.md) and
  [0016](../../decisions/0016-files-through-the-bot-and-the-add-on.md) apply.

## Approach

- The speech package turns a recording into words, a text into sound, and installs, checks and
  removes the parts.
- The loop handles a voice message on the path of a file message, shows the heard words, and hands
  them to the session as a prompt with their language. At the final answer of such a turn, it makes
  the voice answer beside the loop and sends it through the send queue of the group.
- The bot client gives the text of an answer in a form that can be spoken, and sends a voice message.
- The settings table gets the entry for voice answers, as [0021](../../decisions/0021-settings-changes-through-one-table-and-a-lock.md)
  tells.
- The command line gets the voice command, and the setup asks its question after its last step, so
  that a problem with speech cannot break the setup.
- The e2e stand-ins: speech programs that are first on the PATH, a small model from a test server, and
  a fake Bot API that takes voice messages.

## Left to code

Names, file formats, wait times, the exact lines of the terminal and the cut of a long answer.

## Assumptions

- `espeak-ng` and `ffmpeg` take the options that their manuals describe. Nobody ran `espeak-ng`.
- The PATH that the background run gets from the setup, with the usual folders of Homebrew, holds the
  programs.
- An M4A voice message plays in the Telegram app.

## Decisions

- [0025. Speech through programs on the computer](../../decisions/0025-speech-through-programs-on-the-computer.md)

## Risks

- A new version of `whisper.cpp` can change its options or its output. tgc then gives the reason in
  the topic, and the text path keeps working.
- A slow computer needs long for a long recording. The later messages of that topic wait for it.
