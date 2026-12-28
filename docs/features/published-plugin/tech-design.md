# Published plugin: technical design

## Constraints and invariants

The invariants are in [decision 0030](../../decisions/0030-a-published-plugin-beside-the-add-on.md).

- The strict directory check of Claude Code passes for the plugin. Why: the directory refuses a
  submission that fails it. Source: user (issue overpas/tgc#57). Enforced by: the add-on check, with
  the real Claude Code.

## Approach

A folder with a skill, a manifest, a README and an icon, and a marketplace file at the root of the
repository that points to it. The CI filter runs the add-on check when either changes. The program
does not change.

## Left to code

The wording of the texts, and how the tests read the files.

## Assumptions

- A release of tgc with the Linux build comes before the submission to the directory. Until then,
  the skill tells a Linux user what it means when the installer refuses the computer.

## Decisions

- [0030. A published plugin beside the add-on](../../decisions/0030-a-published-plugin-beside-the-add-on.md)

## Risks

- The directory can refuse a plugin that leads to a downloaded program, or hold the picture of the
  bot because it looks like brands of others. The marketplace in the repository works without the
  directory.
