# 0025. Speech through programs on the computer

- Status: proposed
- Date: 2026-12-26
- Feature: voice-messages

## Context

A voice message must become text before a session can take it, and an answer must become sound for a
voice answer. The owner settled on the board: the speech becomes text on the computer with
`whisper.cpp`; the owner turns it on in the setup or with a command; voice answers are a setting, off
by default, and work on macOS and Linux, with `espeak-ng` on Linux. The owner did not take part in
the technical planning, so the rest of this record is an assumption.

Facts, measured on 2026-12-26 on a virtual Mac with macOS 26, `whisper.cpp` 1.9.6 and Claude Code
2.1.358:

- The Claude API refuses a content block with audio, and Claude Code removes audio that comes as a
  document.
- `whisper.cpp` does not read the Ogg Opus sound of a Telegram voice message. The sound converter of
  macOS reads it and writes the WAV that `whisper.cpp` takes.
- The small multilingual model finds words in silence and in noise that are not there. With the
  speech detector of `whisper.cpp`, which needs a second, small model, both give no words, and speech
  gives the same words as before.
- `whisper.cpp` writes the language that it found and the text into a JSON file.
- The speech command of macOS writes a sound file and obeys commands in double square brackets that
  are in its text. The sound converter of macOS writes M4A, but no Ogg Opus.

External: the Bot API takes Ogg Opus and M4A as a voice message, up to 50 MB.

## Decision

- A package of its own owns speech: from a sound file to words with their language, from a text with
  a language to a sound file, and the install of the parts. It starts programs of the computer and
  links no speech library. The loop knows only these functions, so that the tests of the loop use a
  fake.
- Speech to text converts the recording to WAV, with the converter of macOS or with `ffmpeg`, and
  runs the command line program of `whisper.cpp` with the speech model, the speech detector and the
  automatic language.
- Text to speech runs the speech command of macOS or `espeak-ng`. The sound file is Ogg Opus when
  `ffmpeg` can make it, and else M4A on macOS.
- The two models come from the public model host of the `whisper.cpp` project, at a fixed revision,
  with the expected checksum in the executable. They are in a folder of their own in the tgc folder.
- The choice of the owner, and the fact that the setup asked, are in a small file of their own in the
  tgc folder. The running tgc reads it for each voice message.
- A prompt carries the language of the voice message that it came from. The turn that starts from the
  prompt keeps it, and the end of the turn decides about the voice answer.
- A voice message takes the path of a file message through the loop: the same order of messages, the
  same routes and the same limits.

## Invariants

- A recording and a made sound file are readable only by the owner, and tgc deletes them after use,
  also after a crash at the next start. Source: user (business spec, criterion 17 and security).
  Enforced by: unit tests of the speech package.
- No text of the owner or of Claude is an argument of a program. Why: other users of the computer can
  read arguments, and a text can look like an option. Source: user (business spec, security).
  Enforced by: a unit test of the speech package that reads the arguments of the stand-in programs.
- tgc uses a model only when its checksum is the expected one. Source: user (business spec, criterion
  4). Enforced by: a unit test of the download.
- tgc installs a program only after a yes of the owner or with the command that turns voice messages
  on, and never with administrator rights. Source: user (board, engine). Enforced by: a unit test of
  the install step.
- The messages of one topic reach the session in the order that the owner sent them, also when a
  voice message is not yet text. Source: user (business spec, criterion 16). Enforced by: a unit test
  of the loop.
- A turn that a typed prompt started gives no voice answer. Source: user (board, voice-answers).
  Enforced by: unit tests of the loop for both kinds of session.

## Left to code

The names of the functions and files, the file formats, the time limits, how many recordings become
text at the same time, the choice among the voices of one language, and the cut of a long answer.

## Alternatives

- The speech engine of Apple: it needs macOS 26, does not exist on Linux, and said on the virtual Mac
  that it is not available, so no automatic test can run it.
- An online speech service: the recording goes to one more company, and each owner needs an account
  and a key.
- `whisper.cpp` linked into the executable: the Linux builds contain no C code, and the executable
  would grow with code that most owners do not use.
- The dictation service of Claude Code: it takes sound only from a local microphone, and its
  connection is private.
- The choice as one more setting in the settings file: `/settings` would offer to turn on a feature
  whose parts only the computer can install.
- A check of the loudness in place of the speech detector: it finds silence, but not noise.

## Consequences

- `go.mod` does not change.
- tgc depends on the options and the output format of other programs. `tgc voice on` checks that the
  installed `whisper.cpp` has the speech detector.
- The automatic tests use stand-in programs, so only the manual check tests the real ones, and nobody
  has tested the Linux ones.
