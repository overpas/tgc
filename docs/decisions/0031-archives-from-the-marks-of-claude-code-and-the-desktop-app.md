# 0031. Archives from the marks of Claude Code and the desktop app

- Status: proposed
- Date: 2027-01-01
- Feature: archived-session-topics

## Context

tgc deletes the topic of a session that the owner archived at the desk (business spec, criteria 1 to
11). No hook of Claude Code reports an archive, so tgc must read it from files. The owner did not take
part in the technical planning, so this record is an assumption.

Facts measured on 2027-01-01 on macOS with Claude Code 2.1.358:

- Claude Code keeps an archive mark beside the conversation of a session. It holds the state and the
  time of its last change. The mark of a session that is taken out of the archive can stay with the
  state "not archived".
- The Claude desktop app keeps a record of each of its sessions in its application support folder. It
  holds the archive state, the time of its last change, the key of the session and the id of its
  conversation.
- No source has each archive: 22 of 39 archived sessions of the desktop app had no mark of Claude Code,
  and 39 marks of Claude Code had no record of the desktop app.
- Neither source changes when the owner continues to work in an archived terminal session. The desktop
  app itself treats a mark as void when the conversation was used later.
- The conversation file changes after an archive also when nobody uses the session.

## Decision

- The driver of attached sessions reads both sources and answers which of the asked sessions are
  archived, and since when. The loop knows neither file.
- The newest change of state wins. When both sources say archived, the date of the desktop app counts.
- An archive is void when a turn began after it: the conversation holds a prompt after the archive and
  an answer of Claude to it. A command such as the exit of the terminal has no answer, so it does not
  void an archive.
- The driver gives no archive for a session that a live process runs at the desk.
- The loop asks on the short period of the live-session list and at its start, only for ended and
  paused sessions, and only when topics are not kept for good. An archived topic goes through the same
  deletion as a topic whose time is over.
- The state file holds the time of the first start with this feature. An archive from before that time
  does not delete a topic early. The version of the state file stays 2.

## Invariants

- An archive deletes no topic while the session runs, under tgc or at the desk. Why: the owner needs
  the topic of work that runs. Source: user (business spec, criterion 3). Enforced by: a unit test of
  the loop with an open session, and a unit test of the driver with a live process.
- An archive deletes no topic with `keep-days: never`. Why: a deleted topic cannot be restored. Source:
  user (business spec, criterion 4). Enforced by: a unit test of the loop.
- An archive from before the first start with this feature deletes no topic early, also after a later
  restart. Source: user (business spec, criterion 5). Enforced by: a unit test of the loop.
- A mark that tgc cannot read, or that has no date or a date in the future, is no archive. Why: a wrong
  guess deletes a topic for good. Source: user (business spec, edge cases). Enforced by: a unit test of
  the driver.
- tgc never writes to the files of Claude Code or of the desktop app for this feature. Why: a wrong write
  can damage the sessions of the owner. Source: user
  (business spec, security). Enforced by: none.

## Assumptions

- The Claude desktop app on Linux keeps its records in its folder below the configuration folder of the
  user. Without them, the mark of Claude Code is the only source.
- When tgc sees only the end of a long conversation and all of it is newer than the archive, the session
  counts as used after the archive.

## Left to code

The names, how the driver avoids a second read of unchanged files, and how much of a conversation it
reads.

## Alternatives

- Only the mark of Claude Code: one source for both systems, but it misses more than half of the
  archives of the desktop app.
- Only the records of the desktop app: they miss the archives of terminal sessions that the app has no
  record for.
- A hook of Claude Code: no reading of files, but no hook reports an archive.
- The time of the last prompt in the state of tgc: no reading of the conversation, but tgc does not see
  the prompts of the time when it does not run, and would delete the topic of a session in use.
- A list of the archived sessions at the first start, in place of a time: it grows with the history of
  the owner and gives nothing more.

## Consequences

- Both formats have no documentation. When an update of Claude changes them, no topic goes early and the
  keep time applies, with no message to the owner.
- After a return to a build without this feature and a new update, the time of the first start is the
  one of the later update.
