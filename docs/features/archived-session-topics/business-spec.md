# Delete the topic of an archived session

## Goal

The owner archives a session at the desk when its work is done, and its topic then has no more use.
Without this feature, the topic stays for the days of `keep-days`. With it, the archive deletes the
topic and the files that the session received from Telegram.

## Users and flows

The owner is the only user, as in [feature 1](../session-topic/business-spec.md).

- Archive a session that ended:
  1. The owner archives the session at the desk.
  2. Its topic disappears from the group of the project, and its received files disappear from the
     computer.
- Archive a session that still runs:
  1. The owner archives the session at the desk. The Claude desktop app ends its own session; a
     session in a terminal continues to run.
  2. The topic stays while the session runs. When the session ends, the topic disappears.
- Bring a session back:
  1. The owner takes the session out of the archive and continues it at the desk.
  2. The session gets a new topic that starts with "Followed from now. The earlier work is at the
     desk."

## Acceptance criteria

1. When the owner archives an ended session at the desk, tgc deletes its topic within one minute,
   before the day that `keep-days` gives.
2. With the topic, tgc deletes the files that the session received from Telegram, as it does after
   `keep-days`.
3. The topic of an archived session stays while the session runs. When the session ends and is still
   archived, tgc deletes the topic within one minute. Why: work that runs still needs its topic (owner
   decision on the board).
4. With `keep-days: never`, an archive deletes no topic and no file. Why: a deleted topic cannot be
   restored, so the setting that says never must hold (owner decision on the board).
5. An archive from before the first start of tgc with this feature does not delete a topic early. That
   topic goes after `keep-days`. Why: the update itself must delete nothing (owner decision on the
   board).
6. When the owner archives a session while tgc does not run, tgc deletes the topic after its next
   start.
7. When a session whose topic was deleted by an archive runs at the desk again, it gets a new topic
   at once (owner decision on the board).
8. A session that the owner takes out of the archive before tgc deletes the topic keeps its topic.
9. A session that gets a prompt after its archive is not archived any more: its topic stays until
   `keep-days`, or until the owner archives the session again.
10. An ended session that is not archived keeps its topic until `keep-days`, as before.
11. The deleted session is not in `/list` any more.

## Scope

- In: sessions that ran at the desk, in the terminal or in the Claude desktop app, and sessions that
  tgc ran, when the owner archives them at the desk. The README text on the deletion of topics.
- Out:
  - An archive command in Telegram.
  - An archive of the session at the desk when the owner deletes its topic.
  - A new setting for this behavior.
  - A way to restore a deleted topic.

## Edge cases and errors

- The desktop app archives a session by itself, for example after its pull request closes: this counts
  as an archive, because tgc cannot see who archived it.
- tgc cannot read an archive mark, or the mark has no date: the session counts as not archived, and
  its topic goes after `keep-days`.
- An update of Claude changes how it marks an archive: no topic goes early, and `keep-days` applies.
- A paused session of tgc is archived: it does not run, so its topic goes as for an ended session.
- The owner opens the session at the desk from Telegram at the same time: the topic stays while the
  window opens.
- Telegram refuses the deletion: tgc tries again later, as it does after `keep-days`.
- The owner changes `keep-days` from `never` to a number: the topics of the sessions that the
  owner archived since the update go then.

## Security and privacy

- tgc reads only the archive state of sessions that it has a topic for. It changes nothing in the
  files of Claude Code or of the desktop app.
- The deletion removes only the received files of that topic, never the other files of the project or
  the conversation of the session.

## Assumptions

- Claude Code and the desktop app keep the archive state on the computer in files with no documented
  format.
- The Claude desktop app on Linux, where it exists, marks an archive in the same way.

## Platforms

macOS and Linux for tgc, with Claude Code in the terminal and in the Claude desktop app. Telegram on
any device for the owner.

## Design

Decision board: https://claude.ai/artifact/8vuB98YiweirKZQPeawhJ5. No design artifact: the feature has
no screen and no new message in Telegram.
