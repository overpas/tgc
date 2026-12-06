# 0005. Stand-ins in a test build

- Status: accepted
- Date: 2026-12-06
- Feature: session-topic

## Context

The build checks each feature with no phone and no real account, so feature 1 makes stand-ins
for the bot side of Telegram, for the account side and for Claude Code (roadmap). An e2e test
uses tgc only through its command line and its files, on empty temporary folders, and never
touches the Claude Code settings, the keychain or a Telegram account (testing conventions).

A switch for the address of the Bot API lets a program that sets it make tgc send the bot token
to another server. A switch that moves secrets to a file undoes
[0002](0002-secrets-in-keychain.md).

## Decision

Files behind the build tag `standin` hold a fake account and a fake keychain, which keep their
data in files under the temporary HOME, and the switch for the address of the Bot API. The e2e
tests build tgc with that tag. A fake Bot API server in the test plays the owner, and a fake
`claude` program first on the PATH speaks the format of the
[format notes](../investigations/owned-session-format.md).

## Invariants

- The release build has no stand-in and no test switch. Why: a switch lets another program on
  the Mac take the bot token or move secrets to a file. Source: user (decision board). Enforced
  by: an e2e test that builds tgc without the tag and finds none of the switch names in the
  binary.
- An e2e test never touches the real keychain, a real Telegram account or the Claude Code
  settings of the user. Source: user (testing conventions). Enforced by: the `standin` tag on the
  binary that the e2e tests build, and a temporary HOME.

## Left to code

The file format of the fakes, the names of the switches, and how the fake account plays the scan
of the QR code.

## Alternatives

- The MTProto test server of `gotd/td`: the test answers each account call by hand, and the
  release build keeps an address switch.
- No e2e test for setup, with a file store chosen by an environment variable: setup and sign-out
  lose their e2e tests, and the release build gets a switch that moves secrets to a file.

## Consequences

- Only the manual check on a real phone tests the real account code and the real keychain.
- The real account code stays thin and follows the calls of spike a (roadmap).
