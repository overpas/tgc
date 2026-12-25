---
name: setup
description: Set up the agent kit in a project after copier copy - fill the stubs, write the verification gates, make the lint strict, install the pre-commit hook and commit. Only the user can run it, together with /edit-guidelines.
disable-model-invocation: true
---

# Setup

This skill fills the kit stubs of a project, so that the feature factory gets a working
verification. It does the mechanical work and asks the user only for the decisions.

## Rules

- Run only when the user typed `/edit-guidelines /setup`, because the guard allows edits to the
  stubs only in that turn. Without `/edit-guidelines`, tell the user to type it and stop.
- Ask only with AskUserQuestion, because a new message from the user ends the turn and locks the
  stubs again. At most three question rounds, and each question has a "(Recommended)" option. The
  user's answers are the yes that `/edit-guidelines` asks for before an edit.
- If the guard denies a write, stop and tell the user to type `/edit-guidelines /setup` again. The
  scan shows what is still open, so a new run continues from there.
- Keep the output small: tell the user a decision to make or a result, with no config dumps or
  file lists.
- Apply the defaults of [references/defaults.md](references/defaults.md). Change a default only
  when the user selects another option.

## 1. Scan

- Run `python3 scripts/setup/setup.py scan --json`. It gives the open items, the file suffixes,
  the test folders, the hook state, the drift, the base branch, the default branch of the
  remote, whether the remote is on GitHub and the issue and pull request templates that are missing.
- Read the build files, the linter configs, the CI files and the test folders that it points at.
  Find the stack, the linters, the test commands and the conventions of the code.
- Find the module of the stack, as the defaults reference defines it, and the rule that finds it.

## 2. Ask

Each round holds 1-4 questions. Skip a question when the scan answers it.

1. Static analysis: the linters and their strictest preset, with a baseline for the current
   findings. If the project has no linter, the standard linter of the stack.
2. Tests: the layer of each test command (unit, integration, e2e). For a layer with no tests,
   offer one small passing sample test and its command.
3. Demo: skip (recommended), or the e2e capture command of each platform.
4. Modules: the rule of the scan, with the folders that
   `python3 scripts/impact-analysis/impact.py modules --marker <glob> --folder <glob> --exclude <regex>`
   prints for it as the preview.
5. Commits: Conventional Commits with squash merge (recommended), or free text. The
   [defaults](references/defaults.md#commits-and-releases) give the reasons to put in the question.
6. Changelog, only with Conventional Commits: the default of the scan is the first option.

## 3. Write

- Write a plan file in the scratchpad and run `python3 scripts/setup/setup.py apply <plan>`. It
  writes the base branch, the gates, the commit format, the release values, the integrity, docs and
  module values of `.agent-kit/config.json`, the Project, Setup and Verification sections of
  AGENTS.md, and installs the kit hooks. The plan format is in the defaults reference.
- If `apply` reports a hook of the project, add a call to the kit hook of the same name to it. The
  `commit-msg` hook gets the path of the message file as its argument.
- With Conventional Commits and a GitHub remote, copy the workflows of `references/github/` to
  `.github/workflows/`, and add the missing issue and pull request templates with `githubTemplates`
  in the plan. Fill both as the defaults reference tells.
- Write the lint config, its baseline and the sample tests that the user accepted.
- Exclude `.claude/` from each linter, because `.claude/workflows/` holds workflow scripts with a
  top-level `return`, not modules.
- Fill `.agent-kit/demo.md`: the answers of round 3, or "None." for each item.
- Fill the code-conventions skill from the conventions that the code shows. Keep it short and put
  long parts in its `references/`.

## 4. Check and commit

- Run `python3 scripts/setup/setup.py verify`. Fix a failure that the setup caused. Report each
  other failure to the user.
- Run `python3 scripts/setup/setup.py scan`. Each line that it prints is an open item, so continue
  until it prints nothing.
- Commit on the session branch.
- With Conventional Commits and a GitHub remote, ask for a yes to change the repository settings as
  the defaults reference tells, because they apply to each person who merges. Without a yes, put
  the commands in the report.

## 5. Report

Tell the user only what to act on or check: the levels with their gates, the open work for the user
(a failing gate, a missing test layer, a device, a GitHub setting), how to start a release, and the
branch.
