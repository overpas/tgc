# AGENTS.md

<!-- agent-kit:begin -->
## General

### Do

- Start each reply with the result and what the user must decide or do. Always include a failure that
  is still open and a key behavior that is not verified, because the user relies on the result.
- Keep the last message of a task to what changes the next step of the user, because the user reads
  it to decide: the result with its link, each decision or action, and each open risk with its
  effect. Most often this takes less than 100 words of plain sentences. Leave out how the change
  works, the steps, passed checks, fixed problems, minor findings and small gaps, and do not mention
  that you left them out. What a reviewer needs of them goes to the pull request.
- Format replies in plain Markdown with no HTML tags, because some clients show the tags as text.
- Always start work in a new git branch from the base branch, unless the user names another base
  branch. Obey "Git".
- Don't leave any files unstaged and uncommitted. Either stage and commit or add to `.gitignore` if
  it makes sense.
- Before planning a change, read the decision records in `docs/decisions/` that concern it. Write
  records there only in the technical design step of the feature factory, or when the user asks
  for a change to a record. A change to an accepted record keeps each decision and each rejected
  alternative.

### Don't

- Write any comments in the code. This rule overrides the comment rules of plugin skills.

## Docs

Applies to every markdown file in the repo that agents read: guidelines, skills, agents, hook and
workflow text, templates, specs, designs, decisions and investigations. Memory follows the same
writing rules, but it may keep names, versions and dated facts when they are the lesson.

- Write each claim as an invariant, as current state or as an assumption. An invariant says what
  must stay true, why, and its source: a user decision, an external constraint or a dated
  measurement; a reason that no record supports is marked "Why (inferred):". Current state is left
  to the code: specs, designs, decisions and investigations name code only in general terms, except
  the check in "Enforced by", and a guideline may name the code that its rule requires. An
  assumption binds nothing until the user confirms it.
- Before each sentence, ask: if the code changed this detail and each test and each behavior that
  the user sees stayed the same, would the doc be wrong? If yes, delete the sentence.
- A rule states its purpose first, then the means, and its scope or exit condition when it is not
  permanent. The case that caused it is an example, not the scope; session history, quotes and
  dates go to the commit message.
- When reading, rank the user's current words first, then recorded user decisions and the checks
  that enforce them, then code, then invariants with a reason; the rest is a hint, never a
  requirement. A spec, a design or a decision that comes before the code is the target, and the
  code follows it; a doc that describes existing code and disagrees with it is wrong, so flag the
  mismatch and do not change the code to match the description.
- Apply a rule by its purpose. When the letter and the purpose disagree, ask; an agent that cannot
  ask follows the letter and reports the conflict in its result. Where no rule applies, decide.
- When an invariant matters, enforce it in a test, a type, a lint rule or a hook, and name that
  check in the doc. Unenforced prose is softer and reads as such.
- Cite another doc; do not copy its text, because copies drift and gain authority.
- Create or expand a doc only when the user or a workflow step asks for it; memory follows its own
  rules. Prefer deleting a stale sentence to adding one.
- A lesson from one session goes to memory first, with the purpose first and the case as an
  example. It becomes a guideline only when it recurs and the user confirms the distilled text;
  merge it into a rule with the same purpose where one exists.
- `scripts/docs-lint.py` flags candidates: code names, counts, versions, "currently", transcript
  residue and rules with no reason; treat each one as a question. Its reference checks (a missing
  "Enforced by" test, a source that is not permitted, a broken link) are exact: fix each one.

## Git

- Work only in a linked worktree under `.claude/worktrees/`, never in the main checkout. Parallel
  sessions in one checkout break each other's branches and uncommitted changes.
- If the session is in the main checkout, call `EnterWorktree` first. If it is already in a
  worktree, stay there and do not create a nested worktree.
- The base branch is `baseBranch` in `.agent-kit/config.json`, else `main`. Each base and merge
  target of the kit rules is this branch, so that a project that develops on another branch has no
  rule that conflicts with it.
- In the worktree, create a new branch from the base branch (or the base branch that the user
  names): `git checkout -b <branch> <base branch>`.
