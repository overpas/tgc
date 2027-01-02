# 0032. Commands of a session through the session drivers

- Status: proposed
- Date: 2027-01-01
- Feature: session-commands

## Context

The owner sees the skills and commands of a session in its topic and runs them from there
([business spec](../features/session-commands/business-spec.md)).
[0013](0013-desk-prompts-through-a-mod.md) kept commands at the desk, because Claude Code refuses a
submitted text that starts with `/`. The owner changed that decision. The owner did not take part in
the technical planning, so this record is an assumption.

Facts measured on 2027-01-01 with Claude Code 2.1.358, in the terminal and in sessions with
stream-json input, against a stand-in of the model:

- A mod can list the commands of its session, also while Claude works. Each one has a name, a
  description and a source: built in, plugin, MCP server, or a file of the user or the project. The
  list holds no aliases, but a run accepts them.
- A mod can run a command of the session by its name. The run waits until the session is idle, and
  runs keep their order. For a skill it returns when the turn starts, and the prompt hook gets the
  name and the arguments with a `/` before them. For other commands no prompt hook runs, and the
  result has the text of the command, a note for the model, or nothing.
- Some built-in commands open a window in the terminal, and the run returns only when somebody closes
  it. The list does not say which ones. Some do this only when they get no argument.
- After `/clear` the session has a new id. The process, its live-session record and the mod stay, and
  the record has the new id. The end hook runs with the old id.
- A stream-json session gives its commands in the answer to the start request and again in a message
  when they change. It runs a command that it gets as a usual message. After `/clear` the result has
  the new id, and the conversation file has this id.

## Decision

- Both drivers give the loop the commands of a session in neutral terms: a name, a description and an
  origin, which is the owner or the project, a plugin, or the agent itself.
- The mod gives its list to tgc in a request that waits, beside the request for prompts, and sends it
  again when the wait ends. The driver of attached sessions keeps the last list. A session whose mod
  sent no list cannot take a command.
- The driver of attached sessions hands a command to the mod in the same queue as the prompts, as a
  name with arguments. The mod runs it with the command call of Claude Code and reports the text, the
  note and the id of the session after the run.
- The driver of attached sessions holds the built-in commands that passed a test at the desk. It
  refuses each other built-in command and each name that is not in the list of the session.
- When a command ends and no turn starts for it in a short time, the loop shows its text, or says that
  it is done.
- After a `/clear` from the phone, the loop moves the record of the session to the new id, in the same
  topic. For a session that tgc runs, the record also keeps the id that its process started with.

## Invariants

- A built-in command that is not known to finish on its own never reaches a session at the desk. Why:
  a window at the desk blocks the session until somebody closes it there. Source: user (business
  spec, criterion 16). Enforced by: a unit test of the driver of attached sessions.
- A command reaches only the session of its topic. Source: user (business spec, security). Enforced
  by: a unit test of the prompt queue.
- Commands and prompts of one session leave the queue in the order in which the owner sent them.
  Source: user (business spec, criterion 12). Enforced by: a unit test of the prompt queue.
- The name of a tgc command always runs the tgc command. Why: a skill must not take a command such as
  `/stop` away from the owner. Source: user (business spec, criterion 13). Enforced by: a unit test of
  the loop.
- A `/clear` from the phone never closes the topic, and the session continues the fresh conversation
  later. Why: with no topic, the owner cannot reach the session from the phone. Source: user (business spec, criteria 19 and 20). Enforced by: unit tests of the loop for
  both kinds of session.
- At its start, tgc still finds and stops a process that it left behind after a `/clear`. Why: two
  processes on one conversation damage it. Source: external: Claude Code. Enforced by: a unit test of
  the recovery.

## Left to code

The names of the routes and fields, the waiting times, the size limits, the list of tested commands,
the texts of the buttons, and the split into functions.

## Alternatives

- The text of the command as a submitted prompt: Claude Code refuses it.
- tgc reads the files of skills and commands itself: it must copy the rules of Claude Code for
  plugins, folders and settings, and it cannot know the commands of MCP servers.
- Every built-in command runs, with a hint when no answer comes: the owner decided against it.
- The mod decides which commands are safe: the tests do not run the mod, so the rule would have no
  test.
- The record keeps its first id after `/clear` and holds the new conversation beside it: each lookup
  by the id of a session must then look at two fields.

## Consequences

- A new built-in command of Claude Code stays refused at the desk until somebody tests it and adds it.
- A plugin command that runs code can still open a window at the desk.
- Sessions that run during the update take commands after `/reload-plugins` or a new start.
- The command calls of a mod belong to Claude Code and can change with an update. Only the manual
  check tests the mod itself.
