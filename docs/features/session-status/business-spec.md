# Show the status of a session in its topic

## Goal

A topic does not show how its session works: the model, the effort, the mode and the git branch. The
owner has to ask Claude or go to the desk. After this feature, the pinned message at the top of each
session topic shows these values and stays current.

## Users and flows

The owner is the only user, as in [feature 1](../session-topic/business-spec.md).

- A look at the status:
  1. The owner opens the topic of a session. The bar at the top shows, for example,
     `Opus 5.6 · high · Auto · fix-auth`.
  2. The owner taps the bar and sees the whole message.
- A change:
  1. The owner changes the model, the effort or the mode, on the phone or at the desk, or the
     session moves to another branch.
  2. The same pinned message changes. No new message comes.
- A question for the status: the owner sends `/status` in the topic, and the bot answers with the
  current values.

## Acceptance criteria

The status message:

1. Each topic of a session that runs has one status message of the bot, pinned in this topic. This is
   true for a session that tgc starts, for a session in a topic that the owner created, and for a
   session at the desk.
2. The message is one line with the values in this order: model, effort, mode, branch, with ` · `
   between them. Example: `Opus 5.6 · high · Auto · fix-auth`. The branch is last, so that a long
   branch hides no other value in the bar.
3. A value that is not known, or that the session does not have, is left out with its separator. When
   no value is known, the message comes when the first value is known.
4. The model and the mode have the names that `/model` and `/mode` show.
5. The status message and its pin give no notification on the phone.
6. The line "pinned a message" that Telegram adds for this pin goes away.

Changes:

7. After a change of the model, the effort or the mode with a command in the topic, the status message
   shows the new value.
8. A change of the mode by an approved plan shows in the status message.
9. For a session at the desk, a change of the model, the effort or the mode shows at the latest after
   the next answer of Claude.
10. A change of the branch shows within about 10 seconds, also when the owner makes it in a terminal,
    unless the message limit of Telegram delays it.
11. tgc edits the message only when its text changes. A turn that changes no value causes no edit.
12. More changes while an edit waits give one edit with the latest values.
13. An answer, a permission request and a question do not wait behind an edit of the status message.

The command:

14. `/status` in a session topic answers with the same line, for a session that tgc runs and for a
    session at the desk.
15. `/status` in the topic of a paused or an ended session answers with the last known values. It does
    not start the session.
16. When no value is known, `/status` says so.
17. `/status` outside a session topic, and in a topic with no session, gets the answer that the other
    topic commands get there.
18. The command menu of the project groups lists `/status`.

The first message:

19. The first message of a session that tgc starts keeps the folder and the hint to write a message.
    It has no line with the mode and the model.

The life of the message:

20. When a session pauses or ends, the status message stays pinned with the last values.
21. When the session starts again in the same topic, also under tgc after the desk, tgc uses the same
    message.
22. After a restart of tgc, the same message changes. No second status message comes.
23. When the owner unpins the message, tgc does not pin it again. It still edits it.
24. When the owner deletes the message, tgc makes no new one. `/status` still answers.
25. A session that ran before the update to this feature gets its status message when tgc runs it or
    follows it again. An ended session gets none until it starts again.

## Scope

- In: the pinned status message, its edits, `/status`, the shorter first message, and the README text.
- Out:
  - The context use and the cost.
  - The branch in the topic name.
  - A status for the assistant of the Main chat.
  - A change of the model, the effort or the mode of a desk session from the phone.

## Edge cases and errors

- The folder is not in a git repository: there is no branch in the status.
- The repository has no current branch, for example in the middle of a rebase: the status shows the
  short id of the commit.
- The session works in a git worktree: the status shows the branch of that worktree.
- The model has no effort setting: there is no effort in the status.
- A desk session that has no answer of Claude yet: the model and the effort can be missing until the
  first answer.
- The pin fails, or the "pinned a message" line cannot be deleted: the status message still works, and
  tgc writes the problem to its log.
- Many sessions start at once: the status messages wait for the message limit of the group.

## Security and privacy

- The name of the branch goes to Telegram, as the folder and the replies of the session do.
- tgc only reads the git data of the project. It never changes it.

## Assumptions

- Telegram tells the bot about the "pinned a message" line of its own pin, so that tgc can delete it.
  A test of 2026-12-06 showed this for new topics of the bot, not for pins. The manual check must
  confirm it on real Telegram.

## Platforms

macOS and Linux for tgc. Telegram on any device for the owner.

## Design

Decision board: https://claude.ai/artifact/A69PdKscKM7EMte3Skgz9g. No design artifact: the feature has
no screen of its own, only messages in Telegram.

- Pinned bar: the start of the status line. A long branch is cut at the end.
- Status message: the whole line.
- Answer to `/status`: the same line, or that no value is known yet.
- First message of a session that tgc starts: the folder and the hint.