- One branch per session, unless the user deviates from initial topic - in this case ask the user if
  you should continue working in the same branch or create a new one.
- At the end commit all the work. Keep the branch and report its name. The user decides when a
  branch lands, so merge only when the user asks, in any words or with the merge-branch skill. The
  request covers only the branch or pull request that it is about. Merge an open pull request on its
  host after its required checks pass. Merge locally only when there is none.
- Fixes, corrections, improvements belong in the same branch.
- When `commits.conventional` in `.agent-kit/config.json` is true, write each commit message and
  pull request title as `<type>[(<scope>)][!]: <description>`, because the next version and the
  changelog come from them. A breaking change gets `!` and a `BREAKING CHANGE:` footer that tells
  the user what to do. Enforced by: `.agent-kit/hooks/commit-msg` and the pull request title check.
- With this format, a branch lands on the base branch as one squash commit with the pull request
  title as its message, so that each changelog entry is one finished change.
- If the repo has remotes, create a PR with the pull-request skill when done, so that each PR has the
  sections that its type needs.

## Agent kit

- The workflows, agents, skills, hooks and agent scripts come from the agent kit, so that each
  project that uses the kit runs the same process. `.agent-kit/answers.yml` records the kit version.
- Kit-owned files are byte-identical in each project: change them in the kit repository, release
  a version and run `uvx copier update -a .agent-kit/answers.yml --vcs-ref <tag>`. Enforced by:
  `.agent-kit/check.py`, which the pre-commit hook and the integrity gate run.
- The project gives its stack details in `.agent-kit/config.json`, `.agent-kit/demo.md`, the
  code-conventions skill and the part of AGENTS.md after the kit block.

## Guideline files

- AGENTS.md, CLAUDE.md, `.claude/agents/`, `.claude/skills/`, `.claude/hooks/`,
  `.claude/workflows/`, `.claude/settings*.json`, `.agents/`, `.skills/`, `.codex/`,
  `.claude-plugin/` and `.agent-kit/` are read-only for agents. A PreToolUse hook denies writes to
  them.
- Do not change a guideline to fit the task. When the code breaks a guideline, fix the code or ask
  the user.
- When a change sets a convention, propose the text in chat. The user runs `/edit-guidelines` to
  allow the edit for one turn.
<!-- agent-kit:end -->

## Found work

- To keep each finding traceable and the current task small, an agent that finds work outside its
  task searches the open issues, creates an issue from the template if there is none, and continues.
  Give such an issue the label `needs-approval` when you create it, because the owner approves found
  work before an agent starts it. The agent does not offer the work in chat or as a new session. A
  defect that the branch causes is part of the task. Source: user.
- The repository is public, so an issue holds no private text and no secrets. A vulnerability goes
  to the user, not to an issue.

## Setup

- Go, at the version that `go.mod` names.
- golangci-lint, for the static analysis gate and the pre-commit hook: `brew install golangci-lint`.
- Python 3, for the kit scripts and hooks.
- Claude Code (`claude`), for the add-on check.
- The pre-commit hook: `git config core.hooksPath .agent-kit/hooks`.

## Verification

The gates of `.agent-kit/config.json` run these levels in this order, so that the cheap checks fail
first.

### L1: Static analysis

- `golangci-lint run ./...`, when code changed.
- `go mod tidy -diff`, when code changed.

### L2: Project tests

A testing pyramid: many fast unit tests, fewer integration tests, few e2e tests. Integration and e2e
tests run only after static analysis and unit tests pass, because they are slow.

- Unit: `go test -race ./...`, when code changed.
- Integration: none yet.
- E2E: `go test -count=1 -tags=e2e ./e2e/...`, when user-facing behavior changed.
- Add-on: `go test -count=1 -tags=addon ./mod/...`, when `mod/` changed. It runs the real
  `claude plugin validate`, because the e2e tests run a fake `claude`.

### L3: Setup tests

- `python3 -m unittest discover -s scripts/tests`, when scripts/, .claude/hooks/, .claude/workflows/
  or .agent-kit/ changed.
