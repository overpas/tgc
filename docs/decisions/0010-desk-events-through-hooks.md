# 0010. Desk events through Claude Code hooks and a local socket

- Status: proposed
- Date: 2026-12-08
- Feature: desk-sessions

## Context

Feature 7 shows the sessions that the owner starts at the desk. The architecture plan names the
parts: `tgc hook`, which Claude Code hooks call, a socket of the daemon, and a driver of attached
sessions. The owner did not take part in the technical planning, so this record is an assumption.

Facts measured on 2026-12-08 with Claude Code 2.1.337:

- Each hook gets one JSON object on its input with the session id, the folder, the name of the
  event and the data of the event: the prompt, the tool and its input, the text that shows on
  screen, the last answer at the stop, and the reason of the end.
- The parent of the hook command is the Claude Code process. Its live-session record carries the
  session id, the name of the session and its source, and, for a desktop session, the id of the
  session in the desktop app.
- A `claude -p` run started from a desktop session wrote a live-session record with the same kind
  and entry point as the desktop sessions, and with no desktop session id.
- The processes of desktop sessions run with the stream-json flags and with no print flag; the
  sessions of tgc run with the print flag.

## Decision

- `tgc setup` adds one command hook for each event that the feature needs to the user settings of
  Claude Code. Each hook runs the same command: the tgc executable with the verb `hook`.
  `tgc uninstall` removes these entries.
- `tgc hook` sends its input and the id of its parent process to a Unix socket in the folder of
  tgc, and ends. It ends at once when nothing listens.
- The hooks run in sync, so that the events of one session reach the daemon in their order.
- The driver of attached sessions turns hook events into events with no Claude Code terms: prompt,
  step, note, waiting, answer and end. It finds the session by the live-session record of the
  Claude Code process.
- A session is a desk session when it has a desktop session id, or when its process runs with no
  print flag and no stream-json flag. Its key is the desktop session id when there is one, else the
  session id.
- A session ends at its end event, or when the loop finds that its process is gone.

## Invariants

- `tgc hook` always ends with the exit code 0, writes nothing to its output, and ends within a
  short deadline when the daemon does not answer. The one exception is the hook that waits for an
  answer to a permission request
  ([0014](0014-desk-approvals-through-a-waiting-hook.md)). Why: Claude Code adds the output of some hooks to
  the conversation, an exit code 2 blocks the action, and a slow hook delays the owner (business
  spec, criterion 26). Source: external: Claude Code hooks reference. Enforced by: an e2e test that
  runs the hook with no daemon and with a daemon, and checks the exit code, the output and the
  time.
- The hooks of tgc never return a decision, except the answer that the owner tapped for a
  permission request ([0014](0014-desk-approvals-through-a-waiting-hook.md)). Why: they only report
  the work of Claude Code (business spec, security). Source: user. Enforced by: the same e2e test.
- Only programs of the owner can give events to tgc. Why: a desk event makes the account post a
  message. Source: user (business spec, security). Enforced by: a unit test that checks the access
  mode of the socket.
- The events of one session reach the loop in the order in which Claude Code ran the hooks. Why:
  a step after the answer, or an answer before the prompt, breaks the topic. Source: user
  (business spec, criteria 14 to 17). Enforced by: a unit test of the socket server with events
  that come one after another.
- The settings keep each hook of other tools, and a second setup adds no second copy. Source: user
  (business spec, criteria 1 and 4). Enforced by: an e2e test of setup and uninstall on a settings
  file with a hook of another tool.
- One-shot runs and the sessions of tgc never get a desk topic. Why: scripts start one-shot runs,
  and the sessions of tgc have their topic already. Source: user (business spec, criterion 7). Enforced by: a unit test of the driver with the command lines of each kind.
- tgc never stops, and never sends a signal to, the process of a desk session. Why: the owner works
  in it. Source: user (business spec, security). Enforced by: a unit test of the recovery at start
  with a desk record whose process lives.

## Left to code

The list of events, the hook timeout in the settings, the deadline of the hook, the format on the
socket, the size limit of one event, the period of the check for gone processes, and how the
driver finds the Claude Code process when a shell stands between it and the hook.

## Alternatives

- Async hooks: no wait for the owner at all, but the order of the events is lost.
- Files in a spool folder that the daemon reads: no socket, but a poll delay, and files stay
  behind when tgc does not run.
- The mod of the architecture plan for the output too: the mod is for the input of feature 8, and
  hooks give the output with no JavaScript.
- The process list of Claude Code (`claude agents --json`) for the end of a session: one more
  undocumented format; the live-session records and the process ids are enough.

## Consequences

- Each hook starts the tgc executable; a session pays a few milliseconds for each tool call.
- When the owner moves the tgc executable, the hooks call a missing file and do nothing until the
  next setup.
- The hook payloads and the live-session records are not documented in full and can change with
  an update of Claude Code.
- The socket path must stay under the limit of macOS for socket paths, because a longer path
  cannot be bound; the tests use a short temporary home folder for this reason.
