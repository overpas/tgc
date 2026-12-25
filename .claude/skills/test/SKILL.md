---
name: test
description: Add missing tests or repair flaky ones without a change of production code - find the untested behavior or the cause of the flakiness, then hand off to a light build that writes the tests, shows that each one can fail, verifies and reviews them without the user. No plan approval. Use only when the user calls /test.
argument-hint: "<area or flaky test>"
disable-model-invocation: true
---

# Test

Take an area or a flaky test to a reviewed, committed branch that changes only tests.

`<slug>` is the task in lowercase words joined by hyphens.

## 0. Set up

Do step 0 of the [feature factory](../feature-factory/SKILL.md).

## 1. Find

- For an area: list the behavior that no test covers, with the highest risk first. A line without
  coverage is only a hint; the list names behavior.
- For a flaky test: repeat it until it fails, record how often, and find the cause. A longer wait or
  a retry is not a repair, because it hides the cause.
- When a test shows a bug, or when the cause of the flakiness is in production code, leave it out
  and report it for `/fix`.
- When a behavior needs a change of production code before a test can reach it, leave it out and
  report it for `/refactor`.

## 2. Plan

- Plan without plan mode and without approval, as step 3 of the feature factory tells for a user
  who does not take part in the planning. Leave out the board, because this skill has none.
- Write the plan from the [plan template](../feature-factory/references/templates.md) without the
  References section, with `ui: none` and no demo platforms.
- The Proof section names:
  - for each new test, the change of production code that makes it fail. The coder tries this change,
    sees the failure, undoes the change and tells the result in the summary;
  - for a repaired test, the number of repeated runs that pass, large enough for the failure rate of
    step 1;
  - no changed production file in the diff.

## 3. Hand-off

Do step 3 of [/implement](../implement/SKILL.md) with `kind: "test"`.

## 4. Completion

Do step 6 of the feature factory. The result has no demo and no impact report. Report each bug and
each behavior that you left out.
