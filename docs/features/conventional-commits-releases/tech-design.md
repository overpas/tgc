# Conventional Commits releases: technical design

## Constraints and invariants

- A version never goes down, and only stable tags set the base of the next version. Why: `tgc
  update` never installs an older version. Source: user (issue #13; business spec, criteria 10 and
  11). Enforced by: unit tests of the release script.
- A dry run or a failed run makes no tag and no release. Source: user (business spec, criteria 8
  and 12). Enforced by: none (the tag is made in the last step only).
- The release keeps the macOS minimum version check, the app id checks, `checksums.txt` and the
  installer that points at its own tag. Source: user (issue #13, constraints). Enforced by: the
  steps of the release workflow.
- Untrusted text (a pull request title, the "Version" field) reaches a script only through an
  environment variable. Source: external: GitHub Actions security guidance. Enforced by: a unit
  test that scans the workflow files.
- No third-party action and no new Go module. Source: user (issue #13, constraints). Enforced by:
  none.
- The pull request template has no line that starts with `BREAKING CHANGE:`, because the
  description becomes the body of the squash commit. Source: user (business spec, criterion 5).
  Enforced by: a unit test that reads the template.

## Approach

The decision is [0017](../../decisions/0017-releases-from-conventional-commits-with-a-repository-script.md).

- A release script: title check, last stable tag, commits since it, next version, test build
  number, notes, and a check of the "Version" field.
- A pull request workflow that runs the title check.
- The release workflow: Run workflow inputs, a branch check, the script, a dry run summary, the
  build steps of today with the computed version, and the publish step that makes the tag.
- The pull request template: one line on the title format.

## Left to code

The command line of the script, the exact layout of an entry in the notes within the spec, and the
names of the workflow and the job of the title check.

## Assumptions

- The last stable tag is the highest `vX.Y.Z` tag by version, not the newest by date.
- With no stable tag at all, the base is `0.0.0` and every commit counts.

## Decisions

- [0017. Releases from Conventional Commits with a repository script](../../decisions/0017-releases-from-conventional-commits-with-a-repository-script.md)

## Risks

- The workflows cannot run before the merge: the title check and the release are first seen on
  GitHub. The first release after the merge goes as a dry run, then a test build.
- The ruleset requires a check by its job name. A rename of the job blocks every pull request until
  the ruleset changes too.
