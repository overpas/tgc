---
name: merge-branch
description: Merge the current session branch, or a branch that the user names, into the base branch, through its open pull request when it has one, then delete it, its worktree and other merged branches that the user names. For the session branch, return the session to the main worktree. Use only when the user calls /merge-branch or explicitly asks to merge a branch and delete it.
argument-hint: "[branch to merge] [delete: branch...] [into: branch, default the base branch]"
---

# Merge branch

Merge a branch into the base branch, then delete the branch and its worktree. A branch with an open
pull request merges on the host, because a protected base branch accepts no other way. Do all steps
without questions to the user. When a step says "stop", delete nothing and report the reason.

## Terms

- `BASE`: the `into:` branch in the arguments, else the base branch of the Git rules of AGENTS.md.
- `B`: the branch to merge in the arguments, else the current branch of the session.
- `D`: the `delete:` branches in the arguments, else none.
- `M`: the main worktree, the parent directory of
  `git rev-parse --path-format=absolute --git-common-dir`.
- `S`: the worktree that has `B` checked out in `git worktree list --porcelain`. If there is no
  such worktree, `S` is empty.
- `OWN`: `S` is the worktree of this session, `git rev-parse --show-toplevel`, and `S` is not `M`.
- `T`: a temporary worktree that step 2 creates. At the start, `T` is empty.
- `SQUASH`: `commits.conventional` in `.agent-kit/config.json` is true.
- `PR`: the number of the open pull request from `B` into `BASE`, from
  `gh pr list --head B --base BASE --state open`. Without a remote or such a pull request, `PR` is
  empty. When the remote is not on GitHub, use the tool of its host in place of `gh`.

## Steps

1. **Check.**
   - Stop if `B` is empty (detached HEAD) or `B` is `BASE`.
   - Stop if `S` is `M`. The main checkout must stay on `BASE`.
   - If `OWN`, commit all uncommitted work in `S` first, as the Git rules of the project tell.
   - If not `OWN`, stop if `S` is not empty. A different session has `B` checked out.
   - Stop if `git rev-list --count BASE..B` is `0`: there is nothing to merge.
   - If the session is in a worktree other than `M`, call `ExitWorktree` with `action: "keep"`.
     The session returns to `M`. The worktree guard of the session refuses `git -C M` from a
     worktree. If `ExitWorktree` reports that there is no worktree session, tell the user to
     start the next session in `M`.
   - Stop if `git -C M status --porcelain` is not empty.
   - Stop if `git worktree list --porcelain` shows `BASE` checked out in a worktree other than
     `M`.
   - Run `git -C M checkout BASE`. With `PR`, then run `git -C M pull --ff-only`, and stop if it
     fails, because `BASE` then has commits that the host does not have.
   - With `PR`, push `B`. Stop if the host refuses the push, because the pull request then has
     commits that `B` does not have. Never force a push.
2. **Update `B`.** Without `PR`, do this step if `git merge-base --is-ancestor BASE B` fails,
   because `BASE` then has new commits. With `PR`, do it only if
   `gh pr view PR --json mergeStateStatus` gives `DIRTY` or `BEHIND`, because each update starts the
   checks again. Read the status again while it is `UNKNOWN`:
   - If `S` is empty, run `git -C M worktree add M/.claude/worktrees/merge-B B` and use this
     worktree as `S` and `T`. Use absolute paths in `S`, because edits in `M` are blocked.
   - Run `git merge BASE` in `S`.
   - Resolve all conflicts in `S`, keeping the intent of both sides, and commit.
   - Run the static analysis of the AGENTS.md Verification section and the tests of the modules
     that the merge touched. Fix failures in `S` and commit.
   - With `PR`, push `B`.
3. **Merge on the host**, with `PR`.
   - Wait for the required checks with `gh pr checks PR --required --watch`. Stop if one fails. A
     report that there are no required checks is not a failure, but read it again after a minute,
     because checks appear late after a push.
   - Run `gh pr merge PR --match-head-commit <head commit of B>` with `--squash` for `SQUASH`, else
     with `--merge`. If the repository does not allow this method, use the one that it allows. Stop
     if the host refuses the merge, for example for a missing review. Never use `--admin`, because
     it skips the rules of the repository.
   - Make sure that `gh pr view PR --json state` shows `MERGED`. If it does not, for example in a
     merge queue, stop.
   - Run `git -C M pull --ff-only`.
4. **Merge in `M`**, without `PR`.
   - If `git merge-base --is-ancestor BASE B` fails again, another session merged meanwhile:
     go back to step 2.
   - Without `SQUASH`, run `git -C M merge --no-ff B -m "Merge branch 'B' into BASE"`.
   - With `SQUASH`, run `git -C M merge --squash B`, then `git -C M commit` with one message in the
     format of the Git rules of AGENTS.md. It describes the result of the whole branch for the
     changelog, not its steps. Keep each `BREAKING CHANGE:` footer and each
     `This reverts commit <sha>.` line of the branch in the body, because the release reads them.
5. **Remove the worktree of `B`.**
   - If `OWN`, run `git -C M worktree remove S`.
   - If `T` is not empty, run `git -C M worktree remove T`.
   - If `git worktree remove` refuses because the worktree is locked, run
     `git -C M worktree unlock` on it first. Keep a worktree that has uncommitted changes and
     report it.
6. **Delete the branches** from `M`:
   - `git -C M branch -d B`.
   - If `S` was made by `claude -w <name>` or `EnterWorktree` and the branch `worktree-<name>`
     still exists, `git -C M branch -d worktree-<name>`.
   - `git -C M branch -d` for each branch in `D`. Keep a branch in `D` that a worktree has
     checked out.
   - Use `-d`. If git refuses, keep the branch and report it. The exception is `SQUASH`: git does
     not see a squashed branch as merged, so use `-D` when the branch adds nothing to `BASE`. This is
     true only when `git -C M merge-tree --write-tree BASE <branch>` succeeds and prints the same
     hash as `git -C M rev-parse BASE^{tree}`.
7. **Report** the merge commit, the pull request, the deleted branches, the branches kept, also `B`
   on the remote if the host kept it, and that `M` is on `BASE`. Tell that new edits need
   `EnterWorktree` first, because edits in `M` are blocked.
