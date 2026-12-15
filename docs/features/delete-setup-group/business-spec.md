# Delete the setup group at the end of setup

## Goal

After setup, the Community "Claude Code" shows a group "tgc" that has no purpose for the owner.
Setup needs a group only to create the Community. Setup deletes that group when it is not
necessary, so that the Community holds only the Main chat and the groups of the projects.

## Users and flows

The owner is the only user.

- First setup:
  1. The owner runs `tgc setup` and signs in, as before.
  2. Setup makes the bot, then a service group "tgc · setup" with a description that says that tgc
     deletes it when setup ends.
  3. Setup makes the Community "Claude Code" from the service group and links the Main chat into
     it.
  4. Setup removes the service group from the Community and deletes it.
  5. The terminal says that setup is complete. The Community holds the Main chat only.
- Setup when the deletion fails:
  1. Steps 1 to 3 of the first setup.
  2. Telegram does not delete the group. The terminal says that the setup group of tgc stays and
     that the next `tgc setup` deletes it. The text fits the group "tgc" of an earlier version too. Setup completes and tgc starts.
  3. The owner runs `tgc setup` again. It deletes the group and makes no new one.
- Owner of an earlier version: the Community holds the group "tgc" from an earlier setup. The
  owner runs `tgc setup` again. It deletes that group and makes no new one.

## Acceptance criteria

1. After a first setup, the Community "Claude Code" holds the Main chat and no group, and the
   account has no group that setup made.
2. While setup runs, the group that it makes has the name "tgc · setup" and a description that
   says that it is a service group of setup and that tgc deletes it when setup ends.
3. Setup creates the Community from the service group, never from the Main chat. Why: Telegram
   refused a Community with the Main chat as its first chat (`CHAT_SAVE_PMC_FAILED`, measured
   2026-12-06, spike a).
4. When Telegram asks tgc to wait before the removal or the deletion, setup shows the wait and
   continues by itself, as for the other setup steps.
5. When the deletion fails, setup completes, tgc starts, and the terminal names the group that
   stays and says that the next `tgc setup` deletes it.
6. A setup on an install that has a group from an earlier setup deletes it and does not make a
   group again. This includes the group "tgc" of an earlier version.
7. A second setup after a first setup with a successful deletion makes no group.
8. `/new` and `/list` work in the Main chat and in the groups of the projects. In a group that an
   earlier setup left, they get no answer.
9. `tgc uninstall` works when setup left no group, and deletes a group that setup left.
10. Setup puts no picture on the service group.

## Scope

- In: the name and the description of the service group, its deletion at the end of setup and at
  a later setup, the chats that accept `/new` and `/list`, the uninstall with no group.
- Out:
  - A deletion of the group of an earlier version by `tgc update` or by the background run. The
    owner runs `tgc setup` one time after the update; the release notes say so.
  - A picture for the service group.

## Edge cases and errors

- Setup stops after it made the service group and before the Community: the next setup uses the
  same group to make the Community, then deletes it.
- Setup stops after the Community and before the deletion: the next setup deletes the group.
- The owner deleted the group in the Telegram app: setup treats it as deleted and continues.
- The Community has the Main chat as its only chat after the deletion. Telegram keeps it (see
  Assumptions).

## Security and privacy

- None new. Setup uses the sign-in of the account for one more removal and one more deletion of a
  chat that tgc made. It reads no messages.

## Assumptions

- Telegram keeps a Community whose only chat is the private chat of a bot. Measured: a Community
  stays when its first group is deleted after a second group was linked (the user, 2026-12-15, in
  the Telegram app), and a Community with no linked chat stays (spike a, 2026-12-06). Not measured
  with only the chat of a bot left: one real setup on the test account must confirm it.

## Platforms

macOS for tgc. Telegram on any device for the owner; the manual check uses Telegram for Android.

## Design

Decision board: https://claude.ai/artifact/SRYaZ9NSTJMHiquC5qV523. No design artifact: the feature
has no screen of its own.

- Terminal, setup: as before; one more warning line when the deletion fails.
- Telegram: the Community "Claude Code" with the Main chat and the project groups only.
