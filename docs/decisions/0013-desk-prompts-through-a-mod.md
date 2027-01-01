# 0013. Desk prompts through a Claude Code mod that asks tgc for them

- Status: proposed
- Date: 2026-12-09
- Feature: desk-prompts

## Context

Feature 8 runs a message from the phone in a live desk session. The architecture plan gives this job
to a small JavaScript mod of tgc that Claude Code loads into each session and that submits the text
as a prompt of the owner. Hooks cannot do it: a hook runs only when the session does something, so
an idle session never asks. The owner did not take part in the technical planning, so this record
is an assumption.

Facts of spike b (2026-12-05) and of a terminal measurement on 2026-12-09 with Claude Code 2.1.337:

- A mod submits a text as a prompt of the owner in a terminal session and in a desktop session.
  The prompt hooks run for it; Claude reads it as the words of the owner.
- A plugin from a folder marketplace (`claude plugin marketplace add <folder>`, then
  `claude plugin install`) loads its mod into each session that starts after the install, with no
  question to the owner. A session that ran before the install does not load it until
  `/reload-plugins` or a new start.
- `claude plugin marketplace add` writes the marketplace into the user settings of Claude Code,
  also for an install in a narrower scope. `claude plugin marketplace remove` deletes it; the
  copy of the plugin in the plugin cache of Claude Code stays.
- A mod reaches a Unix socket with an HTTP request and can wait for an answer for minutes.
- The submit waits while Claude works and resolves when the prompt enters its turn. Prompts that
  wait run one after another, in order.
- The input of the prompt hook for such a prompt is the same as for a typed prompt: it does not
  say where the prompt came from.
- Claude Code refuses a submitted text that starts with `/`.

## Decision

- tgc ships the mod as a Claude Code plugin named `tgc`, embedded in the executable. `tgc setup`
  writes the plugin and a folder marketplace into the folder of tgc and registers them with the
  `claude plugin` commands for the user. `tgc uninstall` unregisters them and removes the copy in
  the plugin cache.
- The mod asks tgc for the prompts of its own session: it sends HTTP requests over a second Unix
  socket in the folder of tgc, with its session id, and each request waits until tgc has a prompt
  for that session or a short time passes. It submits each prompt as the words of the owner, waits
  until the prompt enters its turn, reports the result, and asks again.
- The driver of attached sessions keeps one queue of prompts for each session and serves the
  requests of the mods. A session whose mod did not ask for some seconds cannot take a prompt.
- The loop hands a message of the owner in a live desk topic to the driver, and replies with the
  waiting note when Claude works on a turn or an earlier message waits. It keeps the text of each
  handed message and opens the turn of the next prompt event with the same text without a post of
  the account.

## Invariants

- A message reaches only the session of its topic, and the mod gets only the prompts of the session
  id that it sends. Why: a prompt in another session runs work that the owner did not ask for there.
  Source: user (business spec, criterion 18). Enforced by: a unit test of the prompt queue with two
  sessions, and a unit test of the loop with two desk topics.
- Only programs of the owner can ask for prompts: the socket has the mode 0600 in a folder with the
  mode 0700. Why: a prompt carries the words of the owner. Source: user (business spec, security).
  Enforced by: a unit test that checks the modes.
- The prompts of one session leave the queue in the order in which the owner sent them. Source: user
  (business spec, criterion 12). Enforced by: a unit test of the prompt queue.
- The account posts nothing for a message that the owner sent from the phone, and a later prompt
  typed at the desk with the same text still shows. Source: user (business spec, criteria 8 and 9).
  Enforced by: a unit test of the loop, and an e2e test that plays the mod.
- The tests never run the real Claude Code: the tests of setup and uninstall put the fake Claude
  Code first on the path. Why: a real run changes the settings of a real user. Source: user (code
  conventions, testing). Enforced by: the e2e test of setup, which reads the log of the fake.
- tgc never submits a text that starts with `/` as a prompt. Why: Claude Code refuses it (measured
  2026-12-09). Amended 2027-01-01: the owner first decided that commands stay at the desk, and then
  decided that they run from the topic, as commands
  ([0031](0031-session-commands-through-the-drivers.md)). Source: user. Enforced by: a unit test of
  the loop.

## Left to code

The paths and the format of the requests and answers, the time that a request waits, the time after
which a silent mod counts as gone, the time that a prompt waits in the queue, how setup finds the
`claude` command and checks that the plugin is already registered, and the layout of the embedded
mod files.

## Alternatives

- The plugin folder in the environment block of the Claude Code settings
  (`CLAUDE_CODE_PLUGIN_DIRS`): tgc edits the settings already, but this way is for plugins under
  development and was not measured.
- The plugin entries written directly into the Claude Code settings: no `claude` command at setup,
  but it was not measured whether Claude Code loads a plugin that it did not install.
- The mod runs the tgc executable and reads prompts from its output: the same path as the hooks,
  but one long child process for each session, and process calls of a mod were not measured.
- The socket of the hooks: it takes one event and answers nothing, so a mod cannot wait on it for a
  prompt.

## Consequences

- `tgc setup` needs the `claude` command; without it, setup reports that prompts from Telegram are
  off and continues.
- Sessions that run during the first setup take prompts only after `/reload-plugins` or a new
  start.
- Only the manual check on a real phone and a real desk tests the mod itself; the build tests a
  stand-in that asks the socket as the mod does.
- The plugin and the mod format belong to Claude Code and can change with an update.
