# Many sessions and their end

## Goal

With many sessions, the owner cannot see on the phone which sessions run and which wait, must go
to the Main chat for each new session, collects closed topics with no end, and loses each
conversation in Telegram when tgc stops. After this feature, the owner lists the sessions with
their state, starts a session from the group of its project, closed topics go away after 14 days,
and a session continues after a stop, a crash or a restart of tgc.

## Users and flows

The owner is the only user, as in [feature 1](../session-topic/business-spec.md).

- The list:
  1. The owner sends `/list` in the Main chat, or in any topic of a project group.
  2. The bot answers with one line for each session: its name as a link to its topic, its state
     and the time since its last change. Ended sessions show the day of their deletion.
  3. The owner taps a name and the topic opens.
- A new session from a project group:
  1. The owner sends `/new` in the General topic, or in any topic of a project group.
  2. A topic "New session" appears in that group, with a session in the folder of the project.
     The bot answers in the topic of the command with a link to the new topic.
- The end of a session:
  1. A session ends by `/close` or by itself. Its topic says that the session ended, how to
     continue it at the desk and the day of the deletion, and closes, as in feature 1.
  2. 14 days later, tgc deletes the topic with all its messages.
- A stop and a new start of tgc:
  1. The owner stops tgc with Ctrl+C or closes its terminal window. Each open session pauses:
     its topic says "tgc stopped. Write here to continue this session." and stays open.
  2. The owner starts tgc again. `/list` shows the paused sessions.
  3. The owner writes in the topic of a paused session. The session continues with all its
     conversation, and Claude answers the message.
- A crash of tgc:
  1. tgc ends with no time for notes, for example by a kill or a power loss.
  2. At the next start, tgc does for each open session what a stop does: the topic gets the same
     note, and the session is paused.

## Acceptance criteria

The list:

1. `/list` in the Main chat answers with one message. For each project that has sessions, it shows
   the folder name of the project, then one line for each session of the project.
2. `/list` in any topic of a project group shows only the sessions of that project, with no
   project name.
3. A line shows the name of the topic as a link to the topic, the state, and for Working and Ready
   the time since the last change of the state, such as "Working · 3 min" or "Ready · 2 h".
4. The states are: Working (a turn runs), Waits for you (a permission request, a question or a
   plan waits for the owner), Ready (no turn runs), Paused (tgc stopped while the session was
   open), and Ended (the session ended and its topic waits for its deletion).
5. The line of an ended session shows "Ended" and the day of the deletion of its topic, such as
   "Ended · deleted on 21 Dec".
6. With no session, `/list` answers "No sessions. Send /new to start one."
7. A list longer than one Telegram message comes as more than one message, in order.

A new session from a project group:

8. `/new` in the General topic or in any topic of a project group starts a session in the folder
   of that project, with no list of projects. A topic "New session" appears in that group, and
   the bot answers in the topic of the command with a link to the new topic. In a topic with no
   session, the [topic starts a session](../topic-starts-session/business-spec.md) feature changes
   this.
9. When the folder of the project no longer exists, `/new` in its group says so and makes no
   topic.
10. The command menu of each project group has `/new` and `/list` next to the commands of
    feature 3. The command menu of the Main chat has `/new` and `/list`.

The end of a session:

11. When a session ends by `/close` or by itself, the note in its topic also shows the day on which
    tgc deletes the topic. The topic closes, as in feature 1.
12. tgc deletes the topic of an ended session, with all its messages, 14 days after the end. When
    tgc does not run at that moment, it deletes the topic at its next start.
13. The settings file can hold the line `keep days: <value>`. The value is a whole number from 1
    to 365, or `never`. With no such line, the time is 14 days. With `never`, tgc deletes no
    topic. Another value stops the start of tgc with a message that names the setting.
14. When the owner deleted the topic of an ended session by hand, tgc forgets the session and
    shows no error to the owner.
15. A message in the topic of an ended session answers that the session ended and that `/new`
    starts a new session in this project.

A stop and a new start of tgc:

16. Ctrl+C, a stop signal of the system and the closing of the terminal window of tgc each pause
    each open session. A running turn ends as Stopped, and its progress message changes to
    "Stopped". A permission request, a question or a plan that waits shows "Not answered: tgc
    stopped." with no buttons. The topic gets "tgc stopped. Write here to continue this session."
    and stays open.
17. After a new start, tgc knows each session that it started before: `/list` shows the paused and
    the ended sessions, and tgc deletes the topics of ended sessions at their time.
18. A message of the owner in the topic of a paused session continues that session with all its
    conversation, and Claude answers the message. The topic keeps its name.
19. When the paused session is open at the desk at that moment, the topic says that the session is
    open at the desk and must be closed there first, and tgc does not continue it.
