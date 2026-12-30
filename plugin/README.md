# TGC plugin

This plugin helps you set up TGC and find out why it stopped. It holds one skill, a manifest and an
icon. It has no hook, tool, server or program: it takes no prompts from Telegram and sends no files.

## What TGC is

[TGC](https://github.com/overpas/tgc) is a separate program for your own computer. With it you work
with Claude Code from Telegram on your phone: follow each session, send prompts and files, answer
permission requests and questions, get files from Claude and start new sessions. TGC uses the
Telegram API and is not an official Telegram app.

TGC needs Claude Code on a Mac or a Linux computer, and a Telegram account with two-step
verification. The [README of TGC](https://github.com/overpas/tgc#readme) lists the supported
systems and says what the setup changes on your computer.

## Install the plugin

In Claude Code:

```text
/plugin install tgc --marketplace overpas/tgc
```

## Use it

Type `/tgc:setup`, or ask Claude to set up TGC or to find out why it stopped.

`tgc setup` adds the TGC add-on, a separate Claude Code plugin that also has the name `tgc`. After
that, a copy of this plugin that you added on claude.ai does not load in terminal sessions on that
computer. To use `/tgc:setup` there after the setup, install the plugin from the repository with the
line above. `tgc status` in your terminal works with or without the plugin.

Claude runs only checks that change nothing: `uname -sm`, `command -v tgc`, `tgc version` and
`tgc status`. It shows you each other command or links to its page, and you run it in your own
terminal. Type your two-step password only in the terminal.

The plugin itself reads, stores and sends no personal data. The output of the checks is part of your
Claude Code session.

## Remove the plugin

If you installed it from the repository:

```text
/plugin uninstall tgc@tgc
/plugin marketplace remove tgc
```

If you added it on claude.ai, remove it on claude.ai.

Removing the plugin does not remove TGC. `tgc uninstall` removes what `tgc setup` added.
