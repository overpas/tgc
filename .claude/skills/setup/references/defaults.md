# Setup defaults

The setup proposes these defaults first, because they give the feature factory fast and strict
checks. The user can select another option.

## Verification order

The gates run in this order, so that the cheap checks fail first:

1. L1: Static analysis. The linters, the formatter check and the type check of the stack.
2. L2: Project tests, as a testing pyramid:
   - Unit: many fast tests of one unit, with no network, no disk and no device.
   - Integration: fewer tests of the boundaries between modules and of the real storage,
     serialization and framework wiring. Fakes replace the external services.
   - E2E: few tests of the main user journeys through the real app.
3. L3: Setup tests. The kit tests and the tests of the project scripts and hooks.

Integration and e2e gates run only after static analysis and unit tests pass, because they are
slow. Enforced by: `scripts/tests/test_setup.py`.

## Base branch

The base branch is the branch that new work starts from and merges into. Default: the
`defaultBranch` of the scan, the default branch of the remote, else `main`. Put it in `baseBranch`
of the plan when it is not the `baseBranch` of the scan. Enforced by:
`scripts/tests/test_setup.py`.

## Strict lint

- Turn on the strictest preset of each linter, and make each warning an error, because a rule that
  only warns does not stop an agent.
- When the strict preset finds many problems in the current code, record them once in a baseline
  file of the linter. New code then meets the strict rules. The integrity gate rejects a baseline
  file that a later feature adds, so set the `baseline` regex of the plan to its name.
- Do not turn off a rule for the whole project to make the code pass, because the baseline
  already covers the old code and the rule then still protects new code. Turn it off only for a
  reason that the user confirms, and put the reason next to it in the linter config.
- Put the fast static checks in `preCommit`.

## Sample tests

When a pyramid layer has no tests, offer one small passing test in the test folder and with the
test tool of the stack, so that the gate of the layer runs from the start. Keep the test real: it
checks one behavior of the code, not a constant.

## Modules

The blast radius of the impact analysis counts the modules that a change touches, so a module is
the unit that a reviewer counts as one part of the architecture: a folder with a boundary to the
other units. Each stack names it in its own way:

- A build unit: a folder with its own build file. Rule: `markers`, the file name glob of the build
  file. The build file at the root does not make a module.
- A package folder, when the stack makes each folder of code one package. Rule: `markers`, the
  glob of the code files.
- A feature folder, when the project splits one build unit by convention. Rule: `folders`, folder
  path globs with one glob per segment, such as `src/features/*`.

Pick the coarsest unit that the code has. `exclude` is a regex of the folders that are not
modules, such as generated code. Enforced by: `scripts/tests/test_impact_analysis.py`.

## Commits and releases

Recommend Conventional Commits with squash merge, because the next version, the release notes and
the changelog then come from the history, and nobody chooses or writes them by hand. An existing
history stays as it is: commits that are not in the format are ignored with a warning. When the user
wants free text, record `false`, so that the scan stops asking.

- Changelog: `github`, the notes of the GitHub release, when the remote is on GitHub. Else `file`,
  a `CHANGELOG.md`. With `file` on GitHub, the release workflow pushes a commit to the base branch,
  and a ruleset that requires pull requests refuses this push, so tell the user before the choice.
- `prepare`: only when a tracked file or a build input holds the version. The command gets the
  version as its last argument and writes it there.

### GitHub workflows

- `pr-title.yml` needs no change. It runs the script of the base branch, so that a pull request
  cannot change its own check.
- `release.yml`: put in the file name of the CI workflow, or remove that step when the project has
  no CI on the base branch. Put in the build commands, the runner and the toolchain steps. When the
  project publishes no files, remove the `build` job, its entry in `needs` and the download of its
  files. Keep the write permission in the `publish` job only, because the build runs code of other
  parties.
- Text of a user, such as an input or a title, goes into a step through `env` and never into a
  `run` line, because the shell would execute it.
- When the base branch is not the default branch, tell the user that `release.yml` must be on both,
  because GitHub shows the "Run workflow" button only for a workflow file on the default branch.

### GitHub templates

One issue template and one pull request template for each commit type, because each type needs
different facts. The project owns the copies in `.github/` and can add its own fields. Enforced by:
`scripts/tests/test_setup.py`, which checks that `apply` never replaces a file of the project.

- When the project has its own template for the purpose of a type, rename it to `<type>.md` before
  `apply`, so that the issue chooser has no two entries for one purpose. Keep its text.
- When the project has its own `pull_request_template.md`, add its sections that the kit files do not
  have to the pull request template of each type, because an agent uses the file of the type.
- `ISSUE_TEMPLATE/config.yml`: put the owner and the repository in the link. Remove `contact_links`
  when `gh api "repos/{owner}/{repo}/private-vulnerability-reporting"` does not show `enabled` as true,
  because the link then leads nowhere.
- Add to the Environment section of the `fix` issue the commands that print the versions of the
  product.
- GitHub shows the issue templates only after they are on the default branch.

### GitHub settings

Squash merge only, with the title and the description of the pull request as the commit message, so
that the checked title is the message on the base branch:

```bash
gh api --method PATCH "repos/{owner}/{repo}" -F allow_squash_merge=true -F allow_merge_commit=false \
  -F allow_rebase_merge=false -f squash_merge_commit_title=PR_TITLE -f squash_merge_commit_message=PR_BODY
```

Make the check `PR title` required in the ruleset of the base branch after it ran one time, because
a required check that never runs blocks each pull request. When the plan of the repository has no
rulesets, report this.

## Plan file

`scripts/setup/setup.py apply` reads one JSON object:

```json
{
  "levels": {
    "static": [{"id": "lint", "command": ["<command>", "<argument>"]}],
    "unit": [{"id": "unit-tests", "command": ["<command>"]}],
    "integration": [],
    "e2e": [{"id": "e2e-tests", "command": ["<command>"], "when": "user-facing behavior changed"}],
    "setup": []
  },
  "baseBranch": "<branch>",
  "commits": {"conventional": true},
  "release": {"changelog": "github", "prepare": ["<command>"]},
  "githubTemplates": true,
  "preCommit": [["<command>", "<argument>"]],
  "codeSuffixes": ["<suffix>"],
  "testPath": "<regex of test file paths>",
  "baseline": "<regex of lint baseline files>",
  "modules": {"markers": ["<file name glob>"], "folders": ["<folder glob>"], "exclude": "<regex>"},
  "setup": ["<a tool to install on a new machine>"],
  "project": ["<a project rule that the user named>"]
}
```

- A gate takes the keys of a gate of the `gates` port, for example `timeout`, `device` and
  `envError`. The script adds `level`, the default `when` and the `needs` of the order above.
- The script adds the kit tests gate to `setup`. Put the tests of the project scripts and hooks
  there too.
- `githubTemplates` copies each missing issue and pull request template to `.github/`.
- Leave out a key that the setup does not change.
