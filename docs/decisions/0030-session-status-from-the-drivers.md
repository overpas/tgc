# 0030. The status of a session from its driver, kept in the state

- Status: proposed
- Date: 2026-12-27
- Feature: session-status

## Context

Each session topic gets a pinned message with the model, the effort, the mode and the git branch of its
session ([business spec](../features/session-status/business-spec.md)). tgc knows the first three for a
session that it runs. For a desk session it needs a source. The owner did not take part in the technical
planning, so this record is an assumption.

Facts, measured on 2026-12-27 with Claude Code 2.1.358:

- The hook events before a tool, after a tool and at the stop have the model, the effort and the
  permission mode. The event of a prompt has the mode only. The event of the text on screen and the
  event of the end have none of them. This was a `claude -p` run with a recording hook.
- In the conversation file, each answer of Claude has the model and the effort. In 40 files, the last
  one was at most 169 KB from the end of the file.
- The mode has a record of its own in the files of terminal sessions. The files of sessions of the
  desktop app had none, and some had no mode in any record.
- For 7 live sessions, 4 of them in a git worktree, the folder in the live-session record was the last
  folder of the conversation.

From the documentation of Claude Code, not measured: an event of a subagent has the model of the
subagent and an agent id, and no hook event tells a change of the branch.

## Decision

- Each driver gives the status of its sessions to the loop with no Claude Code terms. The driver of
  attached sessions takes it from the hook events. For a session that it sees for the first time, it
  reads the end of the conversation file one time for the starting values.
- The branch comes from the git files of the folder in the live-session record, for both session kinds.
  tgc reads them on the period of the list of live sessions and starts no git program.
- The record of a session in the state keeps the id of the status message, the text that Telegram shows
  and the last known values, as an optional field. The state stays at version 2.
- An edit of the status message has the priority of a progress change in the send queue, and only the
  latest text waits.
- The bot deletes the "pinned a message" line when the line is of the bot itself and names a status
  message of tgc.

## Invariants

- An event of a subagent never changes the status. Why: it has the model of the subagent. Source:
  external: Claude Code hooks reference. Enforced by: a unit test of the driver of attached sessions.
- A model with no effort removes the effort of the model before it. Source: user (business spec,
  criterion 3). Enforced by: a unit test of the driver of attached sessions.
- A value that is unknown after a restart of tgc keeps its last known value. Why: the mode of a session
  of the desktop app is unknown until its next event. Source: user (business spec, criterion 22).
  Enforced by: a unit test of the loop.
- A topic gets at most one status message, and tgc pins it one time. Source: user (business spec,
  criteria 22 to 24). Enforced by: unit tests of the loop.
- An edit of the status never delays an answer or a request. Source: user (business spec, criterion 13).
  Enforced by: a unit test of the send queue.
- tgc never writes to the git files of a project. Source: user (business spec, security). Enforced by:
  none.
- A state file with no status field loads with no loss. Why: an owner who updates tgc keeps the
  sessions. Source: user ([0006](0006-sessions-in-the-state.md)). Enforced by: a unit test of the state
  store.

## Left to code

The names, how much of the end of the file the driver reads, and how it makes the name of a model from
its id.

## Alternatives

- The conversation file as the only source: one source, but a session of the desktop app can have no
  mode there.
- The hook events as the only source: no undocumented file, but the status of an idle session shows only
  the branch until its next turn.
- The branch from the conversation file: it is as old as the last record, so a switch in a terminal does
  not show.
- The git program for the branch: it knows each layout of a repository, but it starts one process for
  each session on each period.
- The status in memory only: a restart of tgc then makes a second message or loses the values.

## Consequences

- An older Claude Code that gives no model or effort in its hook events leaves the starting values in
  the status.
- A repository with an unusual storage of its references can show no branch.
- A crash of tgc between the sending of the first status message and the save of its id gives a second
  status message at the next start.
- An older tgc that writes the state file drops the status, so the next newer tgc makes a new message.
