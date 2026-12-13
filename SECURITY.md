# Security policy

tgc acts as your Telegram account and as your bot, and it keeps the sign-in and the bot token in
the macOS keychain. A vulnerability can give another person access to your Telegram chats, so
report it privately.

## Report a vulnerability

- Do not open a public issue, a pull request or a discussion about it.
- Use [Report a vulnerability](https://github.com/overpas/tgc/security/advisories/new). Only the
  maintainer sees the report.
- Give the tgc version (`tgc version`), the macOS version, the steps to reproduce and the effect.
  Remove your phone number, your message text, tokens and keys from logs and screenshots.

## What to expect

- The maintainer replies in the report and tells you when a fix is available.
- The fix goes into the newest version on `main`. Earlier versions get no fixes.
- The advisory becomes public after the fix, with credit to you if you agree.
