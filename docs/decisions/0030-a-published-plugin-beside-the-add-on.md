# 0030. A published plugin beside the add-on

- Status: proposed
- Date: 2026-12-28
- Feature: published-plugin

## Context

A Claude Code user must be able to find tgc through the plugin tools of Claude Code. The owner
settled on the board: a guided setup where the user runs each command, a published plugin with a
job separate from the add-on of [decision 0013](0013-desk-prompts-through-a-mod.md), the name `tgc`
for the plugin and the marketplace, and the picture of the bot as the icon. The owner did not take
part in the technical planning, so the other points of this record are assumptions.

Facts:

- A repository is a marketplace when it holds the marketplace file in the folder `.claude-plugin`
  at its root. An entry can name a subfolder, and a user who installs the plugin gets only that
  folder (external: Claude Code documentation).
- The directory of Anthropic refuses a plugin with a hook from a publisher that is not Verified
  (external: Claude Code documentation).
- The directory follows a branch or a tag of the repository and reads one plugin folder
  (external: directory documentation).
- Measured on 2026-12-28 with Claude Code 2.1.358 in an empty home folder: a plugin `tgc` from a
  marketplace `tgc` and the add-on `tgc` from the marketplace `tgc-local` install side by side, and
  both stay on. The strict directory check passes for a plugin with only a skill once it has an icon.

## Decision

- The repository is the marketplace. The published plugin is a folder of its own at the root of the
  repository, and it holds only text and the icon: one skill, the manifest and a README.
- The skill tells Claude which read-only checks to run and which command to show to the user for
  each result. The program and the add-on do not know the published plugin.
- The tests of the published plugin are with the tests of the add-on, so that the check with the
  real Claude Code covers both and no test file gets to the users.

## Invariants

- The published plugin holds no hook, no tool, no server and no program. Why: a user with both
  plugins must not get the same behavior twice, and the directory refuses hooks. Source: user
  (board, relation). Enforced by: a unit test that lists the files of the plugin folder.
- The name of the plugin and the name of the marketplace never change. Why: an installed plugin is
  recorded under both names, and a rename breaks the install. Source: external: Claude Code
  documentation. Enforced by: a unit test of the manifest and the marketplace file.
- The skill tells Claude to run no command that changes the computer. Source: user (board, role).
  Enforced by: none; a session follows the text.

## Left to code

The wording of the skill, the order of its checks, and the split of the texts between the skill and
the README.

## Alternatives

- One published plugin that also does the work of the add-on: the directory refuses it, and it and
  the program would update at different times.
- `tgc setup` removes the published plugin: tgc would remove something that the user installed.
- A separate repository for the marketplace: the issue asks for this repository, and two
  repositories drift.
- The published plugin inside the folder of the add-on: the add-on is embedded in the executable,
  so each text change of the plugin would change the program.

## Consequences

- A change of the plugin reaches users from `main`, before the next release of tgc. The texts can
  name only what the latest release has.
- Each change of the plugin raises its version, or installed copies stay as they are.
- Only a session with the real Claude Code shows how Claude follows the skill; the automated tests
  check the files.
