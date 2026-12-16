# M0 spikes: results

The [architecture plan](../architecture-plan.md) names five experiments that must give a result
before the features that depend on them start. This file records what each experiment showed.
Each result is a measurement of 2026-12-05 on macOS with Claude Code 2.1.337, and it is valid only
for that version until a test repeats it.

Two references for the build come from these experiments:

- [references/spike-a-program.go.txt](references/spike-a-program.go.txt) is the program of spike a
  in its last state. Each Telegram call in it worked on a real account. It is a reference, not
  product code.
- [owned-session-format.md](owned-session-format.md) records the messages of a session that tgc
  starts, from a real run.

## Summary

| Spike | Question | Result |
|---|---|---|
| a | Can a program sign in as a user, create a group, add a bot and link the group into a Community? | Works. |
| b | Can a mod take a prompt from outside and submit it as the owner? | Works in a terminal session and in a desktop app session. |
| c | Does a permission hook work together with the permission dialog? | Works for an approval and a refusal from the hook. A desktop-style session does not tell the hook that the desk answered. |
| d | Can a background service start Claude Code with no sign-in error? | Works. |
| e | Can the bot keep one topic for each session in a group of the Community, inside the limits of Telegram? | Works. Edits count against the message limit of the group. |

## Spike a: Telegram account and Community

- The test servers accepted the app id of tgc: the request for a login code succeeded.
- The test servers refused the fixed login code of the reserved test numbers, on each of the three
  test data centers. The Telegram library that the plan names says the same: the test numbers no
  longer register themselves. A throwaway account on the test servers is thus not available.
- The user decided to run the spike on a real account. The results below are measurements of
  2026-12-06 on the production servers, with an account that has no Premium subscription.
- The sign-in with a QR code works. The program kept the sign-in only in memory, and its sign-out
  removed the device from the account.
- The sign-in with a QR code works with no person present (2026-12-06, second account of the
  user, which has no two-step password). A program showed the code in a terminal on the Mac. An
  agent opened the scanner of the Telegram app on a phone over USB, and the camera of the phone,
  which looked at the screen, read the code. The sign-in ended 23 seconds after the first code,
  with no question on the phone. The sign-out removed the device from the list on the phone.
- Limit: with a two-step password on the account, the sign-in asks for the password after the
  scan. An agent does not type the password of a real account, so the sign-in then needs a person.
- A group is created in about 0.2 seconds. The rename and the deletion of a group work.
- The creation of a Community works. The call needs one chat, which becomes the first chat of the
  Community. A Community is a chat type of its own, not a group with a flag.
- Telegram answered a creation call that came directly after another creation call with a wait of
  6 seconds, for a Community after a group and for a group after a Community. The repeated call
  succeeded. The bridge must thus expect a wait between two creations.
- A bot is created and deleted through a conversation with BotFather as the user. The bot joined a
  group, became an admin and posted a message with buttons in the group that was the first chat
  of the Community.
- The creation of a Community with the private chat of a bot as its first chat failed with the
  server error CHAT_SAVE_PMC_FAILED. The cause is not known.
- The link of a second group into the Community works. The link of the private chat of the bot
  works with no message to the bot before it.
- The Community reports each linked chat with a visible mark. The first chat had the mark. The
  group and the bot chat that the program linked later did not have it, because the program did
  not ask for it. What the mark changes for the owner in the Telegram app is not measured.
- The removal of a link works. A Community with no chat stays in the account, and a deletion
  call removes it.
- A Community whose only chat was a group was no longer in the account after the deletion of
  that group. If Telegram removed it or the user did is not known.
- An assumption for the design: because the one attempt with the bot chat as the first chat
  failed, the setup creates a group first, creates the Community with it, and then links the bot
  chat.
- Open: the limit of creations for each day, the meaning of the visible mark, and the view of the
  result in the Telegram app.

## Spike b: a prompt through a mod

- A mod that Claude Code loaded from a folder given at the start of a terminal session read the id
  of its session, reached a server on the same machine and wrote a file.
- An outside program left a text in a file. The mod submitted it, and the session ran it as a
  normal turn. The session showed a line that names the mod above the prompt. Claude took the text
  as a message of the owner. The prompt hooks of the owner ran for it.
- Limit: Claude Code refuses a text that starts with a slash. A command needs a separate call of
  the mod interface, which this spike did not run.
- Limit: for Claude Code the source of such a prompt stays the mod, also when the text reads as
  the words of the owner. The effect on the automatic permission mode is not measured.
- The mod interface also has a call that cancels the running turn. This spike did not run it. If
  it works, a desk session can be stopped from the phone, which the plan does not expect.
- Desktop app: the same mod loaded into a session that was already running, reached the server on
  the same machine and submitted the text. The text waited until the session was idle, and then
  Claude received it as a normal message of the owner, with no mark of the mod. At its start the
  mod saw the desktop session as a session with no terminal and no person at a prompt.
- Open: how the desktop app shows such a prompt to the owner, and a mod that is installed for
  each session and loads when a desktop session starts.

## Spike c: the permission hook and the dialog

