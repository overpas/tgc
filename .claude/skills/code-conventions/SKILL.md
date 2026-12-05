---
name: code-conventions
description: MANDATORY for any work on this project. Invoke this skill FIRST, before reading code, planning or answering, whenever the task touches the project in any way - developing new functionality, fixing bugs, debugging, refactoring, writing or running tests, reviewing code or a PR, making architectural or design decisions, adding packages or dependencies, editing go.mod, the lint config, CI, scripts or other project infrastructure, or discussing, explaining or planning any of these. It holds the conventions every change must meet - code and tests. If in doubt, invoke it.
---

# Code conventions

The rules any work on this project must abide by. The coder and the reviewers preload this skill.

## General

- Keep changes minimal as long as it satisfies a goal.
- Write no comments in the code.

## What to read

| If you are about to                                                             | Read                    |
|---------------------------------------------------------------------------------|-------------------------|
| Write or change code, add a package or a dependency, or change the lint config  | `references/coding.md`  |
| Write, place, or run a test                                                     | `references/testing.md` |

## Required skills

- The references name skills as `/<skill>`. They come from the skills folder of the user, not from
  the repository. When one does not load, stop the work and tell the user.

## Unused code

Before a review calls Go code unused, it searches these places:

- The Go sources in each folder of the module, test files and files behind a build tag included.
- The build commands that set a variable at link time, in the docs, the scripts and the gates.
- The embed directives, when the code embeds files.
