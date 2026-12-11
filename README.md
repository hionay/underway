# plandeck

**One screen for every plan you're working on, and one key press for every step of it.**

plandeck is a terminal app for working with Claude Code from plans. Each piece of work is a markdown plan file. Claude writes it with you, an agent builds it in its own git worktree and opens the PRs, and you watch, steer and close it. plandeck shows every plan with live PR states and starts Claude for you in a Rex or tmux pane, with the right prompt in the right directory.

![plandeck: the plan list, then a plan's detail view with its agent's pane](docs/demo.gif)

## Install

```sh
go install github.com/hionay/plandeck/cmd/plandeck@latest
plandeck install-skills
plandeck
```

You need macOS, Rex or tmux 3.0+ for panes, `claude`, `gh` logged in, and `git`. `install-skills` copies the skills plandeck's actions call (`plan-implement`, `plan-write`, `plan-retro`) into `~/.claude/skills`, and keeps any you've changed unless you pass `-f`, which also writes through symlinks. A kept `plan-write` or `plan-retro` of your own must take a plan path or the plans folder as its argument. `/plan-write` uses the superpowers plugin's brainstorming and writing-plans skills when you have them. Outside Rex and tmux, Claude takes over the terminal until it exits. Without `gh`, PRs show `?`.

Keep it running in a pinned Rex tab or tmux window. The first time you launch something for a project, plandeck asks for the project's checkout and remembers it.

## Plans

A plan is `~/plans/<project>/<slug>.md`. The app reads the front matter; the body is ordinary markdown.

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

The files and GitHub are the only state. Edits show up within a few seconds; open PRs are rechecked every minute.

## From draft to done

1. **`n` capture.** Pick a project, type a slug, a title and an optional idea for `## Why`. You get a draft.
2. **`w` write.** Claude runs `/plan-write` in a new pane and asks what it needs. `e` opens the file in `$EDITOR`.
3. **`r` approve.** Only you mark a plan ready, done or dropped.
4. **`g` run.** plandeck checks the plan isn't blocked and the checkout matches `repo`, asks for extra Claude args (such as `--model sonnet`), then starts `claude -w <slug>` with `/plan-implement` in a pane labelled `<project>/<slug>`, or continues if the worktree exists. `G` runs it in the background.
5. **`enter` watch.** The detail view shows the plan, its PRs, the last Log lines and a live tail of the pane. `a` jumps into the pane.
6. **`s` / `v` shepherd.** `s` sends `/steward` so the agent watches CI and review until merge. `v` starts a separate review pass.
7. **`h` hand over.** When context runs long, the agent writes a Log line and stops; plandeck starts a fresh pane that continues from it.
8. **`c` close.** Once every PR is merged, a checklist marks the plan done, removes the worktree and branch, and closes the pane. It shows each command and runs it on `enter`; `esc` leaves. It stops at the first failure and never forces.

On the 1st of the month the header says `m retro due`.

## Reading the list

Plans that need you come first, then the most recently touched. The tag on the right says why (drafts never get one):

| Tag | Meaning |
|-----|---------|
| `run` | ready and not blocked |
| `agent asks` | ready or active, and the last Log line is `- YYYY-MM-DD ASK: <question>` |
| `ci failed` / `changes requested` | on an open PR |
| `close` | active, and every PR is merged |
| `no log line` | the agent's pane closed without writing to the Log |
| `fix front matter` | the front matter is missing or invalid |

`/plan-implement` tells the agent to write the `ASK:` line when it's stuck, to add its PRs to `prs`, and to end each session with a Log line.

A plan that turns `agent asks`, `ci failed`, `changes requested`, `no log line` or `close` sends a terminal notification. PRs show `●` open, `✓` merged, `✕` closed, plus `✗ci` / `…ci` and `changes` / `approved` on open ones. `▶ pane` means the agent's pane is open. A PR written as `owner/repo#n` is looked up in that repo. If `gh` fails, the last known state stays and the header shows its age.


## Keys

![Grouping by project, filtering, the help screen and switching agents](docs/group.gif)

