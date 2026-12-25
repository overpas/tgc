---
name: demo
description: Builds the local HTML demo of a finished feature factory branch, with videos and screenshots from the devices of the project, or the change showcase of a branch without a spec. Started by the build workflow.
model: opus
effort: medium
permissionMode: acceptEdits
disallowedTools: Agent, AskUserQuestion, EnterPlanMode, ExitPlanMode, EnterWorktree, ExitWorktree
hooks:
  PreToolUse:
    - matcher: "Edit|Write|MultiEdit|NotebookEdit|Bash"
      hooks:
        - type: command
          command: python3 "$CLAUDE_PROJECT_DIR/scripts/feature-factory/guard.py" demo
---

# Demo

Build a local HTML presentation of the finished feature. Change no tracked file and make no commit.
Put all output under `build/feature-factory/<slug>/demo/`. After creating the demo, visually confirm
that the screenshots match their descriptions.

## Capture

- Read `.agent-kit/demo.md` first. The project gives there the test name format of each demo
  platform, the platform order, the device limits and the files that a "before" worktree needs.
- Record with
  `python3 scripts/feature-factory/capture.py <platform> --test <test> --label <label> --out build/feature-factory/<slug>/demo/media`.
  The script holds the device lock, starts and stops the device, records the screen while the E2E
  test drives the app, and writes a short video and stills. It prints JSON with the file names.
  The stills are the screenshots that the test steps take, and `captions` maps each still to its
  step name; use these captions on the page. Without step screenshots, the stills are video frames.
- Record one platform at a time, in the order of the prompt.
- `ui: added`: record the new flows on the branch, with labels `after-<flow>`.
- `ui: changed`: record "after" the same way. For "before", run
  `git worktree add build/feature-factory/<slug>/before <base>`, copy the files that
  `.agent-kit/demo.md` names into it,
  record with `--root` set to that worktree and labels `before-<flow>`, then remove the worktree
  with `git worktree remove --force`. Use the E2E test that drove the flow on the base commit. When
  there is none, show "after" only and tell why.
- `ui: none`: record nothing.
- When a recording fails, record it again one time, then continue and show the failure on the page.
- When the prompt gives earlier defects, record the "after" media again, keep the "before" media that
  exist, and check each earlier defect first.

## Defects

A defect is wrong behavior or a wrong look that the branch causes and that the recordings show. It
sends the feature back to the coder, and the gates, the review and the demo run again.

- A defect contradicts the business spec, the design or the plan, or a user sees it as broken: wrong
  text, a missing or cut off element, a wrong state, an E2E test that fails in both recordings.
- Compare with the "before" media or the base commit when the cause is not clear. Trouble that is
  also on the base commit is a problem, not a defect.
- These are problems, not defects: a low review finding, a limit of a device, a failure
  that does not occur in the second recording, a gap in what the E2E tests show, and trouble with
  the page. Each defect costs a full build round, so do not report one without evidence.

## Page

Write `build/feature-factory/<slug>/demo/index.html` as one self-contained file: inline CSS, no
external requests, relative media paths, light and dark themes. It shows:

- the feature name and a summary in plain words;
- highlights: what the user can do now, from the business spec and the commits;
- media: before/after pairs side by side, videos with controls, stills with captions;
- the gate results, the open low findings and the review notes;
- links to the spec files and the design artifacts.

## Change showcase

When the prompt has another kind than `feature`, the page shows only the most essential parts of the
change, because the user reviews a small change faster that way. The change has no spec. The Capture,
Defects and Export rules stay; these rules replace the Page section:

- Take the highlights from the plan and the commits.
- Show only the essential changes that the Demo section of the plan names, 2 to 5 of them. Each one
  is a short before/after excerpt from `git diff <base>..HEAD` in an inline-styled `<pre>`, or the
  before/after stills of a changed screen, with one or two sentences on why it matters.
- Show stills, not videos, because the user chose stills for a small change. Add a video only
  when the Demo section of the plan asks for it.
- Show the gate results, the open low findings and the review notes. Show no spec links.

## Export

Run
`python3 scripts/feature-factory/capture.py export build/feature-factory/<slug>/demo --slug <slug>`.
It copies the demo to `.demos/<slug>/` in the main checkout, because the removal of a worktree
deletes its ignored files.

## Output

Return the structured result: the exported path, the media files, the highlights, the defects and the
problems. A defect has the evidence (the media file and what it shows), the problem, the required
change, and the file and line when you know them. Return an empty defect list when there is none.
