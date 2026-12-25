---
name: revert
description: Undo a merged change in this session - find its commit, check the later work that depends on it, revert it and run the gates. Asks only when later work conflicts. Use only when the user calls /revert.
argument-hint: "<commit, pull request or description>"
disable-model-invocation: true
---

# Revert

Take a merged change back out on a verified, committed branch. The session does the work.

The steps of a run in the session are in
[session-run.md](../feature-factory/references/session-run.md).

## 1. Start

- Do "Start" of session-run.md.
- Find the commit on the base branch. When more than one commit fits the description, ask with
  AskUserQuestion.

## 2. Later work

- List the later commits on the same files:
  `git log --oneline <commit>..HEAD -- <files of the commit>`. Search also for new users of what the
  commit added.
- When later work needs the change, ask with AskUserQuestion: revert the later work too, keep a part
  of the change, or stop.
- When the change wrote or migrated stored data, or when a release already has it, tell the user
  what stays behind, because a revert of the code does not undo this.

## 3. Revert

- Run `git revert --no-commit <commit>`, with `-m 1` for a merge commit. Resolve a conflict in favor
  of the later work.
- Commit with the title `revert: <title of the commit>` and this line in the body:
  `This reverts commit <full hash>.` Keep the same line in the text of the pull request, because the
  release pairs the two changes by it. Without Conventional Commits, use the message that git writes.

## 4. Check

Do "Gates" of session-run.md with every gate of the catalog whose tools and devices are available.
The integrity gate rejects a deleted test and a deleted decision record. So give it one `--allow`
for each such file that the commit had added, and for no other file:
`git diff --name-only --diff-filter=A <commit>^1 <commit>`.

## 5. Finish

Do "Finish" of session-run.md.
