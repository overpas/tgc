# tgc — Telegram Community as a remote for all Claude Code sessions

## Context

The official Telegram plugin is a per-session MCP child process: it needs Bun, has a multi-step
pairing setup, and binds one bot to one session (a second session that loads it kills the first
one's poller). The goal is a different model: a Telegram **Community** ("Claude Code") with one
group per project and one topic in that group per Claude Code session on this Mac — created and
removed automatically, drivable from the phone, with new sessions startable from Telegram.

Decisions made: **Community of project groups, one topic per session** layout (a project is a
folder in the left pane of the desktop app; user decision 2026-12-06, replaces one group per
session), **full two-way** control of sessions the bridge did not start, **Go single binary**.

## Verified facts the design rests on (checked 2026-12-05)

**Telegram**
- Bot API (10.5) cannot create/delete/join chats and has no Community methods (bots only *see*
  `community_chat_added/removed`). User account over MTProto is required for provisioning.
- Community methods (Layer 236, not yet on core.telegram.org; taken from tdesktop `api.tl`):
  `communities.create`, `communities.togglePeerLink` (add/remove a chat). A Community holds
  **supergroups/channels you own** and **private chats with bots you own**. TDLib default cap:
  100 chats + 100 bot chats per Community.
- Provisioning calls: `channels.createChannel(megagroup)`, `channels.inviteToChannel`,
  `channels.editAdmin`, `channels.editTitle`, `channels.deleteChannel`, `folders.editPeerFolders`.
- A bot must still do the talking: messages posted as the user don't push-notify and can't carry
  inline buttons. Bot as admin reads all group messages. Group limits: 20 bot msgs/min per group
  (shared by all topics of the group), 4096 chars/message, **no streaming drafts in groups**
  (`sendMessageDraft` takes a private chat only).
- `gotd/td` (Go) is at Layer 236 and has the raw Community methods.
- Unknowns: daily chat-creation quota (plan for `FLOOD_WAIT`), exact membership cap (~500).

**Telegram topics (checked 2026-12-06)**
- A supergroup becomes a forum at creation (`channels.createChannel` with `megagroup` and `forum`)
  or later (`channels.toggleForum`, owner only). The Bot API cannot turn forum mode on.
- A bot admin with `can_manage_topics` creates, renames, closes and reopens topics through the Bot
  API (`createForumTopic`, `editForumTopic`, `closeForumTopic`, `reopenForumTopic`); with
  `can_delete_messages` it deletes a topic together with all its messages (`deleteForumTopic`).
  Sends take `message_thread_id`. Topic title: 1–128 chars. The General topic (id 1) cannot be
  deleted; it can be closed, hidden and renamed.
- Each topic has its own unread count, notification setting and pinned messages. Bot command
  menus are scoped per chat, never per topic.
- No documented cap on topics per group (a third-party list says 1,000,000) and no documented
  rate for topic creation. Measured (spike e): the bot created 23 topics in 30 s before a 35 s
  wait; topic deletion got no wait; **edits count against the 20/min of the group** like new
  messages; the owner (group creator) can post in a closed topic and the bot receives it.
- Measured on Telegram for Android, second account: a forum group inside a Community shows in the
  Community list with its latest topics in the preview line; a tap opens the list of topics; each
  topic has Mute, Close and Delete; the group menu offers "View as messages" (all topics in one
  feed).
- Topics also exist in a private chat with a bot (Bot API 9.3/9.4: the bot creates them, drafts
  stream there).

**Claude Code (v2.1.337 on this machine)**
- Live-session registry: `~/.claude/sessions/<pid>.json` (`sessionId, cwd, name, kind,
  entrypoint cli|claude-desktop, hostSessionId, status busy|idle`) and `claude agents --json`.
  Desktop-app sessions appear there too.
- User-level hooks in `~/.claude/settings.json` fire in terminal, desktop app and SDK sessions:
  `SessionStart/End`, `UserPromptSubmit`, `PostToolUse`, `MessageDisplay`, `Stop`
  (`last_assistant_message`), `Notification`, `PermissionRequest` (can block up to its timeout and
  races the local dialog — first answer wins).
- Mods run in terminal + desktop Code tab; `$.prompt.submit({text, asUser:true})` starts a turn as
  the user. This is the only supported way to type into a session someone else launched.
- Bridge-started sessions: `claude -p --input-format stream-json --output-format stream-json
  --include-partial-messages --permission-prompt-tool stdio --session-id <uuid>` gives streaming,
  follow-up input, `interrupt`, and `can_use_tool` control requests with no timeout
  (same protocol the SDK and the Go project cc-connect use).
- Dead ends: Channels (CLI-only, chosen at launch, one session per bot), Remote Control (closed),
  the cross-session inbox socket (messages arrive as "another session", no user authority).
- Two processes must never resume the same session id at once (transcript corruption).
- Projects: the desktop app groups sessions in its left pane by the folder that the session
  started from. For a session in a worktree it stores the worktree as `cwd` and the repository
  folder as the origin; the live-session registry has only `cwd` (checked 2026-12-06 on Claude
  Code 2.1.335).

## Architecture

Diagram: [architecture overview](architecture.md).

In words: three layers. **Telegram** (the Community, your account, the bot) ⇄ **tgc daemon**
(Provisioner acting as you, Messenger acting as the bot, Reconciler + state, two session drivers)
⇄ **Claude Code** (its live-session registry, sessions tgc started, sessions you started with
tgc hooks + mod loaded). Your account is used only to manage chats; the bot carries every message.

### Layout in Telegram
| Telegram | Claude Code | Created by | When |
|---|---|---|---|
| Community "Claude Code" | all sessions on this Mac | your account | setup |
| Main chat (bot private chat) | tgc itself | your account links it | setup |
| Forum group, one per project | a project (a folder in the desktop app's left pane) | your account | first session of the project |
| General topic of the group | the project: `/new` here starts a session in it | Telegram | with the group |
| Topic, one per session | a session | the bot | `/new` for a session of tgc; for a desk session, as soon as it is live and has a conversation |

Project of a session = the main worktree of the git repository that holds its `cwd`, else `cwd`
itself. Why: the registry has only `cwd`, and this rule gives the folder that the desktop app shows
for worktree sessions. Group title = folder name, description = full path.

Why this layout beats one group per session:
- Your account creates one group per project, not one per session, so creations are rare and the
  `FLOOD_WAIT` and anti-abuse exposure shrink. Every per-session operation (create, rename, close,
  delete a topic) goes through the bot.
- The 100-chats-per-Community cap counts projects, not sessions.
- The phone shows the same tree as the desktop app: project, then its sessions.

What it costs:
- One 20 msgs/min budget per group, shared by all live sessions of the project (see Messenger).
- One command menu per group, the same in every topic.
- An ended session's topic is closed (a lock in the list). The owner can still post there and
  the bot receives it, so a message in it can resume the session; the bot reopens the topic.

Rejected: every session as a topic of the bot's private chat. It needs no user account and allows
streaming drafts, but it has no project level. It stays the fallback if the user-account route
fails.

### Why a bot is needed in addition to the user account
- **Notifications / unread badges**: anything posted through your own account is an outgoing
  message — the phone doesn't ring and the chat never shows unread (observed client behaviour).
- **Who said what**: without a bot both sides of the conversation are your own bubbles.
- **Buttons and command menus**: only bots can attach inline keyboards (Allow/Deny, option
  pickers) and a per-chat `/` menu.
- **Quiet account**: all high-volume traffic (messages, edits) goes through the bot token; the
  user account makes a few calls per session, which keeps it away from anti-abuse heuristics.
- A bot-less mode is technically possible (plain-text replies, no alerts) but loses all four.

### Standalone software pieces
| Piece | What it is | Runs |
|---|---|---|
| `tgc` daemon | the one program doing the work | always, LaunchAgent |
| `tgc setup` | install wizard, same executable | once |
| `tgc hook` | reporter/approval relay Claude Code calls, same executable | momentarily per hook |
| tgc mod | JS mod Claude Code loads into each session; embedded in the executable | inside each session |

Not shipped by us: the Telegram bot account (created at setup, hosted by Telegram), the Community,
the my.telegram.org app registration, Claude Code itself. No cloud server; no Bun/Node/Python.
So: **one executable + one embedded mod**.

### Components
1. **Provisioner** — the only code that uses the user account, once per project, never per
   session. Idempotent operations behind a rate-limited queue that honours `FLOOD_WAIT`: create a
   forum supergroup → invite bot → promote to admin with `can_manage_topics`,
   `can_delete_messages`, `can_pin_messages` → `togglePeerLink` into the Community → set
   title/description (folder name, path). Also mirrors prompts typed at the desk **as the user**
   into the session's topic so they show as normal outgoing bubbles (message ids recorded so the
   bot doesn't route them back).
2. **Messenger** — one bot for all chats. Accepts updates only from the owner's user id (learned
   from the user-account login, so no pairing step). Routes by (group, topic). Manages the topics:
   create when the Reconciler needs one, rename when the session's name changes, close when it
   ends, reopen on resume, delete after retention. Renders: assistant text (Markdown → Telegram HTML, chunked), one
   "activity" message per turn edited in place for tool calls, a fresh message for the final
   answer so the phone pings, diffs/long output as expandable quotes or files, permission
   requests and `AskUserQuestion` as inline keyboards, per-group command menu (`/new /list /stop
   /mode /model /close`; session commands act on the topic they are sent in), a pinned
   status message per topic. **One send queue per group** under the 20/min limit, shared by its
   topics, in priority order: permission requests and questions, final answers, then activity
   edits, which coalesce (only the latest state of each activity message is sent). Edits use the
   same budget as messages (spike e).
3. **Reconciler** — single loop comparing live sessions with existing groups and topics. Two
   keys: project path → group; session key (`hostSessionId` when present (desktop), else
   `sessionId`) → (group, topic). Mirrors every live interactive session: a topic as soon as the
   session has a conversation, also an idle session and one that runs when tgc starts, and the
   project's group when its first session needs a topic. Why: a full mirror of the project folders
   and sessions is the intent of tgc (owner decision 2026-12-09). Ignores the processes with no
   conversation (pre-warmed desktop processes, a new session before its first prompt), whose topic
   would have nothing to show, and `daemon-worker` kinds, background agents, `claude -p` runs and
   the sessions of tgc. A first sync of many sessions goes through the group queue within the
   limits of spike e. On session end: close the topic;
   delete it after a retention period. Groups stay while the project has topics. Resume of
   a known session reuses its old topic.
4. **Session adapters** behind one interface (`Send`, `Interrupt`, `AnswerPermission`, event stream):
   - **Owned**: child `claude -p` stream-json processes. Full fidelity: partial text, interrupt,
     permissions without timeout, mode/model switching. `/close` stops the process and prints
     `claude --resume <id>` so the session can be continued at the desk. No `/handoff` command:
     it would differ from `/close` only in the look of the topic (owner decision 2026-12-10).
     When a desk session continues a session that an Owned process runs, tgc stops that process.
   - **Attached**: discovery from `~/.claude/sessions/` (fs watch) + `claude agents --json`
     reconcile + `SessionStart/End` hooks. Output from hooks (`UserPromptSubmit`, `PostToolUse`,
     `MessageDisplay`, `Stop`, `Notification`). Permissions via a blocking `PermissionRequest`
     hook. Prompts via the mod, which holds a connection to the daemon and calls
     `$.prompt.submit({asUser:true})`. Known gaps: no token-level streaming, soft stop only
     (`continue:false`).
   - Writing in the topic of an **ended** session resumes it as an Owned session (after checking
     the registry that it is not live elsewhere).
5. **`tgc hook <event>`** — tiny subcommand of the same binary; Claude Code hooks call it, it
   forwards stdin JSON to the daemon socket and (for permissions) waits for the answer. Fails
   open and fast if the daemon is down so Claude is never blocked by the bridge.
6. **tgc mod** — small JS mod packaged as a local Claude Code plugin, embedded in the binary and
   written out at install time. Sole job: prompt injection for attached sessions.
7. **Main chat** — the bot's private chat, linked into the Community (owned-bot chats are allowed
   there). `/new` → folder picker built from recent project dirs → the project's group appears if
   it is new, and the session's topic appears in it; `/list`, `/status`. Later: free text goes to
   an orchestrator Claude session with tools for create/list/stop.
