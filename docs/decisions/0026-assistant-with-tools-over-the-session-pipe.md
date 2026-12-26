# 0026. The assistant calls tgc through the pipe of its own process

- Status: proposed
- Date: 2026-12-26
- Feature: main-chat-assistant

## Context

Free text in the Main chat goes to an assistant that starts, lists and stops sessions
([business spec](../features/main-chat-assistant/business-spec.md)). The assistant needs a program
that runs it and a way to call tgc. The owner did not take part in the technical planning, so this
record is an assumption.

Facts, measured on 2026-12-26 with Claude Code 2.1.358 in `claude -p` with stream-json input:

- An MCP server of the type `sdk` in `--mcp-config`, also named in the `initialize` request, has no
  process of its own: Claude Code sends each MCP message as an `mcp_message` control request on its
  output and reads the answer from its input.
- With `--tools ""`, `--strict-mcp-config` and an empty `--setting-sources`, the tool list holds only
  the tools of that server, and no plugin of the user loads.
- With `--no-session-persistence`, Claude Code writes no conversation file.
- Claude Code still writes a live-session record for the process, of the same kind as for a session
  at the desk.
- `set_model` changes the model in the middle of a conversation, which continues.
- With the Haiku model, seven requests of an owner gave the correct tool calls, with two projects of
  the same name, a desk session and a session name that held an instruction among the data.

## Decision

- The assistant is one more process of the driver for the sessions that tgc runs. The driver gets a
  second way to start a process: with instructions and a list of tools from the caller, with the
  small model, with no built-in tool, no user setting, no plugin and no saved conversation.
- The driver answers the protocol part of the MCP messages. It gives a tool call to its caller as an
  event, and the caller answers it, as for a permission request. The loop thus runs each action
  itself, on the same paths as the commands of the owner.
- The loop holds the assistant apart from the sessions: it has no topic and no record in the state.

## Invariants

- The assistant has only the tools that tgc gives it. Why: it reads names that the owner did not
  write, so a name that misleads it must not reach files, commands or the web. Source: user
  (business spec, security). Enforced by: a unit test of the arguments that start the process.
- No other session gets these tools. Why (inferred): a session that works with untrusted files could
  stop the other sessions or start new ones. Enforced by: a unit test of the arguments that start a
  usual session.
- The assistant starts a session only in a folder of the recent projects, and tgc checks this itself.
  Source: user (business spec, criteria 8 and 9). Enforced by: a unit test of the loop.
- tgc never follows the process of the assistant as a session at the desk. Source: user (business
  spec, criterion 22). Enforced by: a unit test of the loop.
- The assistant starts only after a message of the owner. Source: user (decision board). Enforced by:
  a unit test of the loop.

## Left to code

The names, the descriptions and the results of the tools, the text of the instructions, the working
folder of the process, and the split into functions.

## Alternatives

- Tools in the tgc add-on, as the send tool of
  [0016](0016-files-through-the-bot-and-the-add-on.md): each session of the owner loads the add-on, so
  each one gets the tools, and the add-on must be installed.
- An MCP server as a new command of the tgc executable: one more process and one more route on the
  socket, for the same result.
- A new process for each message that ends with a command in a fixed format: no memory, and the owner
  decided that the assistant remembers the conversation.
- The Claude API with no Claude Code: tgc needs an API key, and the owner has a Claude plan.

## Consequences

- The `sdk` server type and its control request are part of the protocol that the Agent SDK uses, and
  they can change with a new version of Claude Code. Then the assistant fails and the commands work.
- An owner whose sign-in to Claude comes only from a Claude Code settings file, for example through a
  key helper, gets an error from the assistant, because it reads no settings.
- The first message in the Main chat after a start of tgc takes longer, because the process starts.
