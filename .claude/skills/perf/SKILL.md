---
name: perf
description: Make something faster or smaller and prove it - agree on a metric and a target, measure the baseline, plan in plan mode, then hand off to a light build that implements, verifies and reviews the change, and measure again. Use only when the user calls /perf.
argument-hint: "<what is slow or large>"
disable-model-invocation: true
---

# Perf

Take a performance goal to a reviewed, committed branch with numbers from before and after. Steps 1
and 2 need the user.

`<slug>` is the goal in lowercase words joined by hyphens.

## 0. Set up

Do step 0 of the [feature factory](../feature-factory/SKILL.md).

## 1. Measure

- Settle the metric, the command that measures it and the target. Ask with AskUserQuestion for what
  the intent does not give, with a recommendation.
- Run the command several times on the base commit. Record the median and the spread. When the
  target is inside the spread, find a better measurement first, because this one cannot show the
  gain.
- Profile, and find where the time or the memory goes. Plan no change for a place that you did not
  measure.

## 2. Plan

- Do step 2 of [/implement](../implement/SKILL.md), with `ui: none` and no demo platforms, because
  this build has no demo.
- The Proof section names the command, the number of runs, the baseline and the target. When a test
  can hold the gain without a dependency on the speed of the machine, such as a count of reads, add
  this test.

## 3. Hand-off

Do step 3 of /implement with `kind: "perf"`.

## 4. Completion

- Measure again before the report. Run the command the same number of times on the base commit and
  on the head, one after the other, because the state of the machine changes the numbers. Use
  `git worktree add build/feature-factory/<slug>/before <base>` for the base commit, and remove the
  worktree after the runs.
- Do step 4 of /implement. The result has no demo and no impact report. Start the report with both
  medians, the spread and the target.
- When the target is missed, say so first, make no pull request and ask the user: drop the branch,
  or make a new plan. A change without a gain only adds code.