8. **General topic of a project group** — `/new` starts a session in that project with no folder
   picker; `/list` lists the project's sessions.

### Setup guide (what a user does)
1. Have ready: a Mac with Claude Code installed and signed in; Telegram on the phone.
2. Install `tgc` (one file).
3. Run `tgc setup`: scan the QR code from Telegram Settings → Devices → enter the two-step
   password if set. tgc then creates the "Claude Code" Community by itself; a later setup uses
   the Community that tgc created before.
4. Open Telegram: the Community has a Main chat. Start Claude on the Mac and its topic appears in
   the group of its project, or send `/new` in Main.

**api_id: one for the app, not one per user.** Telegram issues api_id/api_hash per application
(API Terms 2.1: "You must obtain your own api_id for your application"); nothing requires each
end user to register. Release builds of tgc embed tgc's own api_id, like any third-party client.
Constraints that follow:
- The id must not sit in a public repo: ids found published are throttled server-side
  (`API_ID_PUBLISHED_FLOOD`). Inject it at release-build time; source builds need
  `TGC_API_ID` / `TGC_API_HASH` (also the override for users who prefer their own).
- Protection in the binary: a speed bump only. Store it scrambled (e.g. XOR with a build-time
  key) so `strings` and automated scanners don't find it. No anti-debugging, no key server: the
  client must send the id/hash itself, so anyone with a debugger can read them (official clients'
  ids are public knowledge for the same reason), and a relay that hid them would have to hold
  users' account keys. The real fallback if the id is ever throttled is the override path.
