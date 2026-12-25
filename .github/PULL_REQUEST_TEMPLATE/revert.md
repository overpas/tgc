Closes #<issue>

<!-- Name each issue on its own line. If the issue must stay open after the merge, write "Part of #<issue>" and say what is left. Delete the line when there is no issue. -->

<!-- The title becomes the commit message on the base branch: `revert: <title of the reverted commit>`. -->

## Summary

<!-- 1-4 points: what changed and why. Name the area that each point touches. -->

-

## Reverted change

<!-- Keep this line and put in the full hash, because the release pairs the two changes by it. -->

This reverts commit <full hash>.

## Reason

<!-- What the change broke, and why a revert is better than a fix. -->

## What stays behind

<!-- Later work that used the change, stored data that it wrote, and releases that already have it, or "Nothing". -->

-

## Test plan

<!-- Check what you ran. Leave unchecked what did not run or must happen after the merge, and say so. -->

- [ ] Gates: integrity, golangci-lint, `go mod tidy -diff`, `go test -race ./...`, e2e tests
- [ ]
