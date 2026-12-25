Closes #<issue>

<!-- Name each issue on its own line. If the issue must stay open after the merge, write "Part of #<issue>" and say what is left. Delete the line when there is no issue. -->

<!-- The title becomes the commit message on the base branch: `refactor[(<scope>)][!]: <description>`. For a breaking change, put `!` before the colon, and add a last paragraph that starts with `BREAKING CHANGE:` and tells the user what to do. -->

## Summary

<!-- 1-4 points: what changed and why. Name the area that each point touches. -->

-

## Behavior that stays

<!-- The behavior that the change protects, and the tests that show it. Say which tests were added before the first move. -->

-

## Impact

<!-- The impact summary of the build. Delete this section when the change has no impact report. -->

## Test plan

<!-- Check what you ran. Leave unchecked what did not run or must happen after the merge, and say so. -->

- [ ] Gates: integrity, golangci-lint, `go mod tidy -diff`, `go test -race ./...`, e2e tests
- [ ]