- Shared fate: tgc becomes "an app" under the API Terms. The registering account is
  responsible; on a breach Telegram gives 10 days, then cuts API access for every user.
- Terms for a distributed app: name without "Telegram", no Telegram logo, state that it uses the
  Telegram API. One api_id per phone number, so the maintainer's number is tied to tgc.

Behind the scenes setup also creates the bot through @BotFather from the user account (or accepts
a pasted token), installs the user-level hooks and the mod, and registers the LaunchAgent. Secrets
(MTProto session, bot token) go in the macOS Keychain. `tgc uninstall` reverses it. Uses a **new**
bot; the official Telegram plugin should be disabled to avoid two consumers on one token.

### Risks to state plainly
- **The user-account session is an unscoped login.** Telegram has no limited-permission tokens
  for user accounts: the stored key can read every non-secret chat, send as the user, and receive
  login codes for new devices (codes go to logged-in sessions). Mitigations, all in scope:
  - Keychain item restricted to the tgc build that stored it, never a plain file — this Mac runs coding
    agents with shell access, and a readable file would be exposed to any (prompt-injected) session.
  - `tgc setup` requires two-step verification to be on (a stolen session then can't complete a
    new login on its own).
  - The Provisioner calls a fixed short list of methods (create/rename/link/archive/delete own
    chats) and never reads message content. Session shows as "tgc" under Settings → Devices and
    can be terminated from the phone.
