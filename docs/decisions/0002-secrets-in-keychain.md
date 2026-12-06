# 0002. Secrets in the keychain through the Security framework

- Status: accepted
- Date: 2026-12-06
- Feature: session-topic

## Context

tgc keeps two secrets: the sign-in of the Telegram account and the bot token. The sign-in has no
limits: who holds it can read the chats of the owner and write as the owner. The Mac runs coding
agents with shell access (architecture plan, risks).

A keychain item has a list of programs that read it with no dialog. The tool
`/usr/bin/security` puts itself on that list when it makes an item, so any program that runs it
can read the item with no question. An item that a program makes through the Security framework
trusts only that program.

## Decision

tgc makes and reads its keychain items through the Security framework, with the module
`github.com/keybase/go-keychain`. The items are generic passwords of the service `tgc`, not
synchronized and readable only when the Mac is unlocked.

## Invariants

- No secret of tgc is in a file, in the terminal output or in a log. Why: a readable file is open
  to each agent on the Mac. Source: user (architecture plan, risks). Enforced by: an e2e test
  that, after setup and a session, finds neither secret in any file under the temporary HOME other
  than the files of the fake keychain.
- tgc never runs `/usr/bin/security`. Why: an item that this tool makes is readable by any
  program with no question. Source: user (decision board). Enforced by: none.
- The sign-out deletes both items. Source: user (decision board). Enforced by: an e2e test of
  `tgc signout` with the fake keychain.

## Left to code

The item names, the error messages, and the handling of a missing item.

## Alternatives

- Own cgo code for the Security framework: the same protection, but tgc keeps its own C code for
  a security feature.
- The `security` tool: no cgo, but any program reads the sign-in with no question.

## Consequences

- tgc needs cgo on macOS.
- A build that is not signed is a new program for the keychain after each build: the first read
  after a build shows a dialog once. The limit of the item to a signed build waits for the release
  build (roadmap feature 13).
- The e2e tests cannot use the real keychain; [0005](0005-test-build-stand-ins.md) gives them a
  fake.
- The module enters the depguard allow list.
