# 0018. Desk questions and plans through the waiting hook

- Status: proposed
- Date: 2026-12-15
- Feature: desk-questions-plans

## Context

The feature shows a question with options and a plan of a desk session with the buttons of feature
3 and gives the answer of the owner to Claude Code. [0014](0014-desk-approvals-through-a-waiting-hook.md)
answers permission requests through a waiting permission hook and leaves questions and plans at the
desk. The owner did not take part in the technical planning, so this record is an assumption.

Facts measured on 2026-12-15 with Claude Code in the terminal and in a session that runs as the
desktop app runs its sessions, no Telegram ([measurement](../investigations/m0-spikes.md)):

- The waiting permission hook runs for a question and for a plan. The input of a question has its
  questions and options; the input of a plan has the plan text, or nothing when Claude wrote no
  plan file.
- An approval with the input and the answers keyed by the question text answers a question. An
  approval with the input approves a plan; an approval with no input is ignored when the input is
  empty. After the approval the session goes back to the mode that it had before Plan.
- A refusal with a message keeps Claude in Plan. A message with no context reads to Claude as a
  tool error, and Claude did not follow it when it did the work; with the wording that Claude Code
  uses for a refusal at the desk, it followed it.
- An answer or an approval at the desk does not end the waiting hook. The event after the tool
  fires: for a question its input has the answers, for a plan its input is empty and the event has
  the mode after the approval.
- A refusal of a plan at the dialog of the terminal ends the waiting hook.
- A tool of the main agent in the same message as a question can run while the question waits
  (measured 2026-12-16).

## Decision

- The driver of attached sessions no longer keeps questions and plans at the desk. It reports them
  to the loop as their own kinds of request, with the questions or the plan text, through the
  waiting hook and the request socket of 0014.
- The driver answers a question with an approval that carries the input and the answers, and
  approves a plan with an approval that carries the input. It refuses a plan with a message in the
  wording of a refusal at the desk. "Keep planning" also asks Claude Code to stop the turn.
- The loop shows them with the question and plan messages of feature 3 for the topic of the desk
  session, and takes a tap or a text message of the owner in that topic as the answer.
- The loop learns of an answer at the desk from the event after the tool. It matches a question by
  its question texts and a plan by the tool, because their inputs in that event differ from the
  inputs of the request. It shows the answers of a question and the mode after an approval. The
  mode after an approval from the phone comes from the same event.
- When a question or a plan ends at the desk with no answer that tgc can read (the hook is gone,
  the next question or plan comes, the next prompt comes, the turn ends), the loop shows "Closed at
  the desk with no answer." or "Not approved at the desk." A tool step does not close it.

## Invariants

- An answer reaches Claude Code only from a tap of the owner on the buttons of that question or
  plan, or from a text message of the owner in the topic of that session while it waits. Why: an
  approval lets Claude act on the Mac with the rights of the owner. Source: user (business spec,
  security; 0014). Enforced by: a unit test of the loop that ends a question and a plan in each
  other way and sees no answer.
- The waiting hook keeps the invariants of 0014: exit code 0, no output without an answer of the
  owner, a short deadline with no daemon. Source: external: Claude Code hooks reference. Enforced
  by: the e2e tests of 0014.
- A question and a plan of a session that tgc started show one message. Source: user (business
  spec, criterion 23). Enforced by: a unit test of the driver with the command lines of each kind.
- An approval of a plan never sets a mode. Why: the owner did not choose one (business spec,
  security). Source: user. Enforced by: a unit test of the answer that the driver writes.

## Left to code

The names of the new kinds and calls, the wording that frames a refusal, how the loop shares the
question and plan flows of feature 3 between sessions that tgc starts and desk sessions, and how
long the loop waits for the mode after an approval from the phone.

## Alternatives

- Two approve buttons, one of them for Auto: rejected on the decision board (round 1).
- A tap on "Keep planning" that waits for the text: rejected on the decision board (round 1).
- Match by the input, as for permission requests: the input of the event after the tool differs for
  questions and plans, so an answer at the desk would show only at the end of the turn.
- A refusal with the bare text of the owner: Claude read it as a tool error (measured 2026-12-15).
- Close an open question or plan at the next tool step of the main agent: a tool in the same message
  as the question runs while the question waits (measured 2026-12-16), so the loop would close a
  question that still waits. 0014 rejected the same rule for permission requests.

## Consequences

- The rule of 0010 that hooks never return a decision has one more case: answers to questions and
  plans.
- No new setup: sessions with the hooks of 0014 show the buttons after the update of tgc.
- In the desktop app, tgc learns of a refusal of a plan at the desk only when Claude asks again,
  the next prompt comes or the turn ends. Until then the plan message keeps its buttons, and a text
  of the owner in the topic goes to that plan and does not reach Claude.
- Only the manual check tests the real dialogs and the stop of the turn after "Keep planning".
