Closes #<issue>

<!-- Name each issue on its own line. If the issue must stay open after the merge, write "Part of #<issue>" and say what is left. Delete the line when there is no issue. -->

<!-- The title becomes the commit message on the base branch: `test[(<scope>)][!]: <description>`. For a breaking change, put `!` before the colon, and add a last paragraph that starts with `BREAKING CHANGE:` and tells the user what to do. -->

## Summary

<!-- 1-4 points: what changed and why. Name the area that each point touches. -->

-

## Proof

<!-- For each new test, the change of production code that makes it fail. For a repaired test, the cause of the flakiness and the number of repeated runs that pass. -->

-

## Test plan

<!-- Check what you ran. Leave unchecked what did not run or must happen after the merge, and say so. -->

- [ ] Gates: integrity, golangci-lint, `go mod tidy -diff`, `go test -race ./...`, e2e tests
- [ ]
