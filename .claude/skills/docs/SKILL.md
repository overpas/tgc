---
name: docs
description: Write or correct documentation in this session - check each claim in the code, edit, run the docs lint and the gates, then repeat an independent review until it has no high or medium finding. No plan approval. Use only when the user calls /docs.
argument-hint: "<what to document or correct>"
disable-model-invocation: true
---

# Docs

Take a documentation task to a reviewed, committed branch. The session does the work.

The steps of a run in the session are in
[session-run.md](../feature-factory/references/session-run.md).

## 1. Start

Do "Start" of session-run.md. When the task changes a guideline file of AGENTS.md, the user must
type `/edit-guidelines /docs <task>`, because the guard denies the edit in any other turn. Tell the
user and stop.

## 2. Edit

- Read the doc and the code, the commands and the settings that it describes. Check each claim that
  you write or keep in the changed part, and run each command that is safe to run.
- Obey the "Docs" rules of AGENTS.md. Run `python3 scripts/docs-lint.py <files>` and judge each
  candidate.
- When the doc is right and the code is wrong, do not change the doc to match: report the bug for
  `/fix`.
- Commit with the type `docs`.

## 3. Check

Do "Gates" of session-run.md.

## 4. Review loop

A claim that sounds right gets past its writer, so another agent checks it.

1. Start the `code-reviewer` agent. The prompt gives the task of the user as the intent, the base
   commit, the gate results with their head commit, and the earlier findings with their ids. Ask it
   to check each claim in the diff against the code, and to return its findings with an id, a
   severity, a place, the problem and the required change.
2. Check each finding in the code. Fix it, or write the evidence why it is wrong as a dispute next
   to its id.
3. When you changed a file, commit and do step 3 again.
4. Repeat with the disputes until the review has no high or medium finding. When the same finding is
   open after three reviews, ask the user to decide with AskUserQuestion.

## 5. Finish

Do "Finish" of session-run.md. Put the open low findings in the pull request, or in the report when
there is none.
