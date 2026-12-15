# Hook input: steps of subagents and parallel tools

The loop closes an open desk question or plan at the next tool step of the main agent, and it
ignores the steps of subagents. This note records what supports that and what is still open.

## Subagent steps

- The Claude Code hooks reference (section "Common input fields", read 2026-12-16) says that
  `agent_id` identifies "the subagent or in-process teammate the hook fires in", and that
  `PreToolUse` and `PostToolUse` of a subagent carry it. The reference does not say that the field
  is absent for the main agent. The driver treats a non-empty `agent_id` as a subagent step.

## Open: tools in the same batch

- Assumption, not measured: Claude Code runs `AskUserQuestion` and `ExitPlanMode` alone, so no
  `PreToolUse` of another main-agent tool arrives while one of them waits. If a parallel tool
  could run in the same batch, the loop would close a request that still waits at the desk.
  Binds nothing until the user confirms it or a measurement replaces it.
