---
name: fix
description: Fix a bug from its cause - reproduce it, prove the cause, then hand off to the build workflow, which starts with a test that fails for this cause, fixes it, verifies, reviews and demos the fix without the user. No plan approval. Use only when the user calls /fix.
argument-hint: "<symptom or issue>"
disable-model-invocation: true
---

# Fix

Take a bug to a reviewed, committed branch that removes the cause. The user approves no plan, so the
proof of the cause takes the place of the approval.

`<slug>` is the bug in lowercase words joined by hyphens.

## 0. Set up

Do step 0 of the [feature factory](../feature-factory/SKILL.md).

## 1. Cause

- Reproduce the bug first, with an automated test or a command where possible, else in the running
  app. Record the steps and the output.
- Follow the failure to the code that is wrong. The cause is proven when it explains each symptom
  and when a small change of the cause changes the symptom. Make no plan before this, because a fix
  of a symptom hides the bug.
- Search for the same cause in other places.
- When you cannot reproduce the bug, stop. Report what you tried and which information is missing.
- When the correct behavior is not clear, ask with AskUserQuestion, because the test needs it.
- Undo each experiment, so that `git status` is clean before the hand-off.

## 2. Plan

- Plan without plan mode and without approval, as step 3 of the feature factory tells for a user who
  does not take part in the planning. Leave out the board, because this skill has none.
- When the fix meets a trigger of step 4 of the feature factory, ask with AskUserQuestion before you
  continue, because the user sees no plan and such a change is hard to undo.
- Write the plan from the [plan template](../feature-factory/references/templates.md) without the
  References section, and with the Demo section as step 2 of [/implement](../implement/SKILL.md)
  tells. The Approach section holds the cause and its evidence.
- The first slice is the test that fails for the cause. The Proof section names:
  - the test, and the failure that it gives before the fix;
  - the same test, which passes after the fix;
  - each other place with the same cause, and its test.

## 3. Hand-off

Do step 3 of /implement with `kind: "fix"`.

## 4. Completion

Do step 6 of the feature factory. Start the report with the cause in one or two sentences. A request
for new behavior is not part of the fix: name the skill that fits it.
