# 0014. Desk approvals through a hook that waits for the answer

- Status: proposed
- Date: 2026-12-10
- Feature: desk-approvals

## Context

Feature 9 shows a permission request of a desk session with buttons and gives the tap to Claude
Code. The architecture plan gives this job to a blocking permission hook. The hooks of
[0010](0010-desk-events-through-hooks.md) only report: they send one event and get no answer. The
owner did not take part in the technical planning, so this record is an assumption.

Facts of spike c, measured on 2026-12-05 and 2026-12-10 ([spike notes](../investigations/m0-spikes.md)):

- A permission hook waits next to the dialog of the desk. Its approval runs the action, and its
  refusal stops the action and gives Claude the reason, in the terminal and in a session that runs
  as the desktop app runs its sessions.
- At its time limit the hook gets a termination signal, and the request stays open at the desk.
- The terminal ends the waiting hook when the dialog gets an answer. A desktop-style session does
  not: the hook runs on until it answers or reaches its time limit.
- An answer of the hook after the answer of the desk changes nothing.
- After an approval at the desk, the event for a finished tool fires. After a refusal at the
  desk, nothing fires until the next step or the end of the turn.
- The input of the permission hook has the tool and its input, and no id of the tool call.
- The permission hook also runs in the sessions that tgc starts, next to their own permission
  requests.

## Decision

- `tgc setup` installs, for the permission event, a second form of the hook command: the `hook`
  verb with a word that makes it wait for an answer, and a time limit of one day. It also installs
  a reporting hook for the event after a tool ran. Desk sessions count as on with the hooks of
  0010; approvals count as on only with these two entries.
- The waiting hook asks the driver of attached sessions over the request socket of
  [0013](0013-desk-prompts-through-a-mod.md), and holds the request open until the driver answers
  or the hook ends. It prints the decision that the driver gives, in the format of Claude Code, or
  nothing.
- The driver gives each request of a desk session an id and reports it to the loop as an event
  with no Claude Code terms: the tool and what it wants to do. It answers a request of any other
  session at once with no decision. It tells the loop when a request ends without an answer of
  the loop: the hook is gone, or the time limit of tgc, which is shorter than the limit of the
  hook, passed.
- The loop shows the request with the buttons of feature 1 through the send queue, at the
  priority of a permission request. It gives the tap to the driver. It closes the request with a
  note when the driver reports its end, when the session reports that a tool with the same name
  and the same input finished, when the turn gets its answer or the next prompt comes, when the
  session ends, and when tgc stops.

## Invariants

- A decision reaches Claude Code only from a tap of the owner on the buttons of that request. Why:
  an approval lets Claude act on the Mac with the rights of the owner. Source: user (business
  spec, security). Enforced by: a unit test of the loop that ends a request in each other way and
  sees no decision, and an e2e test that reads the output of the waiting hook.
- The waiting hook always ends with the exit code 0, and it writes nothing when it has no decision
  of the owner. With no daemon, or for a session that is not a desk session with a topic, it ends
  within a short deadline. Why: an exit code or an output can block the action, and a hook that
  waits for nothing delays the owner (business spec, criterion 21). Source: external: Claude Code
  hooks reference. Enforced by: an e2e test that runs the waiting hook with no daemon and for a
  session that is not a desk session.
- A request of a session that tgc started never shows a second message. Source: user (business
  spec, criterion 18). Enforced by: a unit test of the driver with the command lines of each kind.
- A request message goes before each other message and change of its group. Why: one group allows
  about 20 messages and changes in a minute. Source: user (business spec, criterion 6; spike e).
  Enforced by: the unit tests of the send queue.
- When tgc stops or the time limit passes, the waiting hook ends with no decision, so that the
  dialog at the desk stays open. Source: user (business spec, criteria 15 and 20). Enforced by: a
  unit test of the driver.
- A session that runs the hooks of 0010 without the waiting form shows no buttons. Why: its
  permission hook has a short time limit, and buttons that go away after that limit would say that
  the desk answered. Source: user (business spec, criterion 16). Enforced by: a unit test of the
  driver for the reporting form of the permission event.

## Left to code

The word of the waiting form, the path and the format of the request, the two time limits, the
names of the new events and calls, how the loop matches a finished tool to a waiting request, and
whether a request that ended before its message left the send queue still shows.

## Alternatives

- One hook command for the permission event that waits when its input is a permission request: no
  second form, but a session that keeps the old hooks would show buttons for its short time limit
  and then lose them with a wrong note.
- The answer over the socket of the hooks: one path keeps the order of the events, but that socket
  takes one event and closes, so it needs a new format; the request socket has requests that wait
  already.
- No hook after a tool: the buttons of a request that the desk approved would stay until the turn
  ends, and in the desktop app each such request would keep one waiting hook process until then.
- Each next step of the session closes the open requests: no new hook, but a step of a parallel
  tool or of a subagent would close a request that still waits at the desk.
- The mod of 0013 answers the request: the mod interface has no call for permissions.

## Consequences

- The owner must run `tgc setup` again. Sessions that are open then show buttons with no new start,
  because Claude Code reads changed hooks in a running session (manual check, 2026-12-10).
- Each tool call of a desk session starts one more hook process.
- In the desktop app, tgc learns of a refusal at the desk only when Claude continues; until then
  the buttons stay, and a tap on them changes nothing at the desk.
- The rule of 0010 that hooks never return a decision now has one exception.
- Only the manual check tests the real dialog of the terminal and of the desktop app.