20. When the paused session cannot continue, for example because its folder no longer exists, the
    topic says why, and the session stays paused.
21. `/close` in the topic of a paused session ends it as `/close` ends a running session.
22. After a crash or a kill of tgc, at the next start, for each session that was open and did not
    pause: tgc stops a Claude Code process of that session that still runs, changes its progress
    message to "Stopped" if one showed "Working", and posts the note of criterion 16 in its topic.
    The session is then paused.

The message limit of a group:

23. The messages and the changes of messages of all sessions of one project share the limit of
    its group: at most 20 in each minute. The closing and the deletion of its topics wait in the
    same order and obey each wait that Telegram asks for. Why: Telegram makes a bot wait after
    about 20 messages and changes in a minute for one group, for all its topics together, and it
    deleted 28 topics in 33 seconds with no wait (spike e).
24. A permission request, a question or a final answer never waits for a change of a progress
    message. Why: Claude waits for the answer, and the final answer is what the owner waits for.
25. The notes that tgc posts at a start after a crash, and the answers to `/list` and `/new`, obey
    the same limit.

Earlier features stay:

26. Each behavior of features 1 to 3 that this spec does not change stays as it is.

## Scope

- In: `/list` in the Main chat and in the project groups, `/new` in the project groups, the
  deletion of the topics of ended sessions, the `keep days` setting, sessions that pause at a stop
  and continue at the next message, the recovery after a crash, the shared limit of a group for
  all of this.
- Out:
  - A message in the topic of an ended session that starts the session again, and a move of a
    session to the desk (feature 6).
  - A start of tgc at login (feature 5).
  - Sessions that the owner starts at the desk (features 7 to 9).
  - The topics of sessions that ended before this feature: tgc has no record of them, and the
    owner deletes them by hand.
  - A pinned status message in each topic, and a state in the name of a topic.

## Edge cases and errors

- The owner sends `/new` two times quickly: two sessions start, each in its own topic.
- Telegram asks tgc to wait after many new topics: tgc waits and makes the topic after the wait.
- The owner deletes the topic of a paused or a running session by hand: tgc stops that session
  and forgets it.
- The owner deletes the group of a project: tgc forgets the sessions of that project; the next
  `/new` of the project makes a new group, as in feature 1.
- tgc stops while it starts a session: the session is paused at the next start, as after a crash.
- Many sessions of one project pause at one stop: the notes go out under the limit of the group;
  at a stop with no time left for the notes, the next start posts them as after a crash.
- The state file of an older tgc has no sessions: tgc starts with no known session.
- The settings file has a `keep days` line with a bad value: tgc does not start and names the
  setting.

## Security and privacy

- The state file now holds, for each session, its id, its folder, the name of its topic and its
  state. The name of a topic holds the first words of the first message of the owner. The file
  holds no secret and stays readable only by the owner, as in feature 1.
- tgc stops only the Claude Code processes of sessions that it started itself, never a session
  that the owner started at the desk.
- tgc never continues a session that is open at the desk, so that two programs never write the
  same conversation.
- Only the owner can list, start, continue and close sessions (feature 1).

## Assumptions

- Open sessions in the list come in the order of their start, newest first, then the ended
  sessions, newest end first. Projects come in the order of their latest change.
- The time in a line is in minutes up to one hour, then in hours up to one day, then in days.
- A continued session starts with the default mode, model and effort of the owner, as a new
  session does.
- At a stop, the messages that wait for the end of the running turn are dropped, and the note says
  how many, as a stop of a turn does in feature 3.
- A group that an earlier setup left gets no answer to `/new` and `/list`; see
  `docs/features/delete-setup-group/business-spec.md`.
- A paused session never has its topic deleted; only an ended session counts down to the deletion.

## Platforms

macOS for tgc. Telegram on any device for the owner; the manual check uses Telegram for Android.

## Design

Decision board: https://claude.ai/artifact/9LDvf5u58ogP9Poq7gjDKZ. No design artifact: the
feature has no screen of its own, only messages in Telegram.

- `/list` in the Main chat: for each project its name in bold, then lines such as "Fix the login
  bug · Working · 3 min", "Add tests for the queue · Waits for you", "Write the roadmap · Ready ·
  20 min", "Old idea · Paused", "Try the spike · Ended · deleted on 12 Dec", each name a link.
- `/list` in a project group: the same lines for that project only, with no project name.
- `/list` with no session: "No sessions. Send /new to start one."
- `/new` in a project group: a topic "New session" appears; the answer in the topic of the
  command is "Session started:" and the link.
- Ended session: the note of feature 1 with "This topic will be deleted on 21 Dec."
- Paused session: "tgc stopped. Write here to continue this session."
- Paused session open at the desk: a note that the session is open at the desk and must be closed
  there first.
