---
name: impact-analysis
description: Assess how much functionality and architecture a change could break if it is merged, and publish the impact report as an artifact. Use when the user calls /impact-analysis or asks for the impact of a branch or a commit range outside the feature-build workflow.
argument-hint: "[<base>] [<head>]"
---

# Impact analysis

The feature-build workflow ends with this analysis. This skill runs it on any range of commits.

## 1. Range

- Head: the second argument, else `HEAD`.
- Base: the first argument, else the merge base of the head with `main` or `develop`, whichever
  merge base is the newer commit. When the user names a branch as the base, use its merge base with
  the head. A two-dot diff against a branch tip that moved also counts the reverse of its new
  commits.
- Slug: the head branch name in lowercase words joined by hyphens, else the short head commit.

## 2. Analysis

Start the `impact-analyst` agent with the base, the head and the slug.

## 3. Publish

- Publish `build/impact-analysis/<slug>/index.html` with the Artifact tool. The page is
  self-contained. Publish a new run of the same slug to the same path, so that its link stays.
- Report the link, the overall level, the levels of the blast radius, the impact and the
  dependencies, the titles of the anomalies, and the problems of the agent.
