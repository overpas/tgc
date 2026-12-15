# Conventional Commits releases

## Goal

Before this feature, the maintainer chooses each version, pushes the tag by hand and gets release
notes that only list the merged pull requests. After this feature, each change on `main` has a
Conventional Commits message, and one button on GitHub finds the next version, makes the tag, builds
the release and writes notes grouped by breaking changes, features and fixes
([issue #13](https://github.com/overpas/tgc/issues/13)).

## Users and flows

- The maintainer owns the repository and starts the releases. A contributor, a person or an agent,
  opens pull requests. Users of tgc see the releases through `tgc update` and the update notice.
- Merge a change:
  1. The contributor opens a pull request with a title in the format
     `<type>[(<scope>)][!]: <description>`, for example `feat(update): stop tgc before an update`.
  2. A check on the pull request refuses a title that is not in the format and says what the
     format is. The contributor edits the title, and the check runs again.
  3. The maintainer merges the pull request. GitHub allows only a squash merge, and the title of the
     pull request becomes the one commit message on `main`.
- See the next release:
  1. The maintainer opens Actions, chooses Release and presses Run workflow with "Dry run" on.
  2. The run page shows the next version and the full release notes. Nothing is published.
- Publish a release:
  1. The maintainer presses Run workflow with "Dry run" off.
  2. The run finds the next version, builds the archives, makes the tag and publishes the GitHub
     release with the notes. Users of tgc get the update notice as before.
- Publish a test build:
  1. The maintainer presses Run workflow with "Test build" on.
  2. The run publishes the next version with a test suffix, for example `v0.2.0-dev.1`, then
     `v0.2.0-dev.2`, as a prerelease. Users of a stable version never see it.
- Choose a version that the commits cannot give, for example `1.0.0`:
  1. The maintainer writes the version in the "Version" field of Run workflow.
  2. The run uses it when it is higher than the last stable version, and stops with an error when
     it is not.
- Turn the rules on, after the merge of this feature:
  1. Claude asks the maintainer, then changes the repository settings with the GitHub command line:
     only squash merge, the pull request title and description as the squash message, and a rule
     on `main` that requires a pull request and the title check, with no bypass.
  2. From then on, a push to `main` without a pull request is refused, also for the maintainer.

## Acceptance criteria

1. A pull request with the title `feat(update): stop tgc before an update` passes the title check.
2. A pull request with the title `Stop tgc before an update`, `feat:` with no description, or an
   unknown type such as `feature: x` fails the title check, and the check output shows the format
   and the permitted types.
3. The permitted types are `feat`, `fix`, `perf`, `refactor`, `docs`, `test`, `build`, `ci`,
   `chore` and `revert`. A scope is optional and is one lowercase word, digits and hyphens
   permitted. A `!` after the type or the scope marks a breaking change.
4. The next version comes from the squash commits on `main` since the last stable tag:
   - a breaking change gives the next major version, or the next minor version while the major
     version is `0`;
   - else a `feat` gives the next minor version;
   - else a `fix` or a `perf` gives the next patch version.
5. A breaking change is a `!` in the title, or a line that starts with `BREAKING CHANGE:` in the
   squash message.
6. When no commit since the last stable tag gives a new version and the "Version" field is empty,
   the run stops with the message that there is nothing to release, and publishes nothing.
7. The release notes have the sections "Breaking changes", "Features" and "Fixes", in this order,
   each only when it has entries, then the install lines of today: the line that installs the
   latest version and the line that installs exactly this version. Each entry has the description,
   the scope when there is one, and a link to its pull request. A breaking change shows only under
   "Breaking changes". A `perf` change shows under "Fixes". The other types do not show.
8. A dry run shows the version and the notes on the run page and makes no tag and no release.
9. A test build gets the next version with `-dev.N`, where `N` is one more than the highest test
   build of that version, starting at `1`. It is published as a prerelease and is never marked as
   the latest release.
10. A test build never changes the next stable version: the next stable version is computed from
    the last stable tag only.
11. The "Version" field accepts only a version of the form `X.Y.Z` that is higher than the last
    stable version. Any other value stops the run with an error before anything is published.
12. A run that fails publishes no release and leaves no new tag.
13. The release keeps its checks of today: the minimum macOS version of each build, the app id
    checks of the build, `checksums.txt` and the installer that points at its own tag.
14. A run on any branch other than `main` stops with an error.
15. The existing history and tags stay as they are. Commits on `main` that are not in the format
    are ignored for the version and the notes.

## Scope

- In: the title check of the pull requests, the Release workflow with Run workflow, "Dry run",
  "Test build" and "Version", the version rules, the grouped release notes, the pull request
  template text about the title format, and the change of the repository settings after the merge.
- Out: a `CHANGELOG.md` file; a local commit message hook; rules for the messages of branch
  commits; a release on each merge; a change to the agent kit; a change to the rules of the agents
  in AGENTS.md (the maintainer runs `/edit-guidelines` for that when needed); a change to the tgc
  executable.

## Edge cases and errors

- The tag of the computed version already exists: the run stops with an error and changes nothing.
- Two release runs start at the same time: the second waits for the first, then computes its
  version from the new state.
- The build fails for one architecture: the run stops, and no tag and no release are made.
- The title of a merged pull request was correct when it merged: an edit of the title after the
  merge does not change the commit on `main`.
- A pull request title is edited: the check runs again on the new title.
- A revert of a feature (`revert: …`) gives no new version on its own and does not show in the
  notes.
- The "Version" field together with "Test build": the run publishes that version with `-dev.N`.

## Security and privacy

- The release keeps the app id and the app hash in the repository secrets, as today.
- Only people with write access to the repository can press Run workflow. The text of the
  "Version" field is checked against the version format before any step uses it.
- No third-party GitHub Action gets the token that publishes the release unless the maintainer
  approves it.
- A test build never reaches users of a stable version, because tgc reads only the latest stable
  release.

## Assumptions

- A `perf` change counts as a fix: it gives a patch version and shows under "Fixes".
- A breaking change shows only under "Breaking changes", not also under its type.
- Test builds use `-dev.N` with a dot, so that `dev.10` sorts after `dev.9`. The old tag
  `v0.0.0-dev1` stays as it is.
- A run with no change that gives a version and with an empty "Version" field publishes nothing,
  also with "Test build" on.

## Platforms

GitHub: the pull requests, the Actions of the repository and its settings. The tgc executable and
macOS behavior do not change.

## Design

Decision board: https://claude.ai/artifact/QvrT99iatoDXpGZyGuqBJX

- Run workflow form of Release: "Dry run" (check box, off), "Test build" (check box, off),
  "Version" (text, empty).
- Dry run page: the next version and the full release notes.
- Title check failure: the title, the format and the permitted types.
