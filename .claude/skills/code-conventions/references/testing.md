# Testing

Use the Arrange-Act-Assert pattern, with an empty line between the blocks in unit tests. Use the
/testing-on-the-toilet skill.

## Running tests

Prefer `go test` on the package that you changed for rapid feedback. Run the gates of the
"Verification" part of AGENTS.md before a commit.

## Where a test goes

- A unit test is in a `_test.go` file beside the code, in the package that it tests. It runs in
  parallel with the other tests, so that the race detector of the unit gate checks shared state.
- An end-to-end test is in `e2e/` behind the build tag `e2e`, so that the unit gate stays fast.

## End-to-end tests

- An e2e test must be on point and test the minimum required scenario. Avoid repeating the steps
  that other tests already cover.
- An e2e test uses the program only as a user does, through its command line and its files.
- Each e2e test runs the program on empty temporary directories of the test, so it never touches
  the data of the user: the Claude Code settings, the Keychain or a Telegram account.

## Test naming

A test function name tells the behavior in camel case after `Test`:
`TestBinaryPrintsVersionLine`. A subtest name is a plain phrase with spaces.

## No helper functions in tests

Never define helper functions in a test file — no builders or factories with default arguments, no
shared setup functions. A test case must be readable top to bottom without a jump to another
function to learn what the data is. Verbosity and duplication are the accepted cost; do not "clean
it up" into helpers later, and the lint config turns off the duplication and function length rules
for test files for this reason. A table of cases is data and a fake of an interface is a type, so
both are permitted.

## Test data

- Never create test data with the API under test: the test then checks the code against itself.
- A test checks one behavior that a user or a caller sees, not a constant.

## Where tests are not needed

- Generated code, and wiring code that only connects packages.
- Simple constructors that only redirect to another constructor or function.
- Package-level variables and constants.
- Fakes and other types that fulfill the "helper" role for testing purposes.
