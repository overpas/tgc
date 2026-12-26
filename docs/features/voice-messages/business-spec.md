# Voice messages

## Goal

Before this feature, a voice message in a session topic gets the answer that it does not reach the
session. After it, the owner speaks a prompt on the phone and the session gets the spoken words, as
if the owner typed them. The owner turns this on when they want it, and can also let tgc speak the
answer. Source: user (issue overpas/tgc#3 and the decision board).

## Users and flows

The owner is the only user, as in [feature 1](../session-topic/business-spec.md).

- Turn it on in the setup:
  1. At its end, `tgc setup` asks: `Turn on voice messages? [y/N]`, and says what a yes installs and
     downloads.
  2. After a yes, tgc gets the speech program `whisper.cpp` and a speech model. After a no, or only
     Enter, nothing changes, and tgc names the command that does it later.
- Turn it on or off later: the owner runs `tgc voice on` or `tgc voice off`. `tgc voice` shows if
  voice messages are on, and what is missing.
- Speak a prompt:
  1. The owner sends a voice message in a session topic.
  2. The topic shows the words that tgc heard, as a line from tgc:
     `Heard: Please add a unit test for the download function.`
  3. The session gets those words as its prompt at once, and Claude answers in the topic.
- Hear the answer:
  1. The owner sets `voice-answers` to `on`, with `/settings` in the Main chat or with
     `tgc settings voice-answers on`.
  2. The owner sends a voice message. The final answer of that turn comes as text, and then as a
     voice message.

## Acceptance criteria

Turn it on and off:

1. `tgc setup` asks the question one time. A setup that runs after a yes or a no does not ask again.
   Enter, any answer that is not a yes, and a setup with no person at the terminal all mean no. Why:
   owner decision on the board, engine.
2. Before the answer, tgc names what a yes installs, and the size of the download.
3. After a yes, and with `tgc voice on`, on a Mac with Homebrew, tgc installs `whisper.cpp` with
   Homebrew when it is missing. On Linux, or on a Mac with no Homebrew, tgc installs no program: it
   names each missing program, and the owner runs `tgc voice on` again after the install.
4. tgc downloads the speech model, checks that it is the expected file, and keeps it in its own
   folder. A download that fails or gives another file leaves no model behind, and tgc says why.
5. When a step of the question fails, the setup is still complete, and voice messages stay off.
6. `tgc voice on` when all is there downloads and installs nothing, and says that voice messages are
   on.
7. `tgc voice off` turns voice messages off and deletes the model. It does not remove programs, and
   says so.
8. A running tgc obeys a change of `tgc voice` within a few seconds, with no restart.
9. `tgc update` asks nothing and installs nothing for voice messages. `tgc uninstall` deletes the
   model.

A voice message to a session:

10. With voice messages on, the spoken words of a voice message in a session topic reach that session
    as a prompt. This works for a session that tgc runs and for a desk session. Source: user (issue).
11. The topic shows `Heard: <words>` as a line from tgc before the work of the turn, and the prompt
    needs no tap. A long text shows in full. Why: owner decision on the board, show-text.
12. The language of the speech is found automatically.
13. The words act as a typed message in each state of the session: while Claude works, while Claude
    waits for the answer to a question or the approval of a plan, and in the topic of an ended or a
    paused session. The first prompt of a session gives the topic its name.
14. The words are never a command of tgc or of Claude Code. Why: a word that is heard wrong must not
    stop or close a session.
15. A caption of the voice message goes before the words in the same prompt.
16. The messages of a topic reach the session in the order that the owner sent them, also when a
    text message follows a voice message that is not yet text.
17. After the words are found, or after a failure, tgc keeps no copy of the recording.

Voice messages that do not reach a session:

18. With voice messages off, the answer is `Voice messages are not turned on. Run tgc voice on, on the
    computer.`
19. When there are no words, also in a silent recording, the answer is `I heard no words in the voice
    message. It did not reach the session.`
20. When something else fails, the answer is `The voice message did not reach the session: <reason>.`
    A missing program is named in the reason.
21. A voice message larger than 20 MB gets the answer that a file of that size gets
    ([feature 10](../files-and-images/business-spec.md)).

Voice answers:

22. `voice-answers` is a setting with the values `on` and `off`, and `off` is the default. It works in
    each place where the other settings work. Why: owner decision on the board, voice-answers.
23. With `on`, the final answer of a turn that a voice message started comes as text and then as a
    voice message. A turn that a typed message started gets only text.
24. The voice speaks the language of the voice message of the owner. When the computer has no voice
    for that language, the answer is only text, and a line from tgc says so.
25. The voice leaves out code blocks and tables, and speaks no formatting marks. An answer with
    nothing left to speak gets no voice message.
26. For a long answer, the voice speaks the beginning, up to about two minutes, and ends after a
    whole sentence. The voice message then has the caption `The rest is in the text.`
27. When the voice cannot be made or sent, the text answer still comes, and a line from tgc gives the
    reason.
28. On macOS, voice answers need no further install. On Linux they need the programs `espeak-ng` and
    `ffmpeg`; `tgc voice` names them when they are missing. Why: owner decision on the board,
    linux-answers.

Earlier features stay:

29. An audio clip that is not a voice message stays a file for the session, as in feature 10.

## Scope

- In: the question in the setup, the `tgc voice` command, voice messages in session topics, the
  `voice-answers` setting, macOS and Linux, and the README.
- Out:
  - A tap that confirms the words before the prompt runs.
  - A voice answer to a typed prompt.
  - Voice messages in the Main chat and in the General topic: their answers stay as they are.
  - Round video messages, a choice of the speech model, and a choice of the voice.

## Edge cases and errors

- A word is wrong: the owner sees it in the topic and corrects it with the next message.
- tgc does not run when the owner speaks: as for a text message.
- `voice-answers` is `on` while voice messages are off: the setting has no effect.
- The owner removes a program or the model by hand: criterion 20 for a voice message, criterion 27 for
  an answer.
- The turn ends with no final answer, for example after `/stop`: there is no voice message.

## Security and privacy

- The recording becomes text on the computer of the owner. It goes to no company other than
  Telegram, which carries the message. Source: user (decision board, engine).
- A voice answer is made on the computer and goes to Telegram, as the text answer does.
- While tgc works on a recording or an answer, only the owner of the computer can read the files, and
  tgc deletes them after.
- The words and the recording do not go into the log. Why: a log can end up in a public bug report.
- The download of the model contacts the public host of the model, and sends nothing about the owner.

## Assumptions

- The speech model is the small multilingual model of `whisper.cpp`, about 490 MB. It was the best
  balance of speed and errors in a test with two synthetic sentences on 2026-12-26.
- A computer that cannot read the sound format of Telegram with its own tools needs `ffmpeg`. This is
  each Linux computer, and perhaps an old macOS: only macOS 26 was tested.
- The voice messages of tgc on macOS can lack the wave picture in the Telegram app. The manual check
  on a phone shows this.
- Nobody tested the Linux programs by hand. The build checks them with stand-ins.

## Platforms

macOS and Linux for tgc. Telegram on any device for the owner.

## Design

Decision board: https://claude.ai/artifact/1ibxvEKrej9XQPHq81XBgj. No design artifact: the feature
has no screen of its own, only messages in Telegram and lines in the terminal.

- Voice message: the voice message of the owner, the `Heard:` line, then the work and the answer.
- Voice answer: the text answer, then a voice message.
- Off: the line of criterion 18.
- No words: the line of criterion 19.
