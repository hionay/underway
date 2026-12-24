---
name: plan-implement
description: Implement a ready plan from underway, keeping its front matter and Log current.
disable-model-invocation: true
argument-hint: <plan path>
---

# Plan implement

Implement the plan `$ARGUMENTS`. underway started you in the plan's own git worktree and reads the plan file to show progress, so keep it current.

1. **Read the plan** in full. Its `status` must be `ready` or `active`; for any other status, stop and say which one it has. If `## Log` shows work already done, continue from its last line instead of starting over.
2. **Check what landed.** Before splitting the work into PRs, look at `gh pr list --state merged --limit 10` and `git log` so you don't redo merged work.
3. **Build it** as the plan says: one logical change per PR, in the order of `## PRs` if the plan has one. Run the plan's `## Verify` commands before opening each PR or pushing.
   If the plan says to push to the default branch instead of opening PRs, push from the worktree with `git push origin HEAD:<default branch>` (rebase onto it first if it moved), so the branch tip is the pushed commit.
   If a PR needs an earlier one merged first, open the earlier one, add a Log line saying the next PR waits for that merge, and stop. The next session continues after the merge.
4. **Keep the plan current.** In the plan file, change only the front matter and `## Log`. Log lines always go at the end of `## Log`; underway reads only the last one.
   - Opening a PR: add its number to `prs` (`owner/repo#n` for a PR in another repo), then run `underway status <plan path> active`. Pushing to the default branch with no PR: run `underway status <plan path> active`.
   - Before you stop, for any reason: run `underway log <plan path> "<what happened>. <what is left>"`, which adds the line, with the date and time, to `## Log`. The first sentence is the entry's headline in underway: under 80 characters, saying what happened. After it, write only what the next session needs; leave out what the PR or the commits already say. underway continues from that line next time and flags a closed pane without one.
   - Stuck on a decision only the user can make: run `underway log <plan path> "ASK: <question>"` and stop. After they answer, log a line with the answer before going on, unless the Log already has it as `ANSWER:`.
   - Never set `ready`, `done` or `dropped`. Those are the user's.
5. **Stop** once every PR is open, or the work is pushed to the default branch, with a Log line saying so. With PRs open, underway's `s` then starts `/steward` in this session to watch CI and review.

When your context runs long, write the Log line with the state and next steps, then stop. A fresh session continues from it.
