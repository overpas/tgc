# Run in the session

A small task needs no build workflow: the session changes the files itself, and the same gate runner
as in the build proves the result.

## Start

- Do step 0 of the [feature factory](../SKILL.md). `<slug>` is the task in lowercase words joined by
  hyphens.
- Record `<base>`: `git rev-parse HEAD` before the first change.

## Gates

1. Commit first, because the integrity gate rejects uncommitted changes.
2. Choose the gates from `python3 scripts/feature-factory/gates.py catalog` by their `when`, unless
   the skill names them. `integrity` is always one of them.
3. Run `python3 scripts/feature-factory/gates.py preflight <gates>`. On `env-error`, tell the user
   what to fix, or name the gate as not run in the report.
4. Run `python3 scripts/feature-factory/gates.py start --base <base> --slug <slug> --run r1 <gates>`.
   Add `--allow '<path>'` only for a protected path that the task itself names or the skill permits.
5. The start prints a `wait` command. Run it with the Bash `timeout` set to 600000, and again while
   its status is `running`.
6. Fix the cause of each failure, commit, and start the next run with a new label. When a gate also
   fails on `<base>`, report it and do not fix it here. When the same failure comes back after three
   fixes, stop and report it.

## Finish

- Obey the Git rules of AGENTS.md for the commits and the branch. When the repository has a remote, do
  the [pull-request skill](../../pull-request/SKILL.md).
- Report the pull request, or the branch when there is none, and each gate that failed or did not run.
