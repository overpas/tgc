# Skills and commands of a session from its topic: technical design

## Constraints and invariants

The decision record holds the invariants. This feature adds one:

- A list message shows and runs only what its session has when the owner taps. Why: an old list must
  not run a command in a session that ended. Source: user (business spec, edge cases). Enforced by: a
  unit test of the loop.

## Approach

The two session drivers give the commands in neutral terms, and the driver for the desk decides which
ones are safe there. The loop builds the groups, the pages and the search, adds the tgc commands, and
routes each command of the owner. The bot part needs only an edit that keeps the name ready to copy.
The mod gets one more waiting request for its list and runs a command in place of a prompt.

## Left to code

The form of the button data, the length of a shown description, and how the loop holds open lists.

## Assumptions

- The Claude desktop app gives a mod the same command calls as the terminal.

## Decisions

- [0032. Commands of a session through the session drivers](../../decisions/0032-session-commands-through-the-drivers.md)
- [0013. Desk prompts through a Claude Code mod that asks tgc for them](../../decisions/0013-desk-prompts-through-a-mod.md),
  with its amendment

## Risks

- A command that gives no text and starts no turn is called done only after a short wait.
- A `/clear` changes the id of a session while events of the old id can still arrive.
