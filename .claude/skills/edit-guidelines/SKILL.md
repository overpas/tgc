---
name: edit-guidelines
description: Allow edits to the protected guideline files (AGENTS.md, CLAUDE.md, .claude/agents/, .claude/skills/, .claude/hooks/, .claude/workflows/, .claude/settings*.json, .agents/, .skills/, .codex/, .claude-plugin/, .agent-kit/) for the rest of this turn. Only the user can run it.
argument-hint: "<the guideline change that the user wants>"
disable-model-invocation: true
---

# Edit guidelines

The user ran this command, so the guideline guard allows edits to the protected files until the
next user message. The change to make: $ARGUMENTS

## Rules

- Change only what the user asked for in this turn. If the request is not clear, ask before the
  edit.
- Use 1-3 sentences per entry: the purpose, then the rule, then its scope or exit condition when it
  is not permanent. The case that caused it is at most an example.
- Before the edit, show the essence in one or two sentences and get the user's yes with
  AskUserQuestion, because a new message ends the turn that unlocks the files.
- Before the edit, compare the change with AGENTS.md, the skills and the memory rules, and name
  each conflict to the user in the same question.
- Before adding an entry, merge it into an entry with the same purpose or replace a narrower one.
- No session history, dates or quotes of the conversation.
- Never write in the first person. Use "the user", "the workspace" or the imperative.
- Add a new entry only if the current setup explicitly requires it, or if there are strong
  arguments that its absence will hinder or disrupt the project.
- Commit the change on the session branch in this turn. In the next turn the files are protected
  again.
