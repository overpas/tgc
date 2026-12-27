# Generated short names for sessions that tgc starts

## Goal

A session that the owner starts from Telegram has the cut start of the first message as its name,
which tells little about the session. After this feature, the topic gets a short generated title
that says what the session is about, and the session has the same name on the Mac.

## Users and flows

The owner is the only user, as in [feature 1](../session-topic/business-spec.md).

- Start a session:
  1. The owner sends `/new`, chooses a project and writes the first message in the topic.
  2. The topic gets the first words of the message as its name at once, as before.
  3. A few seconds later, while Claude works, the topic name changes to a short title, such as
     `Nightly invoice export duplicate rows`.
  4. When the owner continues the session on the Mac, Claude Code shows it under the same title.
- Choose a name:
  1. The owner renames a topic in Telegram.
  2. tgc keeps that name from then on.
- Turn the titles off:
  1. The owner runs `tgc settings readable-titles off` on the Mac, or changes the setting with
     `/settings` in the Main chat.
  2. The topic of a new session keeps the first words of its first message as its name.

## Acceptance criteria

The title:

1. After the first message in the topic of a session that tgc started, the topic name changes at
   once to the first 40 characters of that message, as before.
2. tgc then asks Claude Code for a title of that message, one time for each session. When the title
   comes, tgc renames the topic with it.
3. The request for the title does not delay the first message or the reply, and neither the request
   nor its answer shows in the topic or in the conversation of the session.
4. When Claude Code gives no title, refuses the request, does not know it or does not answer in
   time, the topic keeps its name, and the topic shows no message about it.
5. A later message never causes a request for a title.
6. A title longer than the 128 characters that Telegram permits is cut to that length.
7. Claude Code stores the title as the name of the session.
8. The session list shows the title after the rename.

The name of the owner:

9. After the owner renames a topic in Telegram, tgc never changes the name of that topic again: not
   with the first words, not with a generated title and not with a name from the desk. This holds
   for sessions that tgc started and for desk sessions, and after a restart of tgc.
10. The session list shows the name that the owner gave.

The setting:

11. The setting `readable-titles` has the values `on` and `off`, with the default `on`. It works in
    each place where the [other settings](../settings-command/business-spec.md) work: the command
    on the Mac, the command and the buttons in Telegram, and the settings file.
12. A bad value gives the message
    `readable-titles must be on or off, not "maybe"` and changes nothing.
13. With `off`, tgc asks for no title, and the topic keeps the first words of the first message.
14. A change of the setting applies to the next first message, with no restart of tgc.

Desk sessions:

15. A desk session gets its topic name as before. tgc asks for no title for it.

## Scope

- In: the title of a session that tgc started, the same name for the session on the Mac, the names
  that the owner gives in Telegram, the setting `readable-titles`, and the README text for them.
- Out:
  - A title from the reply of Claude or from a later message.
  - A title for a desk session that has only a default name.
  - A choice of the model or of the wording of the title.
  - A new title for a session that got its first message before this feature.
  - A name that the owner gives in Telegram does not go to the session on the Mac.

## Edge cases and errors

- The first message says too little, such as `hi`: no title comes, and the name stays `hi`.
- The first message has a file and a text: the title comes from the text only.
- The first message is only a file: tgc asks for no title, and the name of the file stays the name.
- The owner renames the topic before the title comes: the name of the owner stays. The session on
  the Mac can still have the generated title.
- The owner renames the topic before the first message: tgc asks for no title.
- The owner changes only the icon of a topic: this is not a rename.
- The session ends or tgc stops before the title comes: the name stays, and tgc does not ask again.
- The owner turns the setting off while a title is on its way: that title can still come.
- The owner renames a topic while tgc does not run: tgc learns of it at its next start, if Telegram
  still holds the message about it.

## Security and privacy

- The text of the first message goes to Claude Code once more, for the title. It goes to the same
  Claude account as the session, and to no other service.
- Each title is one small call that the Claude account of the owner pays for. The setting stops it.
- tgc still acts only on the owner: a rename by another account does not count as a name of the
  owner.

## Assumptions

- Telegram tells the bot when the owner renames a topic. This is from the documentation of
  Telegram; the manual check on a phone must confirm it.
- The name that Claude Code stores shows in the list of `claude --resume` and in the desktop app.
  The manual check must confirm it.
- The title request is not in the public documentation of Claude Code, so an update can remove it.
  Criterion 4 then applies.

## Platforms

Telegram on each device of the owner, and the command line on macOS and Linux.

## Design

Decision board: https://claude.ai/artifact/JiLbxEBJ2rFCS3RBWvpds6. No design artifact: the feature
adds no screen.

- Topic name: `New session`, then the first words of the first message, then the title.
- Settings list: the new line `readable-titles: on` and a button `readable-titles`.
- Values of the setting: `readable-titles: on`, the hint `Tap a value or send on or off.`, and the
  buttons `✓ on`, `off` and `Cancel`.
