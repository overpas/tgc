# Start a session by creating a topic

## Goal

The owner creates a topic in a project group in Telegram, but tgc refuses it, and `/new` in it makes
a second topic, so the first one stays empty. After this feature, a topic that the owner creates in
a project group is a session of that project at once, with no command.

## Users and flows

The owner is the only user, as in [feature 1](../session-topic/business-spec.md).

- A new topic:
  1. The owner creates a topic in the group of a project and gives it a name.
  2. A session starts in the folder of the project, in this topic. The topic shows the first message
     of a new session and its [pinned status](../session-status/business-spec.md).
  3. The owner writes the first prompt. Claude answers in the topic, and the topic keeps its name.
- A topic that has no session, for example one that is older than this feature:
  1. The owner writes a message in the topic, or sends `/new` in it.
  2. The session starts in this topic. The message is its first prompt.

## Acceptance criteria

A topic that the owner creates:

1. When the owner creates a topic in a project group, a session starts in the folder of that project,
   in this topic, with no message or tap of the owner. Why: the owner chose this on the decision
   board.
2. The topic shows the status line that a session from `/new` shows, and no other message. The
   answer "This session is not running" does not come.
3. The topic keeps the name that the owner gave it, also after the first prompt. `/list` shows the
   session with this name.
4. When the owner creates a topic while tgc does not run, the session starts at the next start of
   tgc, if Telegram still delivers the event.

A topic of a project group that has no session:

5. A text message in the topic starts a session in it. The topic shows the status line, and the
   message is the first prompt.
6. A photo, a file or an album in the topic does the same, and the first prompt has the path of each
   file, as in [files and images](../files-and-images/business-spec.md). An album starts one session.
   A voice message does the same, and the first prompt has its words, when
   [voice messages](../voice-messages/business-spec.md) are on. A file or a voice message that tgc
   refuses before the download starts no session.
7. `/new` in the topic starts a session in it. The topic shows the status line. No other topic
   appears.
8. The topic keeps its name. A closed topic opens again when its session starts.
9. `/stop`, `/mode`, `/model`, `/effort`, `/desk` and `/close` in the topic start no session. The
   answer says that the topic has no session and that a message starts one.
10. A message with no text and no file, such as a sticker, starts no session and gets the answer that
    only text and files reach the session. A change of the topic by the owner, such as a new name,
    starts no session and gets no answer.

When the session cannot start:

11. The topic stays open and shows the reason, for example that the folder of the project no longer
    exists, and that a message in the topic tries again.
12. When a message of the owner caused the start, the note also says that the message did not reach a
    session.

After the start:

13. The session acts as a session from `/new` in each way. When it ends, its topic closes, and tgc
    deletes the topic after the time in `keep-days`. Why: the owner chose the same end for all
    session topics on the decision board.

What stays as it is:

14. A topic holds at most one session. In a topic that has a session, also a paused, an ended or a
    desk session, a message acts as before, and `/new` makes a new topic.
15. `/new` in the Main chat and in the General topic of a project group makes a new topic.
16. A topic that tgc makes gets no second session.
17. In a group that is not a project group, tgc does nothing when the owner creates a topic or writes
    in it.
18. A topic or a message of another person starts no session and gets no answer.

## Scope

- In: the start of a session from a topic that the owner creates, from a message and from `/new` in a
  topic with no session, for project groups; the notes for a failed start; the README text.
- Out:
  - A choice of the project in a group that is not a project group.
  - A new name in `/list` when the owner changes the name of a topic later.
  - The answers that tgc now gives to a change of a topic that has a session.

## Edge cases and errors

- The owner creates a topic and sends `/new` in it: the topic already has a session, so `/new` makes a
  second topic, as criterion 14 says.
- The owner writes a message before the status line shows: the message is the first prompt of the
  session of this topic, and no second session starts.
- The owner creates more than one topic quickly: each gets its own session.
- The owner deletes the new topic at once: tgc stops the session and forgets it when it finds out, as
  for each session topic.
- tgc stops before the first prompt: the session pauses, and the next message continues it, as for a
  session from `/new`.
- tgc no longer knows the session of an old topic: a message there starts a new session with none of
  the old conversation. The status line shows that the session is new.

## Security and privacy

- Only the owner can start a session, as in feature 1.
- The state file holds the name that the owner gave the topic, as it holds the names of other session
  topics.

## Assumptions

- Telegram tells the bot when the owner creates a topic in a project group, with the topic and its
  name. The issue describes this event. The manual check must confirm it on real Telegram.
- When tgc does not know the name of an older topic, `/list` shows the first words of the first
  message. The topic itself keeps its name.

## Platforms

macOS and Linux for tgc. Telegram on any device for the owner.

## Design

Decision board: https://claude.ai/artifact/Pa7TnaeCEwz4fHyLRZGqXR. No design artifact: the feature
has no screen of its own, only messages in Telegram.

- New topic: the status line of a session.
- Topic with no session, after a command that needs a session: there is no session here, and a message
  starts one.
- Failed start: the reason, that the message did not reach a session if there was one, and that a
  message tries again.