- The hook started at the moment the dialog appeared, and the two waited at the same time.
- A refusal from the hook closed the dialog. The reason that the hook gave reached Claude.
- A cancel at the dialog ended the request, and Claude Code sent a termination signal to the
  waiting hook. The bridge can thus learn that the desk answered, and remove its buttons.
- A settings file that is given at the start of a session can supply the hook, so a test needs no
  change of the settings of the user.
- Open: an approval at the dialog of the terminal and of the desktop app. An agent does not
  approve permission prompts, so only the manual check of feature 9 runs these two cases.

Measurements of 2026-12-10 with Claude Code 2.1.340, with a throwaway hook from a settings file
given at the start of the session. "Desktop-style session" is a session that a test program runs
as the desktop app runs its sessions: with the stream formats and the permission requests sent to
the host program. The desktop app itself was not run, because the test must not change the
settings of the user.

- An approval from the hook runs the action, in the terminal and in a desktop-style session. The
  host of the desktop-style session gets a cancel of its request.
- A refusal from the hook stops the action, and its reason reaches Claude, in a desktop-style
  session as in the terminal.
- At its time limit, the hook gets a termination signal. The request stays open: the action did
  not run, and the host answered it later. A time limit of one day is accepted: a hook answered
  after 640 seconds, which is more than the default limit.
- Terminal: a cancel at the dialog sends the termination signal to the waiting hook at once.
- Desktop-style session: when the host answers first, the hook gets no signal. It runs until it
  answers or until its time limit.
- An answer of the hook that comes after the answer of the host changes nothing: a late approval
  after a refusal did not run the action, and a late refusal after an approval did not stop it.
- After an approval by the host, the event for a finished tool fires with the id of the tool call.
  After a refusal by the host, no event fires until the next step or the end of the turn.
- The input of the permission hook has the name of the tool and its input, and no id of the tool
  call. The event before a tool has the same name and input, with the id.
- The notification event for a permission prompt fired 6 seconds after the request, in the
  terminal and in the desktop-style session, when the request was still open then.

Measurements of 2026-12-15 with Claude Code 2.1.346, the same throwaway hook and the same two kinds
of session, for questions with options and plans:

- The waiting hook runs for a question and for a plan. The input of a question has the questions
  and their options. The input of a plan has the plan text and the path of the plan file, or is
  empty when Claude wrote no plan file.
- An approval with the input and the answers, keyed by the text of each question, answers the
  question: Claude gets the answers, the terminal closes its dialog, and the desktop-style host
  gets a cancel of its request.
- An approval with the input approves a plan. An approval with no input was ignored when the input
  was empty. After the approval, the session goes back to the mode that it had before Plan; a mode
  that the approval sets replaces it.
- A refusal of a plan with a message keeps Claude in Plan, and Claude revises the plan. A bare
  message reaches Claude as a tool error, and Claude did not follow it when it did the work. With
  the wording that Claude Code gives a refusal at the desk, Claude followed it.
- An answer to a question and an approval of a plan at the desk do not end the waiting hook. The
  event for a finished tool fires: for a question its input has the answers; for a plan its input
  is empty, its response has the plan, and the event has the mode after the approval.
- A refusal at the plan dialog of the terminal with no text sends the termination signal to the
  waiting hook and stops the turn.
- The plan dialog of the terminal offers an approval with Auto, an approval with manual approval of
  edits, and a change text.

Measurements of 2026-12-16 with Claude Code 2.1.347 in the terminal, the same throwaway hook:

- The hook input of a tool step of the main agent has no agent id.
- Claude can send a question and a file read in one message. When the question comes first in the
  message, the read starts while the question waits for an answer. When the read comes first, it
  ends before the question starts. So a tool step of the main agent does not show that a waiting
  question or plan has ended.

## Spike d: Claude Code under a background service

- A LaunchAgent with the minimal environment of the system started a one-shot Claude Code run.
  The run answered and reported no sign-in error.
- Open: a run that stays open for a long conversation, and a start after a reboot before the
  owner unlocks the login keychain.

## Spike e: topics for sessions

Measurements of 2026-12-06 on the production servers, with the second account of the user on
Telegram for Android. The group had topics and was a chat of a Community. A new bot was an admin of
the group with the rights to manage topics, to delete messages and to pin messages. The bot made
each call through the Bot API, as fast as each answer came.

- Creation of topics: 23 topics in 30 seconds, then a wait of 35 seconds, then the rest. Each new
  topic gave the bot a service message with its topic id.
- Messages: 20 messages, then a wait of 33 seconds. The result was the same for 20 messages in
  one topic and for 20 messages split between two topics. The limit is thus for the group, and
  the topics of the group share it.
- Edits: 20 edits of one message, then a wait of 14 seconds. After 15 messages, the 6th edit got
  a wait of 33 seconds. Edits and messages thus share one limit of 20 in each minute.
- Deletion of topics: 28 topics in 33 seconds, with no wait.
- A closed topic: the bot still posted in it. The owner, who made the group, saw the message
  field and a bar to reopen the topic, and posted in it. The bot got that message with the id of
  the topic. The list of topics shows a lock on a closed topic.
- The bot got each message of the owner in a topic, and each change of a topic, with the id of
  the topic.
- Each topic in the list shows its own count of unread messages.
- Open: the limit of creations for each day, and the limits when many sessions run for hours.
