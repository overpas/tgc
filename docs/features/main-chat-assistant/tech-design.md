# Assistant in the Main chat: technical design

## Constraints and invariants

- An action of the assistant takes the same path as the command of the owner. Why: the spec asks for
  the same result, and two paths drift. Source: user (business spec, criteria 6, 10 and 12).
  Enforced by: unit tests of the loop.
- Code outside a session driver uses no terms of one agent. Source: user (architecture plan, other
  agents). Enforced by: none.
- The commands of the Main chat work when the assistant cannot start. Source: user (business spec,
  criterion 20). Enforced by: a unit test of the loop.
- The invariants of the decision below.

## Approach

The driver of the sessions that tgc runs starts the assistant and turns its tool calls into events.
The loop holds the assistant, sends it the free text of the Main chat one message at a time, runs its
tool calls and posts its answers. The pickers of a session topic serve `/model` with no change of
their behavior.

## Left to code

The queue of waiting messages, the texts of the notices, and how the shared parts of a session and
the assistant are split.

## Assumptions

- The start of the assistant blocks the loop for a short time, as the start of a session does.
- A process of the assistant that outlives a crash of tgc ends by itself, because its input closes.

## Decisions

- [0026. The assistant calls tgc through the pipe of its own process](../../decisions/0026-assistant-with-tools-over-the-session-pipe.md)

## Risks

- Only the manual check tests the assistant with the real Claude Code. The build plays it with the
  stand-in of [0005](../../decisions/0005-test-build-stand-ins.md).
