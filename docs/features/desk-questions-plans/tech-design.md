# Answer questions and plans of a desk session from the phone: technical design

## Constraints and invariants

- An answer reaches Claude Code only from a tap or a text message of the owner in the topic of that
  session. Why: an approval lets Claude act on the Mac with the rights of the owner. Source: user
  (business spec, security). Enforced by: the unit test of the loop that 0018 names.
- The waiting hook exits with 0 and writes nothing without an answer of the owner, and with no
  daemon it ends within a short deadline. Why: an exit code or an output can block the action, and
  a hook that waits for nothing delays the owner. Source: external: Claude Code hooks reference.
  Enforced by: the e2e tests of 0014.
- An approval of a question carries the input with the answers keyed by the text of each question;
  an approval of a plan carries the input. Why: Claude Code ignores an approval of a plan with no
  input. Source: measured: 2026-12-15. Enforced by: a unit test of the answer that the driver
  writes.
- An answer at the desk is matched to its message by the question texts or by the tool, not by the
  whole input. Why: the input of the event after the tool differs from the input of the request.
  Source: measured: 2026-12-15. Enforced by: a unit test of the loop for each kind.

## Approach

[0018](../../decisions/0018-desk-questions-and-plans-through-the-waiting-hook.md) extends the
waiting hook of [0014](../../decisions/0014-desk-approvals-through-a-waiting-hook.md) to questions
and plans. The driver of attached sessions reports them as their own kinds of request and writes
the answers in the format of Claude Code. The loop shows them with the question and plan flows of
feature 3, which the sessions that tgc starts and the desk sessions share, and routes a text
message of the owner in a desk topic to an open question or plan first. The event after a tool
carries what the desk answered, so the loop can show it.

## Left to code

The names of the kinds and calls, the wording that frames a refusal, the way the two kinds of
session share the flows of feature 3, and how long the loop waits for the mode after an approval
from the phone.

## Assumptions

- The Claude desktop app gives questions and plans to the waiting hook as the terminal does.
- A refusal that asks Claude Code to stop the turn stops it, as a refusal at the desk with no text
  does.
- An approval with an empty input approves a plan whose input is empty.

## Decisions

- [0018. Desk questions and plans through the waiting hook](../../decisions/0018-desk-questions-and-plans-through-the-waiting-hook.md)

## Risks

- A later version of Claude Code can change the input of the event after a tool; the answer at the
  desk then shows as "Closed at the desk with no answer." or "Not approved at the desk."
- Claude can doubt a refusal that does not look like one from the desk; the wording reduces this
  risk but no test can show it.
