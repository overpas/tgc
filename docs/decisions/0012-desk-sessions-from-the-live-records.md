# 0012. Desk sessions found from the live-session records

- Status: proposed
- Date: 2026-12-09
- Feature: desk-sessions

## Context

The owner changed feature 7 to a full mirror: each live interactive session at the desk that has a
conversation gets its topic at once, also an idle session and a session that runs when tgc starts
(business spec, criteria 5 to 9). Hook events come only when a session does something, so the
hooks of [0010](0010-desk-events-through-hooks.md) alone cannot find an idle session. The owner did
not take part in the technical planning, so this record is an assumption.

Facts measured on 2026-12-09 with Claude Code 2.1.337:

- Each live interactive session, in the terminal and in the desktop app, has a live-session record
  in the Claude Code folder of the user, named by the id of its process.
- A session has a conversation file in the projects folder of Claude Code, under the folder of the
  session with each character that is not a letter or a digit changed to `-`, named by the session
  id. All 7 live desktop sessions had one. A new terminal session with no prompt had a record and
  no conversation file.
- `claude agents --json` lists the same interactive sessions as the records, and background agents
  with no process id.
- Sessions that run when the hooks are added to the settings start to send the events at once.

## Decision

- The driver of attached sessions lists the live sessions from the live-session records. The loop
  asks it on a short period while tgc runs, and at the start of tgc.
- A listed session is a desk session by the rule of 0010, its kind in the record is interactive,
  its process lives, its folder is not a temporary folder, and its conversation file exists.
- The loop makes the group and the topic of each listed desk session that has none, through the
  same paths as for a prompt. The topics go through the send queue of the group.
- tgc does not read `claude agents --json` and does not watch the folder for changes.

## Invariants

- A process with no conversation file gets no topic. Why: its topic would have nothing to show.
  Source: user (decision board, topic-start). Enforced by: a unit test of the driver with a record
  and no conversation file.
- A topic that the list makes for a session with earlier work starts with "Followed from now. The
  earlier work is at the desk."; a topic that a prompt makes has no such message. Source: user
  (business spec, criterion 8). Enforced by: a unit test of the loop for each of the two cases.
- The list never makes a topic for a session whose topic the owner deleted, until its next prompt.
  Source: user (business spec, edge cases). Enforced by: a unit test of the loop.
- The list makes no topic when the hooks of tgc are missing. Source: user (business spec,
  criterion 2). Enforced by: an e2e test that starts tgc with a live record and no hooks.
- Background agents get no topic. Source: user (decision board, background-agents). Enforced by:
  the source: tgc reads only the live-session records, which list no background agent.

## Left to code

The period of the list, how the driver finds the conversation file, and how the loop tells a
session whose first prompt comes now from a session with earlier work.

## Alternatives

- A watch of the records folder: a new list at once, but the standard library has no file watch
  on macOS, and a new dependency needs a lint change.
- `claude agents --json`: one call gives all sessions, but it starts a Claude Code process on each
  call, its output is not documented, and it adds only background agents, which stay out.
- Topics only from hook events: no reading of records, but an idle session never shows.
