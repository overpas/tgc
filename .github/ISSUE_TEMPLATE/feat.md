---
name: Feature
about: Propose a new feature or a change to a feature
title: ""
labels: enhancement
assignees: ""
---

## Summary

<!-- One or two sentences: what the user can do after this change. Put the key term in bold. -->

## Background

tgc mirrors Claude Code sessions on a Mac to Telegram. It creates a Telegram Community with one forum group per project and one topic per session. The [README](https://github.com/overpas/tgc/blob/main/README.md) describes the behavior that the user sees, and the [architecture overview](https://github.com/overpas/tgc/blob/main/docs/architecture.md) describes the parts.

<!-- Add the context that this feature needs, for example the Main chat or the Telegram APIs. -->

## Current behavior

<!-- What the user sees now. Link the specs and the decision records in docs/ that apply. -->

-

## Proposed behavior

<!-- What the user sees after the change. Say which current behavior stays the same. -->

-

## Prerequisites

<!-- The features that must be implemented first. Give the roadmap feature number. -->

-

## Open questions

The design is not decided yet. Please discuss these questions in this issue before you start the implementation:

-

## Constraints

- A new Go module in `go.mod` needs the agreement of the maintainer, because each module is part of the one executable that users trust.
- The tests run without a phone and without a Telegram account: stand-ins replace the Bot API, the Telegram account and Claude Code ([decision 0005](https://github.com/overpas/tgc/blob/main/docs/decisions/0005-test-build-stand-ins.md)). Each new behavior needs a test with these stand-ins.

<!-- Add the limits that come from Telegram, macOS, security or the decision records. -->
