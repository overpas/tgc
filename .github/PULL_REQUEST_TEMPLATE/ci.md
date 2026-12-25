Closes #<issue>

<!-- Name each issue on its own line. If the issue must stay open after the merge, write "Part of #<issue>" and say what is left. Delete the line when there is no issue. -->

<!-- The title becomes the commit message on the base branch: `ci[(<scope>)][!]: <description>`. For a breaking change, put `!` before the colon, and add a last paragraph that starts with `BREAKING CHANGE:` and tells the user what to do. -->

## Summary

<!-- 1-4 points: what changed and why. Name the area that each point touches. -->

-

## Effect on the checks

<!-- Which jobs run in a different way, and whether the list of required checks must change. -->

-

## Proof run

<!-- The link to the run on the server that shows the change. Until this run is green, the change is not verified. -->

-

## Test plan

<!-- Check what you ran. Leave unchecked what did not run or must happen after the merge, and say so. -->

- [ ] Gates: integrity, golangci-lint, `go mod tidy -diff`, `go test -race ./...`, e2e tests
- [ ]
