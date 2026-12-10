# Approve for a desk session from the phone: technical design

## Constraints and invariants

- A decision reaches Claude Code only from a tap of the owner on the buttons of that request.
  Source: user (business spec, security;
  [0014](../../decisions/0014-desk-approvals-through-a-waiting-hook.md)). Enforced by: a unit test
  of the loop and an e2e test that reads the output of the waiting hook.
- The waiting hook always ends with the exit code 0, writes nothing without a decision of the
  owner, and ends within a short deadline with no daemon or for a session that gets no buttons.
  Source: external: Claude Code hooks reference (0014). Enforced by: an e2e test of the waiting
  hook.
- The reporting hooks keep the rules of
  [0010](../../decisions/0010-desk-events-through-hooks.md): exit code 0, no output, a short
  deadline. Source: external: Claude Code hooks reference. Enforced by: the e2e test of the hook
  verb.
- The first answer wins, and an answer of the hook after the answer of the desk changes nothing.
  Source: measured: 2026-12-10. Enforced by: none; Claude Code holds this rule, and the manual
  check covers it.
- A request message goes at the priority of a permission request in the send queue of its group.
  Source: user (business spec, criterion 6; spike e). Enforced by: the unit tests of the send
  queue.
- A request of a session that tgc started, of a one-shot run, or of a session with no topic gets
  no decision and no message from this feature. Source: user (business spec, criterion 18).
  Enforced by: a unit test of the driver and a unit test of the loop.
- The setup keeps each hook of other tools and adds no second copy; uninstall removes each hook of
  tgc in both forms. Source: user (business spec, criteria 1 and 4). Enforced by: the e2e test of
  setup and uninstall.
- Desk sessions stay on when only the hooks of this feature are missing. Source: user (business
  spec, criterion 3). Enforced by: an e2e test that starts tgc with the hooks of feature 7 only.
- Code outside the session driver uses no Claude Code terms. Source: user
  ([0004](../../decisions/0004-package-layout.md)). Enforced by: review.
- No test runs the real Claude Code. Source: user (code conventions, testing). Enforced by:
  review.

## Approach

The decisions are in [0014](../../decisions/0014-desk-approvals-through-a-waiting-hook.md).
Features 7 and 8 already have the hook socket, the request socket, the driver of attached sessions
and the desk tracker of the loop.

- Setup, uninstall, start and status: the two forms of the hook command in the user settings, the
  check for the hooks of this feature apart from the check for desk sessions, and the two new
  lines of text.
- The `hook` verb: a waiting form that sends the request, waits, and prints the decision.
- The driver of attached sessions: the waiting requests with their ids, the answer and the release
  of a request, the time limit, the end of a request when its hook is gone, the decision in the
  format of Claude Code, and the event for a finished tool.
- The loop: the request message with the buttons of feature 1, the tap, the notes for each end of
  a request, the "Waits for you" state of the progress message and of `/list`, and the return to
  "Working".
- The e2e tests play Claude Code with the `hook` verb, as the tests of feature 7 do: a waiting
  hook process stands in for the dialog, and its end stands in for an answer at the desk.

## Left to code

The word of the waiting form, the request format, the names, the time limits below one day, the
match of a finished tool to a request, and the place of the new progress label.

## Assumptions

- The desktop app runs the permission hook and the hook for a finished tool of the user settings,
  as a session with the same flags does (measured 2026-12-10 for such a session, not for the app).
- An approval at the dialog of the terminal ends the waiting hook as a cancel does.
- Claude Code reads its hooks when a session starts.

## Decisions

- [0014. Desk approvals through a hook that waits for the answer](../../decisions/0014-desk-approvals-through-a-waiting-hook.md)

## Risks

- The permission hook, its input and its answer format belong to Claude Code and can change with
  an update; only the manual check tests them.
- In the desktop app the buttons of a request that the desk refused stay until Claude continues.
- A waiting hook process stays for each open request; a session with many open requests holds as
  many processes.
- A finished tool is matched to a request by its name and input; two equal requests that wait at
  the same time can close in the wrong order, with the same note.
