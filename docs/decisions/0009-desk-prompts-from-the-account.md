# 0009. Desk prompts from the account of the owner

- Status: accepted
- Date: 2026-12-08
- Feature: desk-sessions

## Context

Feature 7 shows the prompts that the owner types at the desk in the topic of the session. The
roadmap asks for them "as messages of the owner", and the architecture plan gives this job to the
account side. [0001](0001-telegram-modules.md) says that every message goes through the Bot API.
A message of the account shows on the right side and rings no phone; a message of the bot shows
on the left side and takes 1 of the 20 messages per minute of the group (spike e). The owner chose
the account on the decision board.

## Decision

The account side posts each desk prompt as a text message of the owner in the topic of the
session. The loop keeps the id of each such message, and the bot ignores an update with that id.
When the send fails, the bot posts the prompt under the label "You at the desk". This changes one
invariant of [0001](0001-telegram-modules.md): the account sends the text of desk prompts.

## Invariants

- The account sends only the text of a desk prompt of the owner, only to a topic of a group that
  tgc made, and never reads a message. Why: the account stays near normal use, and nothing that the
  account sees goes to Claude (architecture plan, risks). Source: user (decision board,
  prompt-sender). Enforced by: none.
- An update of a message that the account posted for a desk prompt never reaches a session and
  gets no answer. Why: else a desk prompt comes back as a second prompt (business spec, criterion
  15). Source: user. Enforced by: an e2e test that sends the update of a mirrored prompt into a desk
  topic and sees no answer.
- The prompt shows above the progress message and the answer of its turn. Source: user (business
  spec, criterion 14). Enforced by: a unit test of the loop with a fake account and a fake bot.

## Left to code

The deadline of the send, the split of a long prompt, and where the loop keeps the ids.

## Alternatives

- A bot message that quotes the prompt under "You at the desk": the prompt shows on the left side
  and uses the limit of the group; the owner did not pick it.

## Consequences

- The account makes one call for each desk prompt, not only a few calls for each project.
- The later isolated mode cannot mirror desk prompts as the owner.
- Only the manual check on a real phone tests the real send; the build tests a stand-in.