- **"Under observation".** Telegram's wording for every account that logs in via an unofficial
  client; it does not define what it means. Stated ban triggers are flooding, spamming and faking
  counters; appeal is by email to recover@telegram.org (human-read). tgc only creates private
  groups containing the user and their own bot and never contacts anyone else, so the exposure is
  a false positive on bursts of group creation → one group per project (not per session), lazy
  creation, a provisioning queue that honours `FLOOD_WAIT`, a daily cap. Probability can't be quantified; the consequence is losing the main
  account.
- **AI clauses.** API Terms §1.5 (client API): no using data obtained from Telegram to "train,
  fine-tune or otherwise engage in the development, enhancement or deployment" of AI models; no
  exception wording; also points to separate Content Licensing / AI Scraping terms (not reviewed).
  Bot Developer Terms §4.3 (Bot API): bans data collection for datasets/ML, but allows using data
  users submit "directly and voluntarily" with informed consent; Telegram documents "AI features
  for bots". Design rule that follows: **all conversation content flows through the bot; the
  user-account client never reads message content and nothing it sees is passed to Claude.**
  No feature may let Claude read Telegram history through the user account. Not legal advice.
- Community methods are undocumented outside client source; chat-creation quota is unknown.
- stream-json control protocol and transcript format are not formally stable → pin/feature-detect
  Claude Code versions; never parse transcripts except for one-time history backfill.

