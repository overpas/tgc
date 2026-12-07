# Many sessions and their end: technical design

## Constraints and invariants

- Two processes never continue the same session id at the same time. Why: the record of the
  conversation breaks. Source: external: Claude Code (architecture plan, verified facts). Enforced
  by: an e2e test in which a live-session record of Claude Code names the paused session, and the
  message in its topic gets the desk note and starts no process.
- tgc stops only a process that it started for one of its own sessions, and only while the
  command line of that process names the session id. Why: after a crash a process id can belong
  to another program, and tgc must never stop a session of the desk. Source: user (business spec,
  security). Enforced by: a unit test of the driver with a process whose command line names
  another id.
- A permission request, a question and a final answer never wait for a change of a progress
  message; messages and their changes stay at most 20 per minute for each group. Source: user
  (business spec, criteria 23 to 25; feature 2). Enforced by: the unit tests of the send queue.
- A topic deletion goes through the send queue of its group, after the messages that wait for
  that topic, and obeys each wait of Telegram; it does not count in the 20 per minute. Why:
  Telegram deleted 28 topics in 33 seconds with no wait. Source: measured: 2026-12-06 (spike e).
  Enforced by: a unit test of the send queue.
- tgc finds a paused topic that the owner deleted by hand with a probe: a message to the topic
  that replies to a message id that cannot exist (2147480000), with no permission to send without
  the reply. A deleted topic answers "message thread not found"; a live topic answers "message to
  be replied not found" and gets no message. Why: a paused session sends nothing, and Telegram does
  not tell a bot that a topic is gone. A topic rename with no fields, a chat action and an unpin of
  all topic messages each answer "ok" for a deleted topic, and a reply to the message id 0 posts
  the message. Source: measured: 2026-12-07 (the test bot in the group of spike e, a topic that the
  bot made and deleted). Enforced by: the fake bot of the e2e tests answers "ok" to those three
  calls for a deleted topic and posts a reply to the message id 0, so the e2e test of a paused
  topic deleted by hand fails for each other probe.
- A refused probe does not count in the 20 per minute of a group. Source: measured: 2026-12-07
  (30 probes in 33 seconds got no wait, and 3 messages right after them were sent). Enforced by:
  none.
- A hang-up signal stops tgc as an interrupt does. Why: a closed terminal window must pause the
  sessions. Source: user (decision board, restart). Enforced by: an e2e test that sends the
  hang-up signal.
- Only the driver of sessions reads the files of Claude Code and knows its flags. Source: user
  ([0004](../../decisions/0004-package-layout.md)). Enforced by: none.

## Approach

- The state keeps a record of each session ([0006](../../decisions/0006-sessions-in-the-state.md)).
  The reconcile loop writes it at the start, the end and the pause of a session, when the first
  progress message of a turn gets its id, and when a topic is deleted.
- A stop pauses each open session: the turn ends as Stopped, waiting requests close with "Not
  answered: tgc stopped.", the topic gets the pause note and stays open. At the next start, each
  record that is still open (a crash) gets the same treatment, after the driver stops a leftover
  process of that session.
- A message in a paused topic asks the driver to continue the session by its id, after the driver
  checks the live-session records of Claude Code for that id.
- A timer of the loop, and the start of tgc, find the ended sessions whose time is over and queue
  the deletion of their topics. A topic that Telegram no longer knows counts as deleted.
- `/list` and `/new` read the records and the live state of the loop: the group of a chat gives
  the project, and the pending requests of a session give "Waits for you".
- The settings reader takes the line `keep days`.

## Left to code

- The texts of the notes, as long as they carry what the spec names.
- The period of the deletion timer, the format of times and days, and the edit of a progress
  message after a crash (its steps are not in the state).
- How the send queue reports the id of a progress message to the loop.

## Assumptions

- `claude -p` with the resume flag and the stream-json formats continues a session with its
  conversation, as the desk command `claude --resume` does. Only the manual check tests it.
- A desk session that continues a session id shows that id in the live-session records of Claude
  Code. Only the manual check tests it.
- A process of a session whose parent died ends at the end of its input, so the leftover process
  is rare; tgc still checks for it.

## Decisions

- [0006. Sessions in the state file, version 2](../../decisions/0006-sessions-in-the-state.md)

## Risks

- The live-session records and the resume flag of Claude Code are not documented and can change
  with an update of Claude Code.
- A stop with many sessions in one group can need more than the shutdown time to send each pause
  note under the limit of the group; the next start then sends the rest as after a crash.
- A topic that the owner deleted by hand while its session runs is found only when a send to it
  fails.
- The probe rests on the order of two checks of the Bot API server; a change of that order would
  post a message in each paused topic. Only a new measurement finds that.
