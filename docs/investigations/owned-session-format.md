# The messages of a session that tgc starts

The [architecture plan](../architecture-plan.md) says that tgc starts Claude Code as a child process
and talks to it with lines of JSON. This file records what a real run showed, so that the stand-in
for Claude Code in the tests copies the real format. It is a measurement of 2026-12-06 on macOS
with Claude Code 2.1.337, and it is valid only for that version until a test repeats it.

The full record is in [references/owned-session-record.jsonl](references/owned-session-record.jsonl).
Each line has `dir` (`in` is a line that the test sent, `out` is a line that Claude Code sent),
`t` (seconds from the start) and `msg`. Private data is removed from it: paths, the account, and
the lists of the plugins, skills, commands and servers of the user.

## How the test started the session

- The options: print mode, JSON lines for the input and for the output, verbose output, partial
  messages, a permission prompt tool with the value `stdio`, a session id that the test chose, and
  a model.
- The process stays open while its input is open, and takes one user message after another. When
  the test closed the input, the process ended with exit code 0.
- The first run used the default permission mode of the user, which was the automatic mode. The
  second run added the option for the manual mode.

## The start

The test sent this line first. A run without it is not measured.

```json
{"type":"control_request","request_id":"req_init","request":{"subtype":"initialize","hooks":null}}
```

Claude Code answered with a `control_response` that holds, among other fields, the version, the
current permission mode and the list of the models.

## One turn

The test sends a user message:

```json
{"type":"user","message":{"role":"user","content":"Read the file go.mod ..."}}
```

Claude Code then sends these lines, in this order:

1. `system` with the subtype `init`. It comes at the start of each turn, not only of the first. It
   holds the session id, the folder, the model, the permission mode and the list of the tools.
2. `system` with the subtype `status` and the status `requesting`, before each request to the
   model.
3. `stream_event` lines, which carry the reply in parts: `message_start`, `content_block_start`,
   `content_block_delta`, `content_block_stop`, `message_delta`, `message_stop`. A delta has the
   type `text_delta` (a part of the text), `input_json_delta` (a part of the input of a tool),
   `thinking_delta` or `signature_delta`.
4. `assistant`, one line for each complete block of the reply. A block has the type `text`,
   `tool_use` or `thinking`. Two blocks of one reply come as two lines with the same message id.
5. `user` with a `tool_result` block, after each tool call. Claude Code makes this line itself.
   Its field `tool_result_meta` says who decided the permission.
6. `result`, one line at the end of the turn:

```json
{"type":"result","subtype":"success","is_error":false,"result":"The module name is ...",
 "session_id":"...","num_turns":2,"terminal_reason":"completed","total_cost_usd":0.005}
```

Other lines can come between these, for example `rate_limit_event` and `system` with the subtype
`thinking_tokens`. A reader must ignore a line of a type that it does not know.

## A permission request

In the automatic mode Claude Code sent no request. It decided by itself, and the tool result
said so:

```json
"tool_result_meta":[{"id":"toolu_...","permission_decision":{"decision":"accept","source":"config","reason_type":"classifier"}}]
```

In the manual mode Claude Code sent a request and waited for the answer:

```json
{"type":"control_request","request_id":"245fc4b6-...","request":{
  "subtype":"can_use_tool","tool_name":"Bash","display_name":"Bash",
  "input":{"command":"touch /tmp/test/should-not-exist.txt","description":"Create the requested empty file"},
  "description":"Create the requested empty file",
  "permission_suggestions":[{"type":"addRules","rules":[{"toolName":"Bash","ruleContent":"touch ..."}],"behavior":"allow","destination":"localSettings"}],
  "blocked_path":"/tmp/test/should-not-exist.txt","tool_use_id":"toolu_..."}}
```

The test refused it with this line:

```json
{"type":"control_response","response":{"subtype":"success","request_id":"245fc4b6-...",
  "response":{"behavior":"deny","message":"The owner refused this in the test."}}}
```

The command did not run. Claude got a tool result with `is_error` and the text of the refusal,
and the turn continued to a normal `result`.

An approval is not run, because the agent that made the record does not approve permission
requests. Assumption from the public documentation of the Claude Agent SDK: the answer has the
same form, with `"response":{"behavior":"allow","updatedInput":{...}}`, where `updatedInput` is the
input of the request.

## A stop of a running turn

The test sent this line while the reply came in:

```json
{"type":"control_request","request_id":"req_stop","request":{"subtype":"interrupt"}}
```

Claude Code answered with a `control_response` that has the same request id. Then it sent the
part of the reply that it had, in an `assistant` line with `"aborted":true`, a `user` line with
the text `[Request interrupted by user]`, and a `result` with the subtype
`error_during_execution`, `"is_error":true` and `"terminal_reason":"aborted_streaming"`. The next
user message got a normal turn in the same session.

## Facts for the design

- A session that tgc starts takes the default permission mode of the owner. With the automatic
  mode, most actions give no request, so the chat shows no buttons. In which mode tgc starts a
  session is thus a product decision.
- Claude Code names the manual mode `default` in its messages.
- The session keeps its context between the turns: in the fourth turn Claude named the request
  of the first turn.

## Not measured

- An approval, and an answer that changes the input.
- A question with options from Claude.
- A new start of an ended session with its session id.
- Messages of a sub-agent, a long output of a tool, and an image.
