# Hand a session to the desk and back: technical design

## Constraints and invariants

- Two processes never continue the same session id at the same time. Why: the record of the
  conversation breaks. Source: external: Claude Code (architecture plan, verified facts). Enforced
  by: an e2e test in which a live-session record of Claude Code names the ended session, and the
  message in its topic gets the desk note and starts no process.
- tgc stops only a process that it started for one of its own sessions. Why: the owner works in
  the desk process. Source: user (business spec, security). Enforced by: a unit test of the loop
  for a session of tgc that continues at the desk.
- A failed new start changes nothing that the owner sees except one answer: the topic stays
  closed and keeps its day of deletion. Source: user (business spec, criteria 12 to 15). Enforced
  by: the unit tests of the loop for each refusal.
- A topic that starts again is not deleted while its session is not ended. Source: user (business
  spec, criterion 5). Enforced by: a unit test of the loop that starts a session again after its
  day of deletion was set and runs the deletion timer.
- Only the driver of sessions reads the files of Claude Code and knows its flags. Source: user
  ([0004](../../decisions/0004-package-layout.md)). Enforced by: none.

## Approach

- A message in the topic of an ended record goes through one path for both kinds of records. The
  path checks the text, the conversation id, the folder and the live-session records, then asks
  the driver of owned sessions to continue the session, as for a paused session.
- Only after the driver started the process, the loop opens the topic again, changes the record
  ([0015](../../decisions/0015-ended-sessions-start-again-under-tgc.md)) and gives the message to
  the session as its prompt.
- The desk events keep the conversation id of each desk record current.
- When a desk event belongs to a record that tgc runs, the loop stops the session of tgc with its
  own outcome texts and no end note, and then follows the desk session through the path of
  feature 7 for a session of tgc that continues at the desk.
- The end notes get their new sentences where the loop builds them.

## Left to code

- The texts of the notes, as long as they carry what the spec names.
- The order of the checks before the new start.
- How the stand-in of Claude Code shows a continued desk conversation in the e2e tests.

## Assumptions

- Claude Code continues the conversation of a terminal session and of a desktop app session from
  a process with the print flag and the resume flag. Only the manual check tests it.
- The desktop app keeps the conversation id when the owner opens a session there that tgc
  continued. Only the manual check tests it.
- A desk session that continues a session of tgc reaches the loop within the period of the list
  of live sessions, or sooner through its first hook event.

## Decisions

- [0015. An ended session starts again as a session of tgc](../../decisions/0015-ended-sessions-start-again-under-tgc.md)

## Risks

- Between the start of the desk process and the stop of the process of tgc, both can write the
  conversation when a turn of tgc runs at that moment.
- The desktop app can end the process of an idle session that the owner still sees in the app. A
  message from the phone then moves that session to tgc, and the window of the app shows the new
  messages only after the owner opens the session there again.
- A message in the wrong closed topic starts a session and uses tokens; `/close` ends it again.
- The live-session records and the resume flag of Claude Code are not documented and can change
  with an update of Claude Code.
