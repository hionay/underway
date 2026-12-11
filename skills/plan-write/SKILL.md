---
name: plan-write
description: Turn a draft plan from underway into a plan an agent can run without questions.
disable-model-invocation: true
argument-hint: <plan path or slug>
---

# Plan write

Turn the draft plan `$ARGUMENTS` into a plan another agent can run start to finish without asking a design question.

1. **Find the file.** A path is used as is. For a slug, find `<project>/<slug>.md` in the output of `underway ls -a`; those paths are under the plans folder (`PLANS_DIR`, else `plans_dir` in `~/.config/underway/config.toml`, else `~/plans`). Its `status` must be `draft`; for any other status, stop and say which one it has. Read it and everything it links: issues (`gh issue view`), PRs, threads, and the plans in `blocked_by`.
2. **Investigate.** Read the code the change touches until you can name every file, caller and test it reaches.
3. **Settle the design.** Use `superpowers:brainstorming` if it is installed; otherwise ask the user one question at a time. Every open question gets an answer, from the user or from the code.
4. **Write the plan**, with `superpowers:writing-plans` if it is installed. This file is the only output: keep the front matter, and skip any docs/ files, commits or execution handoff those skills would make. Fill these sections:
   - `## Why`: the problem, with links.
   - `## Decisions`: every choice, each with its reason.
   - `## PRs`: one logical change each, in merge order, marking which can run in parallel. More than four PRs: propose splitting the plan.
   - `## Verify`: commands that prove it works. For a bug, the command that shows it first.
   - the tasks, each naming the files it touches.
5. **Stop** once the file is written: add `- YYYY-MM-DD Wrote the plan.` to `## Log` and tell the user it is ready for their read. Never set `status` yourself.

Done when an agent holding only this file and the repo could open every PR in `## PRs` without asking anything.
