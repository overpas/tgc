# Published plugin

## Goal

A Claude Code user who does not know tgc can find it through the plugin tools of Claude Code, and
gets from there to a working setup. Source: user (issue overpas/tgc#57 and the decision board).

## Users and flows

- Find through the repository: the user adds the marketplace `overpas/tgc` in Claude Code and
  installs the plugin `tgc` from it, or does both with one install line.
- Find through the directory: the user adds the plugin on claude.ai, and it comes to their Claude
  Code sessions by itself.
- Set up: the user types `/tgc:setup`, or asks Claude to set up tgc. Claude checks the computer,
  says what is missing and shows the next command. The user runs the command in their own terminal
  and comes back. Claude checks again, until tgc runs, and then shows the first steps in Telegram.
- Find a problem: a user whose tgc has stopped uses the same command. Claude explains the problem
  that tgc reports and shows the fix.
- Publish: the owner submits the plugin in the developer portal, with the steps and the texts that
  the repository holds.

## Acceptance criteria

Marketplace and plugin:

1. A user can add `overpas/tgc` as a marketplace in Claude Code and install the plugin `tgc` from it.
2. The plugin and the marketplace have the name `tgc`, and the label of the plugin is "TGC".
3. The description of the plugin says that the user works with Claude Code sessions from Telegram on
   the phone, and that tgc is not an official Telegram app.
4. The icon of the plugin is a mark of its own, with no logo or mascot of another brand, because the
   directory refuses such an icon. The bot keeps its own picture. Source: user, and external: the
   directory check.
5. The strict check of Claude Code for the directory passes for the plugin, and CI runs it when the
   plugin changes.

Guided setup:

6. On a computer that tgc does not support, Claude says so, names the supported systems and shows
   no install command.
7. When tgc is not installed, Claude shows the requirements, with two-step verification in Telegram,
   and links to the install steps of the README. The plugin holds no command that downloads a
   program, because the directory refuses a set-up step that downloads code. Source: external: the
   directory check.
8. When tgc is installed and not set up, Claude says that the setup signs in to the full Telegram
   account and what it changes on the computer, the add-on included. It asks if the user wants this,
   and shows `tgc setup` only after a yes.
9. When tgc is set up and stopped, Claude shows the last problem and its fix.
10. When tgc runs, Claude says so and shows the first steps in Telegram. It also says that a session
    that was open during the setup takes prompts from Telegram only after `/reload-plugins` or a new
    start.
11. Claude never runs the installer, `tgc setup` or another command that changes the computer in this
    flow, because the user decides what gets installed: the user runs them. Claude runs only checks
    that change nothing. Source: user (board, role).
12. Claude tells the user to type the two-step password only in the terminal, and never asks for it,
    because the text of a session is stored and sent to the model.

Together with the add-on of `tgc setup`:

13. The published plugin takes no prompts from Telegram and sends no files. It holds no hook, no
    tool and no program.
14. `tgc setup`, `tgc uninstall` and the installer do the same as before, also for a user who has the
    published plugin.

Documentation:

15. The README of the repository shows the install line of the plugin, says that the plugin only
    helps with the setup and with problems, and says how to remove it.
16. The plugin has its own README, which says what the plugin does, what tgc is and what it needs,
    and how to install and remove the plugin.
17. The repository holds the steps of the submission for the owner, with the answers on data
    handling that the portal asks for.

## Scope

- In: the marketplace, the plugin with the guided setup, its checks in CI, the README texts and the
  submission steps.
- Out: the submission itself, which the owner does; the official marketplace of Anthropic, which
  takes no submissions through the portal; a change to the add-on or to `tgc setup`; a hint from tgc
  that recommends the plugin; Windows.

## Edge cases and errors

- The program is installed, but its folder is not on the search path: Claude finds it in the default
  install folder and shows the full path in its commands. When Claude does not find it, it asks if
  the user chose another folder.
- Claude cannot see the user's computer, for example in a session in the cloud: Claude says that the
  setup needs Claude Code on the Mac or Linux computer itself.
- The plugin comes from the development branch, and the installer installs the latest release: the
  plugin names only commands and behavior that the latest release has.
- The user has the plugin from the marketplace and from claude.ai: both only help with the setup, so
  no behavior in a session happens twice.

## Security and privacy

- The plugin reads, stores and sends no personal data. Claude reads only the system of the computer,
  whether tgc is installed, and what `tgc status` and `tgc version` print.
- The sign-in, the QR code and the two-step password stay in the terminal of the user.

## Assumptions

- The name `tgc` is free in the directory. Only the portal can check it, with the sign-in of the
  owner.
- The directory accepts a plugin that links to the install steps of a program outside it.

## Platforms

Claude Code on macOS and Linux, the systems that tgc supports.

## Design

[Decision board](https://claude.ai/artifact/CrdsmqWo4RCXFZgsEYjFGP). No screens.