| Key | What it does |
|-----|--------------|
| `j` `k` / wheel | move |
| `/` | filter |
| `enter` / click | detail view (click selects, a second click opens) |
| `n` `e` `w` | new draft, edit, write with Claude |
| `r` `d` `x` `u` | set ready, done, dropped, draft |
| `g` `G` | run in a pane, in the background |
| `a` `s` `v` `h` | focus pane, steward, review, hand over |
| `c` | close checklist |
| `m` | monthly retro |
| `o` | group by project or status |
| `p` | hide the preview (140+ columns) |
| `A` | show done and dropped |
| `R` | refresh |
| `tab` | switch agent |
| `?` | all keys |

Plan keys also work in the detail view, where `ctrl+u` / `ctrl+d` scroll. `r` `d` `x` `u` ask first. Shift-drag selects text (Option-drag in some macOS terminals).

## Config

`~/.config/plandeck/config.toml` is created on first run. `w`, `s`, `v` and `m` are prompt actions; change them or add your own:

```toml
plans_dir = "~/plans"       # PLANS_DIR wins
auto_run = 2                # start ready plans on their own; 0 is off

[[actions]]
key = "t"
name = "tests"
where = "agent-pane"        # or "new-pane"
prompt = "Run the tests for {path} and fix what fails."

[projects]                  # filled in by the folder picker; fix paths here
api = "~/src/api"
```

`agent-pane` sends the prompt into the plan's running pane; `new-pane` starts a fresh Claude in the plan's worktree, or its checkout. `{slug}` and `{path}` come from the selected plan, `{plans}` is the plans folder. An action on `w`, `s`, `v` or `m` overrides the fields it sets on the built-in one (`key = "w"` with `model = "opus"` is enough); `j k l f q / ? n e r d x u g G a R A c h p` are taken. New-pane actions accept `effort` and `model`.

With `auto_run` set, plandeck open in Rex or tmux starts Claude in a pane for each `ready` plan whose blockers are done, that has a saved checkout and no worktree yet, while fewer than that many plan panes are open. It starts at most one plan every 3 seconds. A plan that already has a worktree ran and stopped, so it is never restarted. Each plan is tried once per session: one that started, or whose check or start failed, is skipped until plandeck restarts. The header shows `auto N/M` and each start sends a notification. Setting a plan `ready` with `r` can start it within seconds.

To run plans with `g` and new-pane actions with another agent CLI, define it and give each action a prompt for it. Auto-run always starts Claude. `tab` switches agents and the header shows any agent other than Claude; each start of the app begins on Claude.

```toml
[agents.agy]
cmd = ["env", "AGY_PROFILE=work", "agy", "-i"]   # the prompt is added last

[[actions]]
key = "v"
name = "review"
where = "new-pane"
prompt = "Review this branch against main for {path}."
[actions.agents]
agy = "Review this branch against main for {path}. Change nothing."
```

Under another agent, actions without a prompt for it are refused. `g` runs the plan under the selected agent: plandeck makes the worktree (`worktree-<slug>`, from the remote default branch) and passes the plan-implement instructions as the prompt. `G` is claude-only, `h` restarts with the agent the pane runs, and `s` needs a prompt for that agent. `effort` goes to every agent, `model` only to Claude.

## For scripts and agents

```sh
plandeck ls [project] [-a]       # one line per plan with PR states; -a adds done and dropped
plandeck new <slug> [title...]   # create a draft, print its path
plandeck install-skills [-f]     # install or update the skills
plandeck doctor                  # check git, gh, claude, Rex or tmux, the skills and the config; exits 1 on a failure
```

The TUI also checks for missing skills at startup and shows `skills missing: plandeck install-skills` in the header when one is not installed. A skill you changed is left alone; `doctor` reports it.

`new` takes the project from the checkout's folder name and `repo` from `origin`, so it works from any worktree. Outside a git repo it uses the current folder's name and leaves `repo` empty.

## Good to know

- `git branch -d` refuses a squash-merged branch. In the close checklist, `s` skips that step.
- Removing a worktree deletes its ignored files too, such as `.env`.
- A handover closes the pane on the plan's next Log change, so don't edit that plan by hand meanwhile.
- If `~/plans` is a git repo, closing commits that plan file. Commit other edits yourself.

## License

[MIT](LICENSE)
