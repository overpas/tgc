# A session topic in the group of its project: technical design

## Constraints and invariants

- The account side uses only the calls that spike a measured, and never reads message content.
  Why: the sign-in has no limits, and the API terms forbid that Claude reads Telegram data through
  the account. Source: user (architecture plan, risks). Enforced by: none.
- Setup creates the Community from its service group, then links the Main chat; never the bot
  chat first. Why: a Community with the bot chat as its first chat failed with
  `CHAT_SAVE_PMC_FAILED`. Source: measured: 2026-12-06 (spike a). Enforced by: the e2e test of
  setup, whose fake account refuses a Community whose first chat is the bot chat.
- Setup may delete the service group after it linked the Main chat. Why: a Community stayed after
  its first group was deleted once a second group was linked. Source: measured: 2026-12-15 (the
  user, in the Telegram app); that measurement had a second group, and the case where only the bot
  chat stays is an assumption in `docs/features/delete-setup-group/business-spec.md` that the
  manual setup on the test account must confirm. Enforced by: none; the manual check on the test
  account.
- Each creation call waits when Telegram answers with a wait, and then repeats. Why: Telegram
  answered a creation directly after another with a wait of about 6 seconds. Source: measured:
  2026-12-06 (spike a). Enforced by: a unit test of the account side with a fake that answers
  with a wait.
- tgc sends the initialize request first to a session that it starts, and ignores a line of a
  type that it does not know. Source: measured: 2026-12-06 (format notes). Enforced by: the fake
  `claude` of the e2e tests, which refuses a user message before the initialize request and sends
  unknown line types.
- A permission request waits for the owner with no time limit. Source: user (business spec).
  Enforced by: none.
- tgc acts only on updates from the user id of the owner. Source: user (business spec). Enforced
  by: an e2e test in which another user sends a message and taps a button.
- No secret is in a file or in the output. Source: user. Enforced by: see
  [0002](../../decisions/0002-secrets-in-keychain.md).
- The release build has no stand-in. Source: user. Enforced by: see
  [0005](../../decisions/0005-test-build-stand-ins.md).

## Approach

- The command has three verbs: setup, run (no verb) and sign-out. The parts follow the layout of
  [0004](../../decisions/0004-package-layout.md).
- The account side signs in with the QR code and the two-step password, makes the bot through
  BotFather, makes groups with topics, adds the bot as an admin and links chats into the
  Community, as the [spike program](../../investigations/references/spike-a-program.go.txt)
  does.
- The bot side polls for updates, drops each update that is not from the owner, and sends texts,
  topics and buttons through the Bot API.
- The reconcile loop maps a command or a message to an action: the folder list, a new group, a
  new topic, a prompt, a permission answer, a close. It keeps the map of topics to live sessions
  in memory and the map of projects to groups in the state.
- The driver of sessions starts Claude Code with JSON lines in and out, sends prompts, reads the
  final text, the errors and the permission requests, answers them and stops the process. It
  also lists the recent project folders from the session records of Claude Code.
- Secrets go to the keychain ([0002](../../decisions/0002-secrets-in-keychain.md)); state and
  settings go to files ([0003](../../decisions/0003-state-and-settings-files.md)); the stand-ins
  live in a test build ([0005](../../decisions/0005-test-build-stand-ins.md)).

## Left to code

- The texts of the messages and of the terminal lines, as long as they carry what the spec
  names.
- The poll timeout, the order of the setup steps after the sign-in, and the names inside each
  package.

## Assumptions

- An approval answers with the input of the request unchanged; the format of an approval is not
  measured. The manual check tests it.
- The topic id of a forum topic comes back from the call that creates it, and a message in a
  topic carries that id, as spike e measured for the Bot API.

## Decisions

- [0001. Telegram modules](../../decisions/0001-telegram-modules.md)
- [0002. Secrets in the keychain](../../decisions/0002-secrets-in-keychain.md)
- [0003. State and settings files](../../decisions/0003-state-and-settings-files.md)
- [0004. Package layout](../../decisions/0004-package-layout.md)
- [0005. Stand-ins in a test build](../../decisions/0005-test-build-stand-ins.md)

## Risks

- Only the manual check tests the real account code and the real keychain.
- The approval form and a session after `/close` resumed at the desk are not measured.
- The daily limit of chat creations is not known; many new projects in one day can meet it.
- The records of Claude Code that give the recent folders are not documented and can change with
  an update of Claude Code.
