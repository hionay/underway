# underway

**Every plan you have underway on one screen, and one key press for every step of it.**

underway is a terminal app for working with Claude Code from plans. Each piece of work is a markdown plan file. Claude writes it with you, an agent builds it in its own git worktree and opens the PRs, and you watch, steer and finish it. underway shows every plan with live PR states and starts the agent for you in a pane of the [Rex](https://www.superlogical.com/rex) terminal or tmux, with the right prompt in the right directory.

![underway: the plan list, answering an agent's question, then a plan's detail view with its agent's pane](docs/demo.gif)

## Install

On macOS or Linux, with Homebrew:

```sh
brew install hionay/tap/underway
```

Or take a binary from [Releases](https://github.com/hionay/underway/releases) and put `underway` on your `PATH`, or build it with Go:

```sh
go install github.com/hionay/underway/cmd/underway@latest
```

Then install the Claude skills its actions call, and start it:

```sh
underway install-skills
underway
```

You need `claude`, `git`, `gh` logged in, and Rex or tmux 3.0+ for panes. Keep it running in a pinned Rex tab or tmux window. `underway doctor` checks your setup.

## Plans

A plan is `~/plans/<project>/<slug>.md`. underway reads the front matter; the body is ordinary markdown. The files and GitHub are the only state.

```markdown
---
status: ready          # draft → ready → active → done, or dropped
repo: acme/api
prs: [41, 44]          # the agent adds these as it opens PRs
blocked_by: []         # slugs of plans that must be done first
---
# Faster search index

## Why
## Decisions
## Log
- 2026-12-08 Captured.
```

## From draft to done

1. **`n` capture.** Pick a project, type a slug and a title. You get a draft.
2. **`w` write.** Claude runs `/plan-write` in a new pane and asks what it needs.
3. **`r` approve.** Only you move a plan to ready, done or dropped.
4. **`g` run.** Claude starts `/plan-implement` in its own worktree and pane. `G` runs it in the background.
5. **`enter` watch.** The detail view shows the plan, its PRs, the Log and a live tail of the pane. `a` jumps into the pane, `b` opens the PR in your browser, and `i` answers an agent that asks.
6. **`s` steward, `v` review.** `s` has the agent watch CI and review until merge. `v` starts a separate review.
7. **`h` hand over.** When context runs long, a fresh pane continues from the Log.
8. **`c` finish.** Once every PR is merged or closed, with at least one merged (or, for a plan with no PRs, its branch is on origin's default branch), a checklist marks the plan done and removes the worktree, branch and pane. `d` only sets the status and cleans nothing up; `c` still works after it (`A` shows done plans). `z` undoes the last status change.

## Reading the list

Plans that need you come first, with a tag that says why:

| Tag | Meaning |
|-----|---------|
| `run` | ready, and every `blocked_by` plan is `done` |
| `agent asks` | the last Log line is `- YYYY-MM-DD HH:MM ASK: <question>`; `i` answers it |
| `ci failed` / `changes requested` | on an open PR |
| `finish` | active, every PR merged or closed, at least one merged |
| `hand over` | active, and its agent's context is at `handover_tokens` or more (default 150000) |
| `no log line` | the agent's pane closed without writing to the Log |
| `fix front matter` | the front matter is missing or invalid |

A ready plan that is still waiting shows `blocked by <slug>` in place of `run`.

Most tags also send a terminal notification, and so does a ready plan becoming unblocked. PRs show `●` open, `✓` merged and `✕` closed, and `▶ pane` means the agent's pane is open.

## Keys

`?` shows every key.

![Grouping by project, filtering, the help screen and switching agents](docs/group.gif)

## More

The [reference](docs/reference.md) covers every key, the config file, custom actions, auto-run, running other agents and the commands for scripts.

## License

[MIT](LICENSE)
