---
name: pull-request
description: Create the pull request of the current branch, or update the open one, from the template of its commit type, with the impact summary of the build when there is one. Use when a finished branch needs a pull request, or when the user calls /pull-request.
argument-hint: "[title]"
---

# Pull request

Give the reviewer the facts that a change of this type needs. With squash merge the text is also the
commit message on the base branch, so it describes the result and not the steps.

## 1. Branch

- Stop when the repository has no remote, and say so. Commit all work first, then push the branch.
- The base is the base branch of the Git rules of AGENTS.md, or the one that the user names.

## 2. Title and template

- Write the title in the format of the Git rules of AGENTS.md. Its type is the one that tells
  the user of the product most about the branch. For a revert, use the title of the revert commit.
- Take the first file that exists: `.github/PULL_REQUEST_TEMPLATE/<type>.md`, then
  `.github/pull_request_template.md`. Without a template, write the sections Summary and Test plan.

## 3. Text

Write the text to a file in the scratchpad directory.

- Fill each section from the plan, the diff and the results of the gates. Do not write a claim that
  you did not check, because the reviewer relies on it.
- In the test plan, check only what ran and passed on the head commit. Leave the rest unchecked, with
  the reason.
- Name the issue only when the task has one. Else delete that line.
- Delete each template comment and each section that does not apply, because they stay in the commit
  message.
- Put no private text and no secrets in it.
- Keep each `BREAKING CHANGE:` footer of the branch as a last paragraph of its own, and each line
  `This reverts commit <full hash>.`, because the release reads them.

## 4. Impact

The presence of this section follows the build and not the type, because the kind of the build decides
if there is an impact report.

- When the result of the build has an `impact` path, put the text of `summary.md` from the same folder
  in the place of the Impact section, or before the test plan when the template has none. Add the link
  of the published report as its last point.
- Else delete the section. Do not start an analysis for the pull request.

## 5. Create or update

- Without an open pull request for the branch, run
  `gh pr create --base <base> --title "<title>" --body-file <file>`.
- With an open one, change its text with `gh pr edit --body-file <file>`. Keep what other people
  wrote in it, and replace the results and the Impact section with those of the head commit.
- When the remote is not on GitHub, use the tool of its host. Without one, give the user the title and
  the text.
- Report the link, and a key behavior that is not verified. The test plan holds the smaller gaps.
