---
name: setup
description: Sets up TGC (work with Claude Code sessions from Telegram on your phone) and finds out why TGC stopped. Use when the user asks to set up, install or check TGC, to use Claude Code from Telegram or the phone with TGC, or says that TGC does not work or has stopped.
---

# Set up TGC

TGC is a program on the user's own computer that connects Claude Code to Telegram. Find the state of
TGC with the checks below, show the next command, and check again when the user comes back.

## Rules

- Run only these checks, which change nothing: `uname -sm`, `command -v tgc`, `tgc version`,
  `tgc status`, and a look for the file `tgc` in a folder.
- Never run the installer, `tgc setup`, `tgc start`, `tgc update`, `tgc uninstall` or another command
  that changes something, also when the user asks you to in this flow. Show the command, or the link
  where this skill gives a link, and the user runs it in their own terminal. Tell them not to run it
  with the `!` prefix, because the setup needs a real terminal for the QR code and the password.
- Never ask for the two-step password or a sign-in code. Tell the user to type them only in the
  terminal, because the text of a session is stored and sent to the model.
- If this session does not run on the user's own Mac or Linux computer, for example a cloud session,
  claude.ai or Cowork, say that the setup needs Claude Code on that computer, and stop.

## 1. The computer

Run `uname -sm`. TGC supports `Darwin` and `Linux` on `arm64`, `aarch64` or `x86_64`. Its
requirements are:

- macOS 13 or later, or
- a Linux desktop on x86-64 or ARM64 with systemd 240 or later and a Secret Service (GNOME Keyring,
  KWallet or another), for example Ubuntu 22.04, Debian 12 or Fedora 39 or later.

On another system or CPU, say that TGC does not support this computer, name the supported systems,
show no install page and stop.

## 2. Is TGC installed?

Run `command -v tgc`. When it prints nothing, look for `~/.local/bin/tgc`. When the file is there,
use its full path in each later command, also in the commands that you show. When it is not there,
ask if the user installed TGC to another folder.

When TGC is not installed, show the requirements and say:

1. The user needs Claude Code and a Telegram account with two-step verification. They turn it on in
   Telegram first: Settings > Privacy and Security > Two-Step Verification.
2. They install TGC themselves with the steps on https://github.com/overpas/tgc#install. Give the
   link only: do not write an install command, because the user must take it from the page of TGC.
3. Then they come back here, before `tgc setup`.

## 3. The state of TGC

Run `tgc version` and `tgc status`. When a command fails, show what it printed and explain it.

**Not set up.** Say what the setup does:

- It signs in to the user's full Telegram account, as a new desktop device.
- It creates a bot and the Community "Claude Code" in that account.
- It adds hooks to `~/.claude/settings.json` and the TGC add-on to Claude Code.
- It starts TGC now and at each login.

`tgc uninstall` removes these. Also say that after the setup, a copy of this plugin that they added
on claude.ai no longer loads in terminal sessions on this computer, because the TGC add-on has the
same name, `tgc`. `tgc status` in their terminal always works. To use `/tgc:setup` after the setup,
they follow https://github.com/overpas/tgc#guided-setup-in-claude-code.

Then ask if they want to set up TGC with all of this, the hooks and the add-on for Claude Code
included, and wait for a yes. Without a yes, stop. After a yes, show the command, which they run in
their own terminal:

```bash
tgc setup
```

The user scans the QR code in Telegram (Settings > Devices > Link Desktop Device) and types the
two-step password in the terminal.

**Stopped.** When the status names a problem, explain it and show the fix that the status names.
When neither a problem nor another line names a fix, show `tgc start`.

**Another line that names a fix**, for example that a part is off or missing: explain it and show
that fix, also when TGC runs.

**An update is available.** Say so and link to https://github.com/overpas/tgc#update.

**Runs.** Say so. Sessions that were open during the setup take prompts from Telegram only after
`/reload-plugins` or a new start. Then show the first steps:

1. Open the Community "Claude Code" in Telegram.
2. Send `/new` in the Main chat to start a session.
3. A message in the topic of a session is a prompt.

For the rest, link to https://github.com/overpas/tgc#readme.
