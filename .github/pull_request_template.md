Closes #<issue>
<!-- The PR title becomes the squash commit message on main and must follow `<type>[(<scope>)][!]: <description>`. Types: feat, fix, perf, refactor, docs, test, build, ci, chore, revert. A breaking change gets `!` in the title. -->
<!--
GitHub closes the issue when this PR merges into main. Name each issue on its own line: "Closes #1", "Closes #2".
If the issue must stay open after the merge, write "Part of #<issue>" instead, and say what is left.
-->

## Summary

<!-- 1-4 points: what changed and why. Name the files or the area that each point touches. -->

-

## Test plan

<!-- Check what you ran. Leave unchecked what must happen after the merge, and say so. -->

- [ ] Gates: integrity, golangci-lint, `go mod tidy -diff`, `go test -race ./...`, e2e tests
- [ ]
