---
name: refactor
description: Change the structure of code without a change of its behavior - map the code and its tests, plan the target structure in plan mode, then hand off to the build workflow, which adds missing tests first, moves the code in small steps, verifies and reviews it without the user. Use only when the user calls /refactor.
argument-hint: "<structure goal>"
disable-model-invocation: true
---

# Refactor

Take a structure goal to a reviewed, committed branch with the same behavior. Steps 1 and 2 need the
user.

`<slug>` is the goal in lowercase words joined by hyphens.

## 0. Set up

Do step 0 of the [feature factory](../feature-factory/SKILL.md).

## 1. Map

- List the code that changes, each user of it, and the behavior that must stay.
- Run the tests on this code before you plan, because a test that already fails proves nothing
  later.
- Find each behavior that no test covers.
- When the goal needs a change of behavior, leave that part out and report it as a separate task,
  because a reviewer cannot tell a wanted change from a mistake in a refactoring.

## 2. Plan

- Do step 2 of [/implement](../implement/SKILL.md).
- The first slices add the missing tests and pass on the old structure. Each later slice is one
  small move after which the tests pass.
- When a test file must move or get a new name, put it in the protected-path exceptions of the plan,
  because the integrity gate rejects this change.
- The Proof section names:
  - the tests that protect the behavior, with their assertions unchanged. Only imports, names and
    setup may follow the new structure;
  - the added tests, which pass before the first move.

## 3. Hand-off

Do step 3 of /implement with `kind: "refactor"`.

## 4. Completion

Do step 4 of /implement.
