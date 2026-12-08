# See desk sessions in Telegram: technical design

## Constraints and invariants

- `tgc hook` always ends with the exit code 0, writes nothing to its output, returns no decision,
  and ends within a short deadline. Why: Claude Code adds the output of some hooks to the
  conversation and waits for each hook. Source: external: Claude Code hooks reference
  ([0010](../../decisions/0010-desk-events-through-hooks.md)). Enforced by: an e2e test that runs
  the hook with no daemon and with a daemon.
- Only programs of the owner can give events to tgc. Source: user (business spec, security).
  Enforced by: a unit test that checks the access mode of the socket.
- The events of one session reach the loop in the order of the hooks. Source: user (business
  spec, criteria 14 to 17). Enforced by: a unit test of the socket server.
- tgc never stops, and never sends a signal to, the process of a desk session, also in the
  recovery after a crash. Why: the owner works in it. Source: user (business spec, security).
  Enforced by: a unit test of the recovery with a desk record whose process lives.
- The account posts only the text of desk prompts, only into topics of groups that tgc made, and
  the bot ignores the updates of those messages. Source: user (decision board, prompt-sender;
  [0009](../../decisions/0009-desk-prompts-from-the-account.md)). Enforced by: an e2e test that
  sends the update of a mirrored prompt into a desk topic and sees no answer.
- The setup keeps each hook of other tools and adds no second copy; uninstall removes only the
  hooks of tgc. Source: user (business spec, criteria 1 and 4). Enforced by: an e2e test of setup
  and uninstall on a settings file with a hook of another tool.
- tgc changes the Claude Code settings only in setup and uninstall. Source: user (decision board,
  hooks-install). Enforced by: an e2e test in which tgc starts with no hooks, says that desk
  sessions are off, and leaves the settings file as it was.
- A `claude -p` run writes a live-session record with the same kind and entry point as the
  session that started it, and with no desktop session id; desktop sessions run with the
  stream-json flags and no print flag. So the kind in the record does not tell a desk session from
  a one-shot run, and the command line with the desktop session id does. Source: measured:
  2026-12-08 (a `claude -p` run with a recording hook, and the command lines of live desktop
  sessions). Enforced by: a unit test of the driver with the command lines of each kind.
- Desk messages, changes and renames go through the send queue of their group, under its limit of
  20 in each minute; a final answer never waits for a change of a progress message. Why: Telegram
  makes a bot wait after about 20 messages and changes in a minute for one group. Source: user
  (business spec, criterion 30; feature 4). Enforced by: the unit tests of the send queue.
- A live desk session that has a conversation file gets its topic at once, also an idle session and
  one that runs when tgc starts; a process with no conversation file gets none. Source: user
  (business spec, criteria 5 to 9; decision board, topic-start;
  [0012](../../decisions/0012-desk-sessions-from-the-live-records.md)). Enforced by: unit tests of
  the driver list and of the loop, and an e2e test that starts tgc with a live record and a
  conversation file.
- A first sync of many sessions makes the topics through the send queue of each group and waits
  when Telegram asks it to. Why: Telegram allows about 23 new topics in 30 seconds and then makes
  the bot wait about 35 seconds. Source: user (business spec, criterion 31; spike e). Enforced by:
  a unit test of the send queue with a wait answer during topic creation.
- Only the driver of attached sessions reads the hook payloads, the live-session records, the
  conversation files and the settings of Claude Code. Source: user ([0004](../../decisions/0004-package-layout.md)). Enforced
  by: none.

## Approach

- Setup, uninstall, start and status use the driver of attached sessions to add, remove and check
  the hooks of tgc in the user settings of Claude Code
  ([0010](../../decisions/0010-desk-events-through-hooks.md)).
- The `hook` verb forwards each hook event to a Unix socket in the folder of tgc. The daemon
  listens there while it runs, and gives each event to the driver, which turns it into an event
  with no Claude Code terms and a session key, or drops it when the session is not a desk session.
- The reconcile loop keeps desk sessions next to the sessions that it starts, as records with the
  desk mark ([0011](../../decisions/0011-desk-sessions-in-the-state.md)). At the first prompt, or
  when the list of live sessions shows a desk session with a conversation and no topic
  ([0012](../../decisions/0012-desk-sessions-from-the-live-records.md)), it makes the group (as
  `/new` does) and the topic. A topic from the list starts with the "Followed from now" message.
  The loop posts each prompt through the account
  ([0009](../../decisions/0009-desk-prompts-from-the-account.md)). A step with no open turn starts
  a turn with no prompt. Steps, notes, waits and answers
  use the progress message and the final answer of feature 2.
- The topic closes at the end event, or when the timer of the loop finds the process gone; the
  next prompt of the same key, or the list when it shows the session live again, reopens it. The deletion of feature 4 then applies.
- At a stop the loop marks the progress message of a running desk turn and keeps the topic open.
  At the next start it does the same for a crash, and closes the topics of desk sessions whose
  process is gone.
- The project of a desk session is the main folder of the git repository that holds its folder,
  found by a walk up to the nearest git entry, else the folder itself.

## Left to code

- The texts of notes other than the texts that the spec names.
- The list of events, the hook timeout, the deadline of the hook, the format on the socket, and the
  size limit of an event.
- The period of the check for gone processes, and the period of the list of live sessions.
- How the loop tells a new session whose first prompt comes now from a session with earlier work,
  so that only the second gets the "Followed from now" message.
- How the driver reads names, and when it renames: the loop renames the topic when the name in the
  live-session record changes and its source is not derived.
- The new bot calls: reopen a topic, and a rename through the send queue.

## Assumptions

- The desktop app fires the hooks of the user settings for its sessions, also the hooks for the
  text on screen and for a permission prompt. Only the manual check tests it; with no text hook,
  the progress message has no note.
- The end event does not fire when the desktop app stops the process; the timer finds it.
- A desk session that continues a session of tgc keeps the same session id.
- The parent of the hook command is the Claude Code process, or a shell whose parent is.

## Decisions

- [0009. Desk prompts from the account of the owner](../../decisions/0009-desk-prompts-from-the-account.md)
- [0010. Desk events through Claude Code hooks and a local socket](../../decisions/0010-desk-events-through-hooks.md)
- [0011. Desk sessions in the state file](../../decisions/0011-desk-sessions-in-the-state.md)
- [0012. Desk sessions found from the live-session records](../../decisions/0012-desk-sessions-from-the-live-records.md)

## Risks

- The hook payloads, the live-session records, the place of the conversation files and the
  desktop session id are not documented in full and can change with an update of Claude Code.
- At the first start with many live sessions, the account makes several groups in a row; Telegram
  can make it wait.
- The account sends a message for each desk prompt; Telegram can treat a burst as flooding.
- The path of the socket must stay under the macOS limit, because a longer path cannot be bound;
  a very long home folder disables desk sessions.
