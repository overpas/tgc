# See desk sessions in Telegram

## Goal

Before this feature, Telegram shows only the sessions that tgc starts. The owner who works at the
desk in the terminal or in the desktop app cannot follow those sessions from the phone. After this
feature, Telegram mirrors each live desk session on the Mac: each project with a live session has
its group, each session has its topic, the topic shows the prompts of the owner and the work and the
answers of Claude, and it closes when the session ends. Why: a full mirror of the project folders
and sessions is the intent of tgc (owner decision, 2026-12-09).

## Users and flows

The owner is the only user, as in [feature 1](../session-topic/business-spec.md).

- Turn it on:
  1. The owner runs `tgc setup` one time after the update. Setup adds the hooks of tgc to the
     Claude Code settings and keeps the hooks of other tools.
  2. When the hooks are missing, tgc says at its start: "Desk sessions are off. Run tgc setup to
     turn them on."
- The first look:
  1. When tgc starts, each live session at the desk that has a conversation gets its topic at
     once, also an idle session and a session that was open before `tgc setup`.
  2. Such a topic starts with "Followed from now. The earlier work is at the desk." Its content
     starts with the next prompt or step of the session.
- A desk session:
  1. The owner starts Claude Code in the terminal or opens a session in the desktop app, and types
     a prompt.
  2. A topic with the name of the session appears in the group of its project. The prompt shows
     in it as a message of the owner's own account.
  3. While Claude works, one progress message shows its steps, as in feature 2. The final answer
     comes as a new message that rings the phone.
  4. Each later prompt shows in the same topic, then the work and the answer of that turn.
- The end:
  1. The session ends: the owner exits `claude`, or the desktop app stops the process of the
     session.
  2. The topic says that the session ended at the desk and the day of its deletion, and closes.
  3. When the owner continues the same session at the desk, its next prompt opens the same topic
     again.
- From the phone:
  1. The owner reads the topic or sends `/list`, which shows the desk sessions with their state.
  2. A message in a desk topic gets the answer that the session runs at the desk.

## Acceptance criteria

Turn it on:

1. `tgc setup` adds the hooks of tgc to the Claude Code settings of the owner, also on a Mac where
   tgc was set up before. The hooks of other tools stay as they are, and a second setup adds no
   second copy.
2. When tgc starts and the hooks of tgc are missing, it says "Desk sessions are off. Run tgc setup
   to turn them on." It makes no desk topics then, and works for the sessions that it starts.
   `tgc status` says the same.
3. tgc changes the Claude Code settings only in `tgc setup` and `tgc uninstall`. A hook that the
   owner removes by hand stays removed.
4. `tgc uninstall` removes the hooks of tgc and keeps the hooks of other tools.

Which sessions:

5. Each live interactive Claude Code session in the terminal or in the desktop app gets a topic as
   soon as it has a conversation: at once when tgc starts or when tgc first sees the session, and
   at its first prompt for a new session. This includes an idle session, a session that was open
   before `tgc setup`, and a session that another session starts in the desktop app. Why: the
   owner wants a full mirror of the live sessions (owner decision on the board, round 3).
6. A process with no conversation gets no topic, such as a new session with no prompt yet or a
   spare process of the desktop app. Why: such a topic has nothing to show (owner decision on the
   board, round 3).
7. One-shot runs (`claude -p`), background agents and the sessions that tgc starts itself never get
   a desk topic. Why: scripts and tools start the one-shot runs, background agents have no window
   at the desk, and the sessions of tgc have their topic already (owner decisions on the board).
8. A topic that tgc makes for a session that already has a conversation starts with the message
   "Followed from now. The earlier work is at the desk." It shows no earlier prompt or answer.
9. When tgc first sees a session while Claude works, the topic shows the rest of that turn from its
   next step: a progress message and the final answer, with no prompt above them.

The group and the topic:

10. The topic goes to the group of the project of the session. The project is the main folder of
    the git repository that holds the folder of the session, so a session in a worktree goes to
    the group of its repository; a folder outside a git repository is its own project.
11. Each project with a live session that has a topic has its group. When the project has no
    group, tgc makes one, as `/new` does in feature 1. A project with no live session gets no new
    group. Why: the Community shows the projects that the owner works in now (owner decision on
    the board, round 3).
12. The topic has the name that Claude Code shows for the session: the title in the desktop app,
    or the name that the owner gives in the terminal. A session with no such name gets the first 40
    characters of the first prompt that tgc sees; until that prompt, it has the name that Claude
    Code makes for it.
13. When the name of the session changes at the desk, tgc renames the topic.

The content:

14. Each prompt of the owner shows in the topic as a message of the owner's own Telegram account,
    above the progress message and the answer of its turn. It does not ring the phone. A prompt
    longer than one Telegram message comes as more than one message, in order.
15. The bot ignores these messages: they never count as a message of the owner to the session.
    Why: else a desk prompt would come back to the session as a second prompt.
16. The work of Claude shows in one progress message for each turn, with its steps and the latest
    note of Claude, and ends as Done, as in feature 2.
17. The final answer of each turn comes as a new message with the formatting of feature 2, and it
    rings the phone.
18. When Claude waits at the desk for a permission or an answer of the owner, the progress message
    shows "Waits for you at the desk". It has no buttons. A turn with [no
    step](../no-progress-without-steps/business-spec.md) has no progress message.
19. A turn that the owner stops at the desk shows Stopped, at the latest at the next prompt or at
    the end of the session.

The end:

20. When the Claude Code process of the session ends, in the terminal or in the desktop app, the
    topic says "The session ended at the desk." and the day of its deletion, and closes.
