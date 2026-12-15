# Settings command: technical design

## Constraints and invariants

- The reader, the Mac command and the bot command take the names, the limits, the common values
  and the messages from one table. Why: they must not disagree, and a new setting must reach both
  commands with no extra work. Source: user (issue #24, constraints). Enforced by: a unit test of
  the settings store that walks the table.
- No setting name holds a space, and the reader takes the old name `keep days`. Source: user
  (board, setting-names). Enforced by: a unit test of the settings reader.
- A write never leaves a half-written file, and two writes at the same time keep both changes.
  Source: user (decision 0003; issue #24, constraints). Enforced by: unit tests of the settings
  store.
- A bad value changes nothing. Source: user (business spec, criteria 7 and 19). Enforced by: unit
  tests of the settings store and of the loop.
- The running tgc uses a changed file within 10 seconds, and keeps its values when the file is
  bad. Source: user (board, mac-apply; business spec, criteria 11 and 12). Enforced by: a unit test
  of the loop and an e2e test.
- Only the Main chat answers `/settings` and takes a typed value. Source: user (board, where).
  Enforced by: unit tests of the loop.
- The settings file stays in the tgc folder that the store finds. Why: the Linux work moves that
  folder for each platform in one place. Source: user (release coordination with the Linux
  work). Enforced by: none.
- No test runs a real Telegram account. Source: user (decision 0005). Enforced by: the e2e
  stand-ins.

## Approach

The decisions are in [0021](../../decisions/0021-settings-changes-through-one-table-and-a-lock.md).

- The settings store: the table, the reader on the table with the old name, a list of the current
  values, and a change of one setting under a lock of its own.
- The command line: a `settings` verb that lists or changes one setting through the store.
- The loop: the `/settings` command and its buttons in the Main chat, the wait for a typed value,
  the reload on a timer, and the notice for a bad file.
- The README: the Settings section with `tgc settings`, `/settings` and `keep-days`.

## Left to code

Names, the callback data format, the timer period up to 10 seconds, the settings lock file name
and the order of the lines in the list.

## Assumptions

- The content of a file of some lines is cheap to read every few seconds.
- No one else writes the settings file under the lock name.

## Decisions

- [0021. Settings changes through one table, a write lock and a reload](../../decisions/0021-settings-changes-through-one-table-and-a-lock.md)

## Risks

- The wait for a typed value takes Main chat text until it ends; a later feature that sends Main
  chat text elsewhere must check it first.
- Parallel branches add decision records; the number of this record can change at a rebase.
