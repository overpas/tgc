# Run in the background: technical design

## Constraints and invariants

- Only one tgc process uses the sign-in at a time: the setup, the sign-out and the uninstall stop
  tgc in the background before they connect to Telegram, and refuse while tgc runs in a terminal.
  Why (inferred): two connections of one sign-in can each write a new copy of it to the keychain,
  and the loop of tgc must not see the chats deleted under it. Source: user (business spec,
  criteria 2, 3, 21 and 29). Enforced by: e2e tests of the setup and the uninstall with tgc in
  the background and in a terminal.
- tgc in the background and tgc in a terminal hold the same lock. Why: two loops answer the same
  bot. Source: user ([feature 1](../session-topic/business-spec.md): a second tgc refuses).
  Enforced by: an e2e test of `tgc` with no verb while tgc runs in the background.
- The uninstall deletes the chats in Telegram before it ends the sign-in, and keeps the sign-in
  when a deletion fails. Why: with no sign-in, tgc cannot delete them. Source: user (business
  spec, criteria 24 and 28). Enforced by: an e2e test with a fake account that refuses a deletion.
- A group and a Community are deleted with the chat deletion call of the account; a Community
  with no chat goes away with that call. A bot is deleted through a conversation with BotFather:
  the delete command, the name of the bot, then the confirmation sentence. Source: measured:
  2026-12-06 (spike a). Enforced by: none; only the manual check tests the real calls.
- A chat that Telegram no longer knows counts as deleted. Why: the owner can delete it by hand.
  Source: user (business spec, criterion 27). Enforced by: an e2e test with a group that the fake
  account no longer has.
- The uninstall reads its answers as lines of the input, and an end of the input is a "no". Source:
  user (business spec, edge cases). Enforced by: an e2e test with empty input.
- No secret in the agent file, the log or a notification
  ([0007](../../decisions/0007-background-run-through-launchd.md)).

## Approach

- The background run is a launchd agent of the owner
  ([0007](../../decisions/0007-background-run-through-launchd.md)), and the e2e tests use a
  stand-in launchd ([0008](../../decisions/0008-standin-launchd.md)).
- The commands of tgc get new verbs for the start, the stop, the status and the uninstall. They
  learn whether tgc runs in the background from launchd and whether it runs in a terminal from the
  lock. A small run file in the folder of tgc records since when tgc runs and the reason of the
  last problem, so that the status can tell the owner.
- The run of tgc sorts its errors into problems that only the owner can fix and other errors. In
  the background, a problem gives a notification, a line in the log, a record in the run file and
  an exit with success.
- The commands that need the app id take it from the environment, else from the agent file, so that
  the owner sets it only in the terminal of the setup.
- The account side gets the calls that delete a chat and a bot, behind the fixed short list of the
  account calls ([0004](../../decisions/0004-package-layout.md)).

## Left to code

- The names of the verbs' messages, as long as they carry what the spec names.
- The format of the run file and when tgc rewrites it.
- The order of the deletions inside Telegram, as long as the sign-out comes last.

## Assumptions

- launchd sends the stop signal at a logout and a shutdown and waits for tgc to pause the sessions
  within the time of the agent file. Only the manual check tests it.
- A keychain question of macOS that shows at login waits for the owner and does not fail the read.
  Only the manual check tests it.

## Decisions

- [0007. A background run through a launchd agent of the owner](../../decisions/0007-background-run-through-launchd.md)
- [0008. A stand-in launchd for the e2e tests](../../decisions/0008-standin-launchd.md)

## Risks

- macOS can block a background item that the owner did not approve, with no clear error to
  `launchctl`.
- The conversation with BotFather can change its texts; the deletion of the bot then fails, and
  the uninstall stops with the sign-in kept.
