# Delete the topic of an archived session: technical design

## Constraints and invariants

- Only the drivers read the files of Claude Code and of the desktop app. Why: another agent then needs
  only a new driver. Source: user ([0004](../../decisions/0004-package-layout.md)). Enforced by: none.
- Topics are deleted through the send queue of their group. Why: the limits of Telegram hold for each
  call. Source: user ([0006](../../decisions/0006-sessions-in-the-state.md)). Enforced by: the unit
  tests of the send queue.
- The invariants of
  [0031](../../decisions/0031-archives-from-the-marks-of-claude-code-and-the-desktop-app.md).

## Approach

The loop gives the driver of attached sessions the sessions that do not run, and gets back the ones that
are archived with the time of the archive. It deletes their topics on the path that already deletes a
topic after the keep time, with the same retry, the same removal of the received files and the same
guard for a window that opens. A session that runs again later has no record any more, so the list of
the live sessions makes its new topic as for each other desk session.

## Left to code

The names, the call between the loop and the driver, and the form of the time in the state.

## Assumptions

- The reads are fast enough for the loop on each period, because the driver reads only changed files and
  asks only for sessions that do not run.

## Decisions

- [0031. Archives from the marks of Claude Code and the desktop app](../../decisions/0031-archives-from-the-marks-of-claude-code-and-the-desktop-app.md)

## Risks

- The tests use files that copy the measured formats, so only a manual check with the real desktop app
  shows that an archive arrives.
