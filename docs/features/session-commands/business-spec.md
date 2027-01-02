# Skills and commands of a session from its topic

## Goal

A project has its own skills and commands, and the owner does not see them on the phone. A session
at the computer refuses each command from Telegram. After this feature, the owner sees in a session
topic which skills and commands the session has, and runs them from there, in a session that tgc
runs and in a session at the computer.

## Users and flows

The owner is the only user, as in [feature 1](../session-topic/business-spec.md).

- A look at the list:
  1. The owner sends `/commands` in a session topic.
  2. The bot answers with one message. A row of buttons switches between the groups Skills, Plugins,
     Claude and tgc. Below it, each command of the group is a button.
- A run from the list:
  1. The owner taps a command. The same message shows its name, its description and a Run button.
  2. The owner taps Run, and the session runs the command. To add arguments, the owner copies the
     name from the message instead, and sends it with the arguments.
- A search: the owner sends `/commands deploy`, and the message shows only the commands that match.
- A run without the list: the owner sends `/ops:deploy prod`, and the session runs it.
- A skill with the name of a tgc command: `/list` shows the sessions of tgc. `//list` runs the skill.

## Acceptance criteria

The list:

1. `/commands` in the topic of a running session answers with the commands of that session, also while
   Claude works. Another session of the same project can have a different list.
2. The groups are Skills (the skills and commands of the owner and of the project), Plugins (those of
   plugins and MCP servers), Claude (those that come with Claude Code) and tgc. Each group button has
   the number of its commands. A group with no commands is not shown.
3. The list opens on the first group that has commands, in the order of criterion 2.
4. A group shows at most 8 commands at a time. Buttons lead to the next and the previous page.
5. `/commands <text>` shows the commands that have the text in their name or description, in small or
   capital letters. Each result has the name of its group. When nothing matches, the bot says so.
6. A switch of the group, a page and a tap on a command change the same message. No new message comes.
7. A tap on a command runs nothing. It shows the name, the description, a Run button and a Back
   button. A tap on the name copies it.
8. The command menu of Telegram lists `/commands` next to the other tgc commands. It lists no commands
   of the session.
9. In the tgc group, the list holds only the tgc commands that work in this topic. A Claude command
   for which tgc has its own command, such as `/model`, is not in the Claude group.

A run:

10. A skill or a command runs when the owner taps Run or sends its full name, with or without
    arguments. This includes names with `:` and `-`.
11. The topic shows the work and the answer as for a usual message. When a command answers with text
    and Claude does no work, the topic shows this text. When a command finishes with no text, the bot
    says that it is done.
12. A command that arrives while Claude works waits for its turn and gets the same mark as a waiting
    message. Commands and messages run in the order in which the owner sent them.
13. The tgc commands keep their behavior, also when the session has a command of the same name.
14. `//name` runs the command `name` of the session, with or without arguments. The list shows a skill
    or plugin command that has the name of a tgc command as `//name`.

Sessions at the computer:

15. The skills of the owner and the project, the commands of plugins and MCP servers, and the Claude
    commands that are known to finish on their own run from the topic.
16. A Claude command that opens a window on the computer, such as `/config` and `/usage`, does not
    run. The bot answers that this command works only at the computer. The list leaves it out. The
    same applies to a Claude command that is not known to finish on its own. Why: such a window
    blocks the session until somebody closes it at the computer.
17. When the session has no command of the name, the bot answers that this session has no such command.
18. A session that started before the update takes no commands until the owner types `/reload-plugins`
    at the computer or starts it again. The bot says this.

Clear:

19. `/clear` from the topic starts a fresh conversation in the same session and the same topic, in a
    session that tgc runs and in a session at the computer. The bot says that Claude no longer knows
    the earlier conversation.
20. The next message goes to the fresh conversation. When the session continues later, after a pause,
    after its end or at the computer, it continues the fresh conversation.

Sessions that do not run:

21. `/commands` in the topic of a paused or an ended session, and in a topic with no session, says that
    the list needs a running session. It starts nothing.
22. A command of the session in the topic of a paused session continues the session and runs, as a
    message does. In an ended session it does this already.

## Scope

- In: the list, the search, the run from the list and by name, `//name`, `/clear` in both kinds of
  session, and the README text.
- Out:
  - The tgc commands `/stop`, `/mode`, `/model`, `/effort` and `/close` for a session at the computer.
  - A change of a command window at the computer from the phone.
  - A `/clear` that the owner types at the computer: it behaves as before.
  - Skills and commands in the Main chat and for its assistant.

## Edge cases and errors

- The owner taps an old list after the session ended, or taps a command that the session no longer
  has: the bot says so, and nothing runs.
- Two taps on Run: the command runs once.
- The list cannot be read: the bot says so. A command that the owner types still goes to the session.
- A plugin command opens a window at the computer: tgc cannot know this before. The session waits
  until somebody closes the window.
- A description is very long: the message shows its start.
- A `//name` with no such command gets the same answer as `/name`.

## Security and privacy

- Only the owner can see the list and run a command, as for a message.
- The names and the descriptions of the commands go to Telegram when the owner asks for the list.
- A command runs with the rights and the permission mode of its session.
- tgc runs a command only in the session of its topic.

## Assumptions

- A session in the Claude desktop app lists and runs commands as a session in the terminal does. The
  measurements were made in the terminal; the manual check must confirm the desktop app.

## Platforms

macOS and Linux for tgc. Telegram on any device for the owner.

## Design

Decision board: https://claude.ai/artifact/6FiDL5vb59pcKg98zyPL58. No design artifact: the feature has
no screen of its own, only messages in Telegram.

- List: a title with the group and the page, a hint for the search, two rows with the group buttons,
  the commands as buttons, and the page buttons.
- Search result: the number of matches, and each match with its group, for example
  `Plugin · /acme:ship`.
- Command: the name to copy, the description, Run and Back.
