# M0 spikes: results

The [architecture plan](../architecture-plan.md) names four experiments that must give a result
before the features that depend on them start. This file records what each experiment showed.
Each result is a measurement of 2026-12-05 on macOS with Claude Code 2.1.337, and it is valid only
for that version until a test repeats it.

## Summary

| Spike | Question | Result |
|---|---|---|
| a | Can a program sign in as a user, create a group, add a bot and link the group into a Community? | Not run. The test servers of Telegram gave no account. |
| b | Can a mod take a prompt from outside and submit it as the owner? | Works in a terminal session and in a desktop app session. |
| c | Does a permission hook work together with the permission dialog? | Works for a refusal from each side. An approval is not yet run. |
| d | Can a background service start Claude Code with no sign-in error? | Works. |

## Spike a: Telegram account and Community

- The test servers accepted the app id of tgc: the request for a login code succeeded.
- The test servers refused the fixed login code of the reserved test numbers, on each of the three
  test data centers. The Telegram library that the plan names says the same: the test numbers no
  longer register themselves. A throwaway account on the test servers is thus not available.
- The Telegram library has the Community calls, and a program that uses them compiles.
- Open: each step after the sign-in. It needs a real account, which is a decision of the user.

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
- Open: an approval from the hook and an approval at the dialog. The agent that ran the spike does
  not approve permission prompts, so a person must run these two cases.
- Open: the behavior when the hook reaches its time limit, and the same test in the desktop app.

## Spike d: Claude Code under a background service

- A LaunchAgent with the minimal environment of the system started a one-shot Claude Code run.
  The run answered and reported no sign-in error.
- Open: a run that stays open for a long conversation, and a start after a reboot before the
  owner unlocks the login keychain.
