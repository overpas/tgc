# Open a session at the desk from Telegram: technical design

## Constraints and invariants

- The invariants of [0025](../../decisions/0025-a-window-at-the-desk.md) apply.
- A session that waits for the end of its turn keeps all other behavior of a running session. Source:
  user (business spec, criteria 3 to 5). Enforced by: unit tests of the loop for the stop, the close
  and the messages that wait.
- A refused opening changes no state of the session. Source: user (business spec, criteria 8, 9 and
  18). Enforced by: a unit test of the loop for each refusal.
- The button works after a restart of tgc. Why: the owner can tap it days later. Source: user
  (business spec, flows). Enforced by: a unit test of the loop with a tap that no message of this run
  sent.

## Approach

- The command, the button and the end of a turn go through one path in the loop. It checks the
  conversation, the folder and the live-session records, ends the process of tgc when there is one,
  and starts the opening of [0025](../../decisions/0025-a-window-at-the-desk.md).
- The wait for the end of a turn is a mark on the running session, so that it ends with the session.
- The route of a prompt refuses while the topic is opening, so that text and files share one check.
- The data of the button names only the topic. The loop finds the session by it, and removes the
  buttons of a message by the message id that Telegram gives with the tap.
- The desk session takes the topic through the path of
  [session handoff](../session-handoff/tech-design.md).
- The setting is one entry in the table of
  [0021](../../decisions/0021-settings-changes-through-one-table-and-a-lock.md).

## Left to code

The order of the checks, the names, and how the opening state ends.

## Assumptions

- The desk session reaches the loop within the period of the list of live sessions, for the terminal
  and for the desktop app.

## Decisions

- [0025. A window at the desk through the system, outside the process of tgc](../../decisions/0025-a-window-at-the-desk.md)

## Risks

- The window on Linux is not tested on a real desktop before the release.
- A slow computer can need more than a minute until the session shows. A message in that time can
  then start a second process of the session.
