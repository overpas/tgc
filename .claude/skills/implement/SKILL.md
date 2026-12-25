---
name: implement
description: Run the short form of the feature factory for a small feature - plan in plan mode and settle the open decisions with AskUserQuestion, then hand off to the build workflow, which implements, verifies, reviews the change and builds a showcase of its essential parts without the user. No brainstorm, specs, UI design or technical design. Use only when the user calls /implement.
argument-hint: "<change intent>"
disable-model-invocation: true
---

# Implement

Take a small feature to a reviewed, committed branch and a local showcase, with less
user time than the [feature factory](../feature-factory/SKILL.md). Steps 1 and 2 need the user.
After the hand-off in step 3, no step asks the user anything.

## Terms

- `<slug>`: the change name in lowercase words joined by hyphens, made from the intent.
- Templates: [../feature-factory/references/templates.md](../feature-factory/references/templates.md).

## 0. Set up

Do step 0 of the feature factory.

## 1. Scope check

Each kind of task has a skill with its own proof of done. When the intent fits another skill better,
recommend it with AskUserQuestion, and continue here only when the user chooses to.

- A new screen, a new flow or a trigger of step 4 of the feature factory: `/feature-factory`,
  because `/implement` writes no spec and no decision record.
- Wrong behavior: `/fix`.
- The same behavior in a better structure: `/refactor`.
- The same behavior with less time or memory: `/perf`.
- Only tests: `/test`.
- Only documentation: `/docs`.
- Dependencies, build scripts, CI or tool settings: `/chore`.
- The removal of a merged change: `/revert`.

When the user continues here, use the `kind` of the skill that fits in step 3. For documentation and
upkeep, which have no `kind`, name the commit type in the plan.

## 2. Plan

- Call EnterPlanMode.
- Explore and choose the gates as step 3 of the feature factory tells, also for where the plan is
  kept.
- Ask each open decision with AskUserQuestion: the context in the question, the real options, the
  recommended option first. Continue the rounds until no decision is open.
- Write the plan from the plan template without the References section. The Proof section names the
  test of each behavior that the change adds. The Demo section lists the `ui` mode, the 2 to 5
  essential changes as a code place or a screen with why each one matters, the E2E tests of each
  changed screen on the branch and on the base commit, and the flow to show as a video, or none.
- Get approval with ExitPlanMode.

## 3. Hand-off

Do step 5 of the feature factory, with these differences:

- There is no spec commit, so `baseSha` is `git rev-parse HEAD`.
- The `args` have a `kind`, `"change"` unless step 1 or the calling skill gives another one, and no
  `featureDir` and `artifacts`.

## 4. Completion

Do step 6 of the feature factory. A request that changes the scope gets a new plan in step 2,
because there is no spec to go back to.
