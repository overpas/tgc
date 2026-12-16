# 0022. Secrets on Linux in the Secret Service

- Status: proposed
- Date: 2026-12-15
- Feature: linux-support

## Context

[0002](0002-secrets-in-keychain.md) keeps the Telegram sign-in and the bot token in the macOS
keychain and puts no secret in a file. On Linux, the secret store of a desktop is the Secret
Service D-Bus API, which GNOME Keyring and KWallet give. It encrypts the items on the disk and
opens them at login. It has no list of trusted programs: while the store is open, each program of
the user reads each item with no question. A machine with no desktop has no Secret Service. The
owner decided on the decision board that tgc refuses the setup there.

## Decision

- On Linux, tgc keeps both secrets in the default collection of the Secret Service, as items with
  the attributes of the service `tgc` and the name of the secret, through the package
  `secretservice` of the module `github.com/keybase/go-keychain`, which 0002 already allows. The
  session with the store uses the encrypted transfer of the Secret Service, not the plain one.
- tgc asks the store to open a locked item, and the desktop may ask the owner for the password.
- Before the QR code, setup checks that the store answers. With no store, setup stops with the
  reason and changes nothing.
- The macOS code of 0002 stays as it is and builds only on macOS.

## Invariants

- No secret of tgc is in a file on Linux either. Why: a readable file is open to each agent of the
  user. Source: user (decision board, no secret store: refuse). Enforced by: the e2e test of 0002,
  run on Linux in CI.
- With no secret store, setup stops before the QR code and writes nothing. Source: user (decision
  board). Enforced by: an e2e test with the stand-in switch that hides the store.
- The sign-out and the uninstall delete both items on Linux. Source: user (business spec,
  criterion 7). Enforced by: the e2e tests of `tgc signout` and `tgc uninstall` with the stand-in
  store, run on Linux in CI.

## Left to code

The item label, the attribute names, the errors that count as "no store", and the wait for the
unlock prompt.

## Alternatives

- A file that only the user reads, with or without a question: servers work, but the sign-in is
  clear text on the disk; the owner refused it on the decision board.
- `github.com/zalando/go-keyring`: a new module, and it speaks only the plain transfer, so the
  secret crosses the bus unencrypted.
- Own D-Bus code: the same protection, but tgc keeps its own code for the key exchange.
- The `secret-tool` program: a program on the search path could take its place, and the secret
  crosses a pipe.

## Consequences

- The Linux build needs no cgo: it is one static file per processor.
- The module `github.com/keybase/dbus` enters `go.mod` as an indirect dependency; tgc does not
  import it.
- On Linux, any program of the owner reads the secrets while the store is open; the README says so.
- The e2e tests use the stand-in store of [0005](0005-test-build-stand-ins.md) on both systems,
  so only a manual check on a Linux desktop tests the real store.
