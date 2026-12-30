---
name: feature-factory
description: Run the feature factory for a new feature - settle each decision with the user on a visual decision board, write the business spec, an optional UI/UX design in Claude Design, a plan with mandatory verification gates, an optional technical design with decision records, then hand off to the build workflow, which implements, verifies, reviews and demos the feature without the user. Use only when the user calls /feature-factory.
argument-hint: "<feature intent>"
disable-model-invocation: true
---

# Feature factory

Take a feature intent to a reviewed, committed branch and a local demo. Steps 1 and 2 need the user.
Steps 3 and 4 need the user only when the user takes part in the planning. After the hand-off in
step 5, no step asks the user anything.

## Terms

- `<slug>`: the feature name in lowercase words joined by hyphens, made from the intent.
- `<feature dir>`: `docs/features/<slug>/`.
- Templates: [references/templates.md](references/templates.md). They hold the spec, plan, technical
  design and ADR layouts, the gate catalog and the workflow `args`.
- Board: the decision board of the feature, one artifact. Read
  [references/decision-board.md](references/decision-board.md) before the first card.

## Decisions

- Each decision of the user goes on the board with its context, the real options and a
  recommendation. The user picks an option or writes feedback, and the rounds continue until every
  decision is settled.
- When the user does not take part in the planning, no technical decision is a decision of the
  user. Step 3 tells how to take them.
- Use AskUserQuestion only for a one-line process question that needs no context.

## 0. Set up

- Invoke `code-conventions`.
- Obey the Git rules of AGENTS.md: enter a worktree if the session is in the main checkout, then
  create the branch `<slug>` from the base branch, or from the base that the user names.

## 1. Functionality brainstorm

- Research first. Find facts in the code instead of asking for them.
- Find the open decisions on the goal and the users, the user flows, acceptance criteria that a test
  can check, scope and non-goals, edge cases and errors, security and privacy, and platforms.
- Publish the board and settle the decisions with `phase: brainstorm`.
- Write `<feature dir>/business-spec.md` from the template in non-technical words: no modules,
  classes or libraries. Put the spec on the board as a `review` decision, and continue when the user
  approves it.

## 2. UI/UX design (optional)

- Each UI decision is a `ui` decision on the board, with mockups of the options.
- When the feature adds a new screen or a new flow, ask the user if a full design is necessary after
  the board settles the UI decisions.
- Default tool: a Claude Design artifact. Run the Artifact `quickstart` with intent `design`, ask
  which listed design system to use, create the artifact from the Design type and follow its
  instructions. Other connected design tools are also permitted.
- Iterate with the user and update the business spec when the design changes the behavior.
- Put the board link, the artifact links and a short text list of the screens and states into the "Design" section
  of the spec, so that an agent that cannot open the artifact can still work.

## 3. Plan

- Ask with AskUserQuestion: "Do you want to take part in the planning?"
  - Yes: explore and settle the open decisions on the board with `phase: tech`. Then call
    EnterPlanMode and get approval with ExitPlanMode. Plan mode blocks the board, so a decision that
    comes up in plan mode goes in the plan as `Open: <decision>`. Settle it after ExitPlanMode.
  - No: the user delegates each technical decision, so that the factory continues to the hand-off
    with no more input. Plan without plan mode. Ask no technical question, add no card and start
    no round. For each open decision, also a trigger of step 4, take the recommended option, add
    it to `assumed/` on the board and write it in the plan as `Assumed: <decision>`. Continue to
    step 5 in the same turn. Step 6 reports the `Assumed:` decisions that matter to the user.
- Explore the code and the code-conventions references. Read the records in `docs/decisions/` that
  concern the feature.
- Write the plan with the sections of the plan template, also when plan mode is off.
- Never write the plan inside the repository and never commit it. Keep it in the plan file of plan
  mode or in the scratchpad directory.
- Choose the gates from the catalog that `python3 scripts/feature-factory/gates.py catalog` prints
  and apply the AGENTS.md verification levels. `integrity` is always mandatory. Added or changed UI
  makes each gate of `uiGates` mandatory. The demo platforms are the `demoPlatforms` of the catalog.
- If the plan meets a trigger of step 4, do step 4 before the plan is final.

## 4. Technical design (optional)

- Triggers: a new library or build plugin, a new architecture approach or a deviation from the
  architecture reference, a new module, a schema change or a migration, a security or crypto
  change, a root navigation or DI graph change.
- When the user takes part in the planning, settle on the board, with `phase: tech`, only the
  decision that is the trigger, such as which library or which module split, with diagrams and code
  snippets of the options. The decisions inside it, such as names, call shapes and file layout, are
  plan detail.
- When the user does not take part in the planning, take the trigger decision as step 3 tells for
  each open decision.
- Record each decision as an ADR in `docs/decisions/NNNN-<title>.md` with the next free number, and
  the feature design in `<feature dir>/tech-design.md`, from the templates. An ADR of an assumed
  decision has the status `proposed`, because an assumption binds nothing until the user confirms
  it. In plan mode, draft them in the plan file and write them after ExitPlanMode.
- Go back to step 3 with the decisions.

## 5. Hand-off

When the Workflow tool is not available, stop here and tell the user to turn on `enableWorkflows` in
the Claude Code settings. Do not build in the session instead, because nobody reviews that work.

1. Run `python3 scripts/feature-factory/gates.py preflight --demo <platforms> <gates>`. On
   `env-error`, tell the user what to fix and continue only when the user confirms.
2. If the session is in manual permission mode, tell the user that the agents can stop on
   permission prompts, and recommend auto mode.
3. Commit the specs and the ADRs, not the plan, with the message `Specify <feature>`, or
   `docs(<slug>): specify <feature>` with Conventional Commits. `baseSha` is this commit.
4. Call the Workflow tool with `name: "build"` and the `args` from the template. Pass the
   full plan text.
5. Tell the user that no more input is necessary, that `/workflows` shows the progress, that the run
   uses and stops the devices of the gates and the demo, and that nobody may change the worktree until the
   run ends.

## 6. Completion

When the workflow notification arrives:

- `passed`: report the pull request, or the branch when there is none, the demo path, and each
  `Assumed:` decision that can harm the users of the product or that is hard to change later. The
  demo page holds the gate results, the low findings and the review notes, and the board holds the
  other decisions, so leave them out of the message. Judge each demo problem first: when one is a
  defect that the branch causes, restart the build as below without a question, one time at most.
  Publish the impact report as step 3 of the [impact-analysis skill](../impact-analysis/SKILL.md)
  tells, from the `impact` path of the result, and report only its link and its overall level.
  Leave out the demo and the impact report when the result has none, because the kind of the build
  decides this. When the repository has a remote, then do the
  [pull-request skill](../pull-request/SKILL.md) with this result.
- `failed`: report the reason and the detail, and how to continue. Fix the environment for
  `environment`. Make a new plan for `blocked` or `stalled`; when a review finding stalled, let the
  user decide on the finding first. For `demo-exhausted`, report the defects and restart the build
  only when the user agrees. For the other reasons, run `/build` again with the same `args`,
  or relaunch the run with `resumeFromRunId` in the same session.
- `error`: the `args` are invalid. Correct them and start the workflow again.
- To restart the build for a defect, also one that the user finds in the demo, start `build`
  with the same `args` and `feedback` that names each defect, its evidence and the required change.
  It repeats implementation, verification, review and demo on the branch. A request that
  changes the spec is not a defect: go back to step 1 for it.
- Make sure that `git status` is clean. Keep the branch, as the Git rules of AGENTS.md tell.
