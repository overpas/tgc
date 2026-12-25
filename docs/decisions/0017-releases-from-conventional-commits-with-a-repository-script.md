# 0017. Releases from Conventional Commits with a repository script

- Status: proposed
- Date: 2026-12-15
- Feature: conventional-commits-releases

## Context

The owner settled on the board: a release starts from Run workflow with "Dry run", "Test build" and
"Version" fields; pull requests merge only by squash merge, so the pull request title is the
message on `main`; a check refuses a title that is not in the format; the notes live only on the
GitHub release; no `CHANGELOG.md` and no local hook. The owner did not take part in the technical
planning, so this record is an assumption.

With the move to the release script of the agent kit, the owner replaced "no local hook": the kit
hook also checks each local commit message. The other points of the board stay.

Facts:

- A tag or a release that a workflow makes with the built-in `GITHUB_TOKEN` starts no other
  workflow (external: GitHub Actions documentation). So a tag made by one workflow cannot start the
  build of the tag-push workflow of today.
- `gh release create <tag> --target <sha>` makes the tag on GitHub when it publishes the release
  (external: GitHub CLI documentation).
- tgc reads only `/releases/latest`, which never returns a prerelease (external: GitHub REST
  documentation).
- The repository already runs Python scripts in the release job, with tests in `scripts/tests`.

## Decision

- The versioning script of the agent kit checks a pull request title and each local commit message,
  and computes the next version and the release notes from the squash commits on `main` since the
  last stable tag. It replaces a script of this repository with the same rules, so that the rules
  live in one place for each project that uses the kit.
- A separate pull request workflow runs the title check when a pull request opens, changes or gets
  a new title. Its job has a stable name, so that the ruleset of `main` can require it.
- The release workflow starts only from Run workflow on `main`, and stops when CI is not green on
  the commit. One run computes the version, builds and checks the archives, and makes the tag only
  in its last step, when it publishes the release with `gh release create --target`.

## Invariants

- A version never goes down, and a test build never counts for the next stable version. Why:
  `tgc update` never installs an older version. Source: user (issue #13, board version-override and
  test-builds). Enforced by: unit tests of the release script.
- A failed or dry run leaves no tag and no release. Source: user (board, release-preview).
  Enforced by: a unit test that scans the workflow files, for the dry run; none for a failed run
  (workflow order).
- Only the job that publishes the release can write to the repository. Why: the build runs code of
  other parties. Source: external: GitHub Actions security guidance. Enforced by: a unit test that
  scans the workflow files.
- The text of a pull request title and of the "Version" field reaches the scripts only through
  environment variables, never inside a shell line. Why: a title is input from any contributor.
  Source: external: GitHub Actions security guidance. Enforced by: a unit test that scans the
  workflow files.
- No third-party action gets the token that publishes the release. Source: user (issue #13,
  constraints). Enforced by: none.

## Left to code

The names of the script commands and the workflow files, the format of the notes entries, and the
split of the work into steps.

## Alternatives

- release-please: a release pull request and a `CHANGELOG.md`, which the board refused; it is a
  third-party action that gets the release token.
- semantic-release: a release on each push to `main`, which the board refused; it adds a Node tool
  chain to the release.
- git-cliff with a script: good notes, but a downloaded tool for a few lines of grouping, and the
  version rules of issue #13 still need code of our own.

## Consequences

- The release rules live in one tested script that the agent kit owns, with no new dependency. A
  change to the rules goes to the kit first.
- The tag-push trigger goes away: test builds also come from Run workflow.
- The repository settings (squash merge only, title and description as the squash message, a ruleset
  that requires a pull request and the title check) change after the merge, by hand with `gh`.
