# 0004. The package layout of the plan, with a secret package

- Status: accepted
- Date: 2026-12-06
- Feature: session-topic

## Context

The layout part of the [architecture plan](../architecture-plan.md) names the packages of tgc:
the command, the account side, the bot side, the reconcile loop, the drivers of sessions and the
store. It has no package for the keychain. The code conventions keep the terms of Claude Code
inside a session driver, so that another agent needs only a new driver.

## Decision

Feature 1 follows the layout of the plan and adds one package, `internal/secret`, for the
keychain and its stand-in. The reconcile loop takes the commands of the owner from the bot side
and maps projects to groups and sessions to topics. The list of recent folders is part of the
driver of the sessions that tgc starts, because it reads the records of Claude Code.

## Invariants

- Only the driver of sessions uses the terms and the files of Claude Code. Why: another agent
  then needs only a new driver. Source: user (architecture plan, other agents). Enforced by:
  none.
- Only the account package imports `github.com/gotd/td`, and only the secret package imports the
  keychain module. Why: the account calls stay a fixed short list in one place (architecture
  plan, risks). Source: user. Enforced by: none.

## Left to code

The names of types and functions, the files inside each package, and small helper packages
inside `internal`.

## Alternatives

- A new core package `internal/bridge` for feature 1, with the reconcile loop from feature 7: it
  differs from the plan, and feature 7 would split the work between two packages.

## Consequences

- Feature 7 adds the desk sessions to the same reconcile loop.
