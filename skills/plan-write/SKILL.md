---
name: plan-write
description: Turn a draft plan from underway into a plan an agent can run without questions.
disable-model-invocation: true
argument-hint: <plan path or slug>
---

# Plan write

Turn the draft plan `$ARGUMENTS` into a plan another agent can run start to finish without asking a design question.

1. **Find the file.** A path is used as is. For a slug, find `<project>/<slug>.md` in the output of `underway ls -a`; those paths are under the plans folder (`PLANS_DIR`, else `plans_dir` in `~/.config/underway/config.toml`, else `~/plans`). Its `status` must be `draft`; for any other status, stop and say which one it has. Read it and what it links: issues (`gh issue view`), PRs, and the plans in `blocked_by`.
2. **Investigate in one subagent.** Dispatch one `Explore` agent with `model: "sonnet"`. Give it the plan's goal and ask for every file, caller, test and fixture the change reaches, as `path:line` with one line each on why. Read yourself only the lines a decision hinges on.
3. **Settle the design.** Answer from the code what the code can answer. Ask the user the rest one at a time with AskUserQuestion, recommended option first. Don't load brainstorming or writing-plans skills.
4. **Write the plan.** This file is the only output: keep the front matter; no docs/ files, commits or execution handoff. Scale it to the change (under ~100 changed lines: `## Why`, `## Decisions`, a short checklist). Otherwise fill:
   - `## Why`: the problem, with links.
   - `## Decisions`: every choice, each with its reason.
   - `## PRs`: one logical change each, in merge order, marking which can run in parallel. More than four PRs: propose splitting the plan.
   - `## Verify`: commands that prove it works. For a bug, the command that shows it first.
   - the tasks, each naming the files it touches.
5. **Stop** once the file is written: add `- YYYY-MM-DD Wrote the plan.` to `## Log` and tell the user it is ready for their read. Never set `status` yourself.

Done when an agent holding only this file and the repo could open every PR in `## PRs` without asking anything.
