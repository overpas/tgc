# 0001. Telegram modules: gotd/td, rsc.io/qr and an own Bot API client

- Status: accepted
- Date: 2026-12-06
- Feature: session-topic

## Context

tgc needs the account calls of Telegram (MTProto), the bot calls (Bot API) and a QR code in the
terminal for the sign-in. Each module that tgc links is part of what the owner trusts, so each one
is a decision of the owner (code conventions). The program of spike a made each account call with
`github.com/gotd/td`, drew the QR code with `rsc.io/qr`, and made the bot calls with `net/http`;
each call worked on a real account ([spike notes](../investigations/m0-spikes.md)).

## Decision

tgc adds two modules: `github.com/gotd/td` for the account calls and `rsc.io/qr` for the QR code.
The bot calls go through a small client of tgc on the standard library.

## Invariants

- tgc imports no module outside the standard library, tgc itself, `github.com/gotd/td`,
  `rsc.io/qr` and the modules of later accepted records. Why: the program ships as one executable,
  and each module that it links is part of what the owner trusts. Source: user. Enforced by: the
  depguard allow list of the lint gate.
- Only the account side uses MTProto; every message, edit and button goes through the Bot API,
  except the desk prompts that the account posts as the owner
  ([0009](0009-desk-prompts-from-the-account.md)). Why: the bot carries all conversation, and the
  account never reads message content (architecture plan, risks). Source: user. Enforced by:
  none.

## Left to code

The versions, the shape of the Bot API client, and which Bot API methods it covers.

## Alternatives

- A Bot API library (`github.com/go-telegram/bot`): one more module to trust, and not used in a
  spike.
- `gotd/td` for the bot too, over MTProto: the bot side was measured on the Bot API, and a fake
  for the tests would have to speak MTProto.

## Consequences

- The fake bot side of the tests is a plain HTTP server.
- `gotd/td` brings its own indirect modules; they do not enter the allow list, because tgc does
  not import them.
