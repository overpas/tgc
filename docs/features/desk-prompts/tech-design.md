# Prompt a desk session from the phone: technical design

## Constraints and invariants

- A message reaches only the session of its topic. Why: else it runs work in a session that the
  owner did not ask for. Source: user (business spec, criterion 18). Enforced by: a unit test of
  the prompt queue and a unit test of the loop with two desk topics.
- A text that starts with `/` never reaches a session. Why: Claude Code refuses it, and the owner
  decided that commands stay at the desk. Source: measured: 2026-12-09; user (decision board,
  commands). Enforced by: a unit test of the loop.
- The account posts nothing for a message from the phone, and a later desk prompt with the same
  text still shows. Source: user (business spec, criteria 8 and 9). Enforced by: a unit test of
  the loop and an e2e test that plays the mod.
- The prompts of a session run in the order of the messages. Source: user (business spec, criterion
  12). Enforced by: a unit test of the prompt queue.
- The waiting note goes only to a message that waits. Source: user (decision board, waiting-note).
  Enforced by: a unit test of the loop for an idle and a busy session.
- Only programs of the owner reach the prompt socket. Source: user (business spec, security).
  Enforced by: a unit test of the socket modes.
- A desk session works as before when tgc does not run: the mod gives up a request quietly and asks
  again later. Source: user (feature 7, criterion 26). Enforced by: none; the manual check covers
  it.
- No test runs the real Claude Code. Source: user (code conventions, testing). Enforced by: the e2e
  test of setup, which reads the log of the fake Claude Code.
- Code outside the session driver uses no Claude Code terms. Source: user (code conventions).
  Enforced by: review.

## Approach

The decisions are in [0013](../../decisions/0013-desk-prompts-through-a-mod.md). Feature 7 already
has the hook socket, the driver of attached sessions and the desk tracker of the loop
([0010](../../decisions/0010-desk-events-through-hooks.md),
[0012](../../decisions/0012-desk-sessions-from-the-live-records.md)).

- Setup and uninstall: the embedded mod and its plugin files, written into the folder of tgc with
  the path of the prompt socket, and registered and unregistered with the `claude` command.
- The driver of attached sessions: a prompt queue for each session, served over a second socket to
  the mods, which finds the desk key of a session id through the live-session records, and which
  reports when a prompt was taken, entered its turn or failed.
- The loop: the message routing of a desk topic (text, command, no text, ended session), the hand
  over to the driver, the waiting note, the answers of the failures, and the match of the next
  prompt event to a handed message.
- The bot client: a reply to a given message for the waiting note.
- The e2e stand-in for Claude Code: the fake answers the `plugin` commands and logs them; the tests
  play the mod with requests to the prompt socket and the prompt events with `tgc hook`.

## Left to code

The request format and paths, the waits and timeouts, the names of the new parts, the place of the
embedded mod in the module, and how setup checks an existing registration.

## Assumptions

- The desktop app loads a plugin from a folder marketplace into each new session, as the reference
  of the mod interface says and as the terminal does (measured 2026-12-09).
- A mod that asked within the last few seconds still runs; a gap of a few seconds between two
  requests is normal.
- Setup with no `claude` command reports that prompts from Telegram are off and finishes the rest.

## Decisions

- [0013. Desk prompts through a Claude Code mod that asks tgc for them](../../decisions/0013-desk-prompts-through-a-mod.md)

## Risks

- The mod interface and the plugin commands are new in Claude Code and can change with an update;
  only the manual check tests them.
- A prompt that waits behind a long turn enters late; the waiting note covers what the owner sees.
- After a restart of tgc, a message in the first seconds can get the answer that the session cannot
  take messages, until the mods ask again.
- When the owner types at the desk the same text as a phone message that still waits, the account
  can skip the post of the desk prompt. Why: the prompt event does not say where a prompt came
  from, so tgc matches by text (measured 2026-12-09). Assumed: a known limit, until the user
  confirms it.
