# Assistant in the Main chat

## Goal

In the Main chat the owner can only use fixed commands: `/new` and a tap to start a session, and
`/close` in the topic of a session to stop it. After this feature, the owner writes in plain words
in the Main chat, for example "start a session in the api project" or "stop the session that runs
the tests", and an assistant does it.

## Users and flows

The owner is the only user, as in [feature 1](../session-topic/business-spec.md).

- Start a session:
  1. The owner writes "start a session in api and fix the login test".
  2. A topic appears in the group of the project, and the Main chat gets the link, as with `/new`.
  3. The task goes to the new session as its first prompt.
- See the sessions:
  1. The owner writes "show my sessions" and gets the message of `/list`.
  2. The owner writes "which ones wait for me?" and gets an answer in words.
- Stop a session:
  1. The owner writes "stop the session that runs the tests".
  2. The session ends at once, as with `/close`, and the assistant says which one it stopped.
- Change the model of the assistant:
  1. The owner sends `/model` in the Main chat and taps a model.

## Acceptance criteria

The conversation:

1. A text message in the Main chat that is not a command goes to the assistant, and its answer
   comes as a message in the Main chat.
2. The assistant remembers the earlier messages of the conversation until tgc stops. After a new
   start of tgc, the conversation is empty.
3. The assistant starts only when the owner writes to it or sends `/model` in the Main chat, never
   by itself. Source: user (decision board).
4. A message that comes while the assistant works waits for its turn and shows 👀 until then. The
   assistant takes the messages in the order that the owner sent them.
5. While `/settings` waits for a value, the next text message is the value and does not go to the
   assistant.

Start a session:

6. When the owner asks for a session in a project, the result is the same as a tap on that project
   after `/new`: a topic, a session in the folder of the project, and the link in the Main chat.
7. When the message also holds a task, the task goes to the new session as its first prompt, and
   the topic gets its name from the task.
8. The assistant can start a session in each recent project, also in one that `/new` does not show
   because of the setting `folders`.
9. When no recent project fits, the assistant says so and starts nothing. When more than one fits,
   it asks which one.

List the sessions:

10. When the owner asks to see the sessions, the Main chat gets the same message as from `/list`.
11. The assistant answers a question about the sessions, such as which ones work or wait for the
    owner, from their project, name and state.

Stop a session:

12. When the owner asks to stop a session, the session ends at once with the same result as
    `/close` in its topic. The assistant does not ask first. It says which session it stopped.
    Source: user (decision board).
13. This works for each session that `/close` ends: a running one and a paused one.
14. For a session at the desk, the assistant says that it can be closed only at the desk, and the
    session continues. For an ended session, it says that the session already ended.
15. When more than one session fits, the assistant asks which one and stops nothing.

The model:

16. The assistant starts with the Haiku model. Source: user (decision board).
17. `/model` in the Main chat works as in a session topic: it shows the current model and a button
    for each model, and `/model <name>` changes the model at once. The conversation continues.
18. After a new start of tgc, the assistant uses Haiku again. Source: user (decision board).
19. The command menu of the Main chat shows `/model`.

What stays:

20. `/new`, `/list` and `/settings` work as before, also while the assistant works or cannot start.
21. An unknown command in the Main chat gets the help text, which now also names the assistant. The
    other commands of a session topic still answer that they work only in a session topic.
22. The assistant has no topic, and `/list` does not show it.

## Scope

- In: free text in the Main chat, the three actions, the first task of a new session, `/model` in
  the Main chat, the help text and the README.
- Out:
  - Free text to the assistant in a project group or in its General topic.
  - Files and voice messages to the assistant.
  - Messages from the assistant to a session that already runs, and answers to its questions or
    permission requests.
  - A change of the settings of tgc by the assistant.
  - `/stop`, `/mode` and `/effort` for the assistant.

## Edge cases and errors

- Claude Code is not found or does not start: the Main chat gets the reason, and the next message
  tries again.
- The assistant ends by itself: the Main chat says so. The next message starts it again with an
  empty conversation.
- The assistant cannot answer, for example because the limit of the Claude plan is reached: the
  Main chat gets the reason.
- An action fails, for example because the folder of the project no longer exists: the Main chat
  gets the reason, as from the command.
- A message has a file, a photo or a voice message: the bot answers that only text reaches the
  assistant.
- tgc stops while the assistant works: that message gets no answer, and the owner sends it again.

## Security and privacy

- Only the owner can use the assistant: tgc answers no other account.
- The assistant can start, list and stop sessions, and nothing else: it cannot read or change
  files, run commands or open web pages.
- The assistant gets the messages of the owner in the Main chat, and the project, the name and the
  state of each session. It does not get the conversations of the sessions.
- The name of a session can hold text that the owner did not write. The assistant treats names as
  data. If it is misled anyway, the worst result is a session that starts or stops, because it can
  do nothing else. A stopped session continues with a message in its topic.
- Claude Code does not save the conversation of the assistant on the computer.

## Assumptions

- The assistant answers in the language of the owner and in one or two sentences.
- The task goes to the new session in the words of the owner, as far as the assistant can separate
  it from the rest of the message.
- One message can ask for more than one action, such as "stop both sessions in api".

## Platforms

tgc on macOS and Linux. Telegram on each device of the owner.

## Design

Decision board: https://claude.ai/artifact/Q5uJVuJvehg2SyTrD7qWNZ. No design artifact: the feature
has only messages in Telegram.

- Started: "Session started:" and the link, then a short sentence of the assistant.
- List: the message of `/list`.
- Stopped: a short sentence that names the session and its project.
- `/model`: "Model: Haiku 5.5", a line and a button for each model; after the tap "Model: Sonnet
  5.6."
- Waiting message: 👀 on the message of the owner.
