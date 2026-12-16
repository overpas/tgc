# Linux support

## Goal

Before this feature, tgc runs only on macOS. After it, an owner who works with Claude Code on a
Linux desktop installs, sets up, runs, updates and removes tgc as on a Mac, and sees the same
behavior in Telegram. The behavior on macOS does not change. Source: user (issue overpas/tgc#23 and the
decision board).

## Users and flows

The owner is the only user, as in [feature 1](../session-topic/business-spec.md). Each flow is the
flow of the same name on macOS ([run in the background](../run-in-background/business-spec.md)),
with the Linux parts of the desktop in place of the macOS parts.

- Install: the owner runs the install line of the README on Linux. It downloads the build for the
  processor of the computer and puts `tgc` in `~/.local/bin`, with no `sudo`.
- Setup: the owner runs `tgc setup`, scans the QR code, and tgc keeps the sign-in and the bot token
  in the secret store of the desktop. At the end tgc runs in the background and starts at each
  login.
- Each day: the owner logs in; tgc starts with no window. At logout or shutdown, tgc pauses the open
  sessions.
- A problem that only the owner can fix: a desktop notification names the problem and the fix, and
  `tgc status` shows it again.
- Update, stop, start, status, sign-out and uninstall: as on macOS.

## Acceptance criteria

Install and update:

1. On Linux on x86-64 or ARM64, the install line downloads the Linux build for that processor,
   checks it against the checksums of the release and installs it. On another system or processor
   it stops with a message and installs nothing.
2. When the install folder is not on the search path, the installer prints the line to add to the
   shell profile of the owner.
3. Each release has a Linux build for x86-64 and for ARM64, next to the macOS builds.
4. `tgc update` on Linux installs the newer Linux build. No message on Linux talks about the macOS
   keychain or a login password dialog.

Secrets:

5. On Linux, tgc keeps the sign-in and the bot token in the secret store of the desktop (GNOME
   Keyring, KWallet or another Secret Service), and in no file.
6. With no secret store, `tgc setup` stops before the QR code, says that tgc needs the secret store
   of a desktop, such as GNOME Keyring or KWallet, and changes nothing.
7. `tgc signout` and `tgc uninstall` delete both secrets from the secret store.

The run in the background:

8. At the end of the setup, tgc starts in the background at once and at each login of the owner.
   The setup changes no system setting: it does not make tgc run while the owner is logged out.
9. After a crash or a kill, tgc starts again by itself within 30 seconds.
10. At logout or shutdown, tgc pauses each open session, as at Ctrl+C.
11. `tgc stop` stops tgc until `tgc start` or the next login. `tgc start` starts it, or starts it
    again. `tgc status` says if tgc runs, where the log is and the last problem.
12. After a problem that only the owner can fix, tgc does not start again by itself until
    `tgc start` or the next login.
13. On such a problem, tgc shows a desktop notification titled tgc with the same reason and fix as
    on macOS. When the desktop has no notification service, the reason is only in the log and in
    `tgc status`, and tgc still stays stopped.
14. The log is `tgc.log` in the folder `tgc` of the state folder of the owner (by default
    `~/.local/state/tgc/tgc.log`, or under the folder that `XDG_STATE_HOME` names). tgc keeps only
    its recent part, and it holds no secret.

Removal:

15. `tgc signout` stops tgc and removes the start at login. `tgc uninstall` also removes the log
    folder, as on macOS.

Texts:

16. On Linux, no text of tgc in the terminal or in Telegram names the Mac, macOS, the keychain or
    System Settings: it says "this computer" and the "secret store" in their place. On macOS each
    text stays as it is.
17. In the list of devices of the Telegram account, the sign-in of tgc on Linux shows the system
    Linux.

Documentation and checks:

18. The README gives the Linux requirements (a desktop with systemd 240 or later and a Secret
    Service, on x86-64 or ARM64, for example Ubuntu 22.04, Debian 12 or Fedora 39 or later), the
    install steps, the log path, that desk sessions on Linux come only from the terminal, and that
    tgc does not run while the owner is logged out unless the owner turns on lingering.
19. CI runs the static analysis, the unit tests and the end-to-end tests on Linux too.

## Scope

- In: setup, the background run, the secrets, the log, the notification, update, install, sign-out,
  uninstall, the texts, the README and CI on Linux.
- Out: a Linux machine with no desktop secret store (a server), lingering, distributions with no
  systemd, a signed or packaged Linux build (deb, rpm, snap), and processors other than x86-64 and
  ARM64.

## Edge cases and errors

- The secret store is locked at the start in the background: tgc cannot read the sign-in and does
  not run until the store opens; the desktop may ask for the password to open it.
- The owner turned the start at login off with systemd: `tgc start` says how to turn it on again,
  as on macOS for System Settings.
- The tgc file moved after the setup: `tgc status` says that the tgc file is gone and to run
  `tgc setup` again, as on macOS.
- The owner turned on lingering: tgc starts at boot, and does not run until the secret store opens.

## Security and privacy

- The sign-in gives full access to the Telegram account. On Linux it is only in the secret store.
  While the store is open, any program of the owner can read it with no question; the README says
  so, as it differs from macOS.
- The start-at-login file and the log hold no secret, and only the owner can read them.

## Assumptions

- none

## Platforms

macOS 13 or later (no change) and Linux desktops with systemd 240 or later and a Secret Service,
on x86-64 and ARM64.

## Design

[Decision board](https://claude.ai/artifact/YDnQMaKSdjtiVaqgzjBGgR). No new screen: the feature
adds no Telegram message and changes only words on Linux.
