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
- Leave out a key that the setup does not change.