## Other agents later (not a requirement now)
The Telegram half (Provisioner, Messenger, Reconciler, state) is agent-neutral; only the session
drivers and the discovery source are Claude-specific. Adding Codex or another harness = one more
driver. To keep that door open at no cost now: no Claude-specific types in the core, an `agent`
field on every session record, and the per-chat command menu built from what a driver reports it
supports. Expected shape (from memory, not verified in this research):
- Sessions tgc starts: feasible for most agents via their headless/JSON modes; a single driver for
  the Agent Client Protocol (ACP) would cover every agent that speaks it.
- Sessions the user starts: depends on each agent offering hooks, a live-session list and a
  supported way to submit a prompt into a running session. Claude Code has all three; most others
  don't, so they would be mirror-only, or need to be launched through a `tgc run <agent>` wrapper.

## Suggested build order
- **M0 spikes** (each a throwaway program, decides go/no-go): (a) gotd QR login, create
  supergroup, add bot, link into a Community that the program creates, measure `FLOOD_WAIT`; (b) mod receiving
  an external trigger and calling `$.prompt.submit` in terminal *and* desktop; (c)
  `PermissionRequest` hook racing the terminal dialog; (d) spawned `claude -p` authenticating
  under a LaunchAgent (keychain access); (e) topics: the bot creates topics in a forum group
  inside the Community, measure the rate and whether activity edits count against the group's
  20/min, and whether the owner can post in a closed topic.
- **M1** Owned sessions end to end: setup, Main `/new`, project group and session topic creation,
  conversation, permissions.
- **M2** Attached sessions: discovery + mirroring, then mod input, then hook permissions.
- **M3** Lifecycle polish: retention/cleanup, resume-ended, handoff, files/images, orchestrator.

## Layout
The code is divided by responsibility. The table gives the main responsibilities, not the packages:
which packages exist is left to the code.

| Part | Responsibility |
|---|---|
| Account | Everything that tgc does as the user: the Provisioner. |
| Bot | Everything that tgc does as the bot: the Messenger, with the rendering for Telegram. |
| Loop | The decisions: the Reconciler, which maps projects to groups and sessions to topics, and connects the Telegram parts with the drivers. |
| Session drivers | Everything that is specific to one agent: its terms, files, flags and protocol, and what tgc installs in it. |
| Secrets | Access to the secret store of the system. |
| System services | The background run and the windows at the desk, with one implementation for each system behind the same functions. |
| State and settings | The records of projects and sessions, and the settings of the owner, between two runs. |
| Command | The terminal commands, and the daemon that it builds from the other parts. |

The boundaries between them:
- Only a session driver, with the mod that it installs, knows the terms of Claude Code, as
  [decision 0004](decisions/0004-package-layout.md) says. The other parts get events and choices in
  neutral terms.
- The account, the bot and the drivers do not use the loop, and the Telegram parts and the drivers
  do not use each other. Why: another agent then needs only a new driver. Why (inferred): a change
  in Telegram or in an agent stays on its side. Source: user. Enforced by: the
  import rules of the lint config.
- Only the account part uses the client library of the user account, and only the secrets part calls
  the secret store directly, as decision 0004 says. The other parts reach the store through it.
  Enforced by: the import rules of the lint config.

## Verification
- Spikes M0 a–e each end with an observable result in Telegram or the terminal.
- M1: `/new` in Main → the project's group appears in the Community on the phone with a topic
  for the session → prompt → streamed reply →
  a Bash permission button approves → `/close` → `claude --resume <id>` continues at the desk.
- M2: with sessions open at the desk, start tgc → each live session that has a conversation gets
  its topic at once; start `claude` in a terminal and a session in the desktop app → both topics
  appear in the group of their project with the first prompt (a worktree session lands in the
  group of its repository); desk-typed prompt shows as own bubble; phone prompt runs in the live session;
  permission answered from the phone; closing the session closes its topic.
- Unit tests for the reconciler (fake provisioner/registry, project-path rule) and the Markdown→Telegram renderer;
  integration test against Telegram's test DC for provisioning.