21. When the same session runs again, or its next prompt comes, tgc opens the same topic again at
    once, with the same name, while the topic exists.
22. 14 days after the end, or after the `keep days` of feature 4, tgc deletes the topic, as for
    the sessions that it starts.
23. `/clear` in the terminal starts a new session: the old topic closes and the first prompt of
    the new session makes a new topic. `/clear` in the desktop app keeps the topic.

From the phone:

24. A message or a command such as `/stop`, `/mode`, `/model` or `/close` in a desk topic gets the
    answer "This session runs at the desk. Type there. Prompts from Telegram come in a later
    version." and goes nowhere.
25. `/list` shows the desk sessions next to the sessions of tgc, with the mark "desk" and the
    states Working, Waits for you, Ready and Ended.

While tgc does not run:

26. A desk session works as before, with no delay that the owner can see and no error message.
27. What happens at the desk while tgc does not run is not shown. A session that still runs when
    tgc starts gets its topic at once, as criteria 5 and 8 tell: its old topic, opened again when
    it was closed, or a new one. Its work shows again from its next prompt or step.
28. At its start, tgc closes the topic of each desk session that ended while tgc did not run, as
    criterion 20 tells.
29. When tgc stops while a turn of a desk session runs, its progress message changes to "Not
    followed: tgc stopped." After a crash, the next start does that change. The topic stays open.

The message limit of a group:

30. The messages, changes and renames of desk topics share the limit of their group with the
    other topics of that group, as in feature 4. A final answer never waits for a change of a
    progress message. Why: Telegram makes a bot wait after about 20 messages and changes in a
    minute for one group (spike e).
31. When tgc starts with many live sessions, it makes their groups and topics one after another
    within the limits of Telegram. When Telegram makes tgc wait, the rest come after the wait, and
    no session is lost. Why: Telegram allows about 23 new topics in 30 seconds and then makes the
    bot wait about 35 seconds (spike e).

Earlier features stay:

32. Each behavior of features 1 to 5 that this spec does not change stays as it is.

## Scope

- In: the hooks in the Claude Code settings and their setup and uninstall, a group for each
  project with a live session, a topic for each live interactive desk session that has a
  conversation, also one that runs when tgc starts, the prompts as messages of the owner, the
  progress and the final answers, the close and the deletion of desk topics, desk sessions in
  `/list`.
- Out:
  - Prompts from the phone to a desk session (feature 8).
  - Permission buttons for a desk session (feature 9).
  - A list of folders or projects that never go to Telegram.
  - The desk work of the time when tgc does not run, and the earlier work of a session that tgc
    finds already running.
  - Groups for projects with no live session.
  - Background agents.
  - Desk sessions that ended before the update.

## Edge cases and errors

- Two sessions of one project run at the same time: each gets its own topic in the group.
- The owner deletes a desk topic by hand: tgc forgets it and does not make a new one at once; the
  next prompt of the session makes a new topic.
- The owner deletes the group of a project: tgc does not make a new one at once; the next prompt
  of a desk session of that project makes a new group, as in feature 1.
- The owner continues a desk session after its topic was deleted: the next prompt makes a new
  topic.
- The folder of the session is not in a git repository: the folder is the project.
- The send from the owner's account fails: the topic shows the prompt as a bot message under the
  label "You at the desk", so that the turn still has its prompt.
- Many sessions start or end at the same time, for example when the desktop app starts: the
  topics open and close in order within the limit of each group.
- A busy session makes more messages than the limit of its group allows: the changes of the
  progress message wait and join, and nothing is lost but intermediate states.

## Security and privacy

- The prompts, the steps with their files and commands, and the answers of each desk session go
  to Telegram. Bot chats are not end-to-end encrypted. The owner keeps a session out of Telegram
  only when tgc does not run or the hooks are removed.
- Only programs of the owner on this Mac can give desk events to tgc.
- The hooks never stop, delay or change the work of Claude Code; they only report it.
- The owner's account sends only the text of the owner's own prompts, only to the owner's own
  groups.
- The state file holds, for each desk session, its id, its project, the name of its topic and its
  state, and stays readable only by the owner.

## Assumptions

- A session in a temporary folder of the system gets no topic, as such folders are not projects in
  feature 1.
- A prompt with an image or a file shows its text only.
- The steps of a subagent show as steps of the progress message of the main session.
- A session that tgc started and that the owner continues at the desk with the resume command
  continues in its old topic as a desk session.
- A desk command that does not go to Claude, such as `/model` or `/config` at the desk, shows
  nothing in the topic.
- In `/list`, a session that tgc found already running shows Working or Ready as Claude Code reports
  it for the session, until its next event.

## Platforms

macOS for tgc, with Claude Code in the terminal and in the Claude desktop app. Telegram on any
device for the owner; the manual check uses Telegram for Android.

## Design

Decision board: https://claude.ai/artifact/5PG7SEhw7iiHiqW1dQUgPt. No design artifact: the feature
has no screen of its own, only messages in Telegram.

- A session that tgc finds already running: the topic starts with "Followed from now. The earlier
  work is at the desk."
- Desk prompt: a message of the owner's account on the right side, with the prompt text.
- Turn: the progress message of feature 2, then the final answer as a new message.
- Waiting at the desk: the progress message shows "Waits for you at the desk".
- End: "The session ended at the desk. This topic will be deleted on 22 Dec." and the topic
  closes.
- Message in a desk topic: "This session runs at the desk. Type there. Prompts from Telegram come
  in a later version."
- `/list`: a line such as "Feature 7: see desk sessions · desk · Working · 3 min".
- tgc stopped during a turn: the progress message shows "Not followed: tgc stopped."
