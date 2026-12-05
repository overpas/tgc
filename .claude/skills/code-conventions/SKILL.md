---
name: code-conventions
description: MANDATORY for any work on this project. Invoke this skill FIRST, before reading code, planning or answering, whenever the task touches the project - new functionality, bug fixes, refactoring, tests, reviews, design decisions, build files, scripts or resources. It holds the conventions every change must meet.
---

# Code conventions

The rules any work on this project must abide by. The coder and the reviewers preload this skill.

## General

- Keep changes minimal as long as it satisfies a goal.
- Write no comments in the code.

## Project rules

- The design comes before the code, so a change follows `docs/architecture-plan.md`: its layout
  section gives the place of each package, and its risks section gives the limits on what the code
  may do. Source: user, who approved the plan.
- The static analysis gate must stay strict, so that a finding stops a change. Fix the code that a
  linter flags. A directive that silences a linter is a comment, so it is not permitted. Enforced
  by: the integrity gate, which rejects such a line and a change to the lint config.
- Each dependency is a user decision. A change that adds a module to `go.mod` also adds it to the
  import allow list of the lint config, as a protected-path exception of its plan. Why (inferred):
  the program ships as one executable, so each module that it links is part of what a user trusts.
- A unit test is in the package that it tests and runs in parallel with the other tests, so that
  the race detector of the unit gate checks shared state.
- An e2e test is in `e2e/` behind the build tag `e2e` and uses the program only as a user does,
  through its command line, so that the unit gate stays fast.
- A test checks one behavior that a user or a caller sees, not a constant.

## Unused code

Before a review calls Go code unused, it searches these places:

- The Go sources in each folder of the module, test files and files behind a build tag included.
- The build commands that set a variable at link time, in the docs, the scripts and the gates.
- The embed directives, when the code embeds files.
