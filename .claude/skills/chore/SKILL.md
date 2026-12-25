---
name: chore
description: Do upkeep in this session - dependency updates, build scripts, CI files and tool settings - and run the gates. Asks only before a major version or a new dependency. Use only when the user calls /chore.
argument-hint: "<upkeep task>"
disable-model-invocation: true
---

# Chore

Take an upkeep task to a verified, committed branch. The session does the work, and no agent reviews
it, so the task may not change what a user of the product sees.

The steps of a run in the session are in
[session-run.md](../feature-factory/references/session-run.md).

## 1. Start

- Do "Start" of session-run.md.
- When the task changes the behavior of the product, stop and recommend `/fix` or `/implement`.
- Choose the commit type: `build` for dependencies and build scripts, `ci` for CI files, `chore` for
  the rest. Use one commit for each type.

## 2. Edit

- For each dependency update, read the release notes between the two versions, and search the code
  for each use of what changed or went away.
- Ask with AskUserQuestion before a major version or a new dependency, with what changes for the
  project, because the project then depends on code that nobody here controls.
- Change a version in the place where the project declares it, and let the tool write its lock file.
- Never turn off a rule, a test or a gate to make an update pass. Report the conflict.

## 3. Check

Do "Gates" of session-run.md with every gate of the catalog whose tools and devices are available,
because an update can break code that the diff does not show.

## 4. Finish

Do "Finish" of session-run.md. A CI change is proven only by its run on the server: say that it is
not verified until that run is green.
