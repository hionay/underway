# underway reference

What the [README](../README.md) leaves out: setup details, every key, the config file, auto-run, other agents and the commands for scripts.

## Setup

`underway install-skills` copies the skills underway's actions call (`plan-implement`, `plan-write`, `plan-retro`) into `~/.claude/skills`, and keeps any you've changed unless you pass `-f`, which also writes through symlinks. A kept `plan-write` or `plan-retro` of your own must take a plan path or the plans folder as its argument.

In Rex a new pane splits underway's pane along its longer side: to the right when it is wide, below when it is tall. In tmux it always opens to the right.

Outside Rex and tmux, Claude takes over the terminal until it exits. Without `gh`, PRs show `?`. The first time you launch something for a project, underway asks for the project's checkout and remembers it.

## The workflow in detail

- Edits to plan files show up within a few seconds; PRs that are not merged are rechecked every minute.
- `n` also takes an optional idea for `## Why`. `e` opens the plan in `$EDITOR`.
- `g` checks the plan isn't blocked and the checkout matches `repo`, asks for extra Claude args (such as `--model sonnet`), then starts `claude -w <slug>` with `/plan-implement` in a pane labelled `<project>/<slug>`, or continues if the worktree exists. It refuses while a run started with `G` is still working in that worktree, and names the `claude attach` command for it.
- `a` focuses the agent's pane. When it is in another Rex tab, the Rex app switches to that tab only with Remote Control on (Settings, General); without it the footer names the tab.
- `s` sends `/steward` to the agent's pane.
- The detail view shows the last 10 Log entries, newest first and grouped by day. An entry's first sentence (up to 80 characters) is its headline; the rest is dimmed. Entries written without a time show only their day.
- `i` answers an `ASK:`. The answer is added to the Log as `ANSWER:`, then sent to the plan's pane if it has one.
- `h`: the agent writes a `HANDOVER:` Log line and stops; underway then starts a fresh pane that continues from it. Other Log lines leave the pane open.
- `c` finishes a plan: it sets it done, then removes its worktree and branch and closes its pane. `d` and `x` only set the status, and their popup says so when a worktree or pane would stay. `z` takes the last status change back. `c` also cleans up a plan that is already done or dropped: `A` shows those.
- The `c` checklist shows each command and runs it on `enter`; `esc` leaves. It stops at the first failure and never forces.
- On the 1st of the month the header says `m retro due`.
- `/plan-implement` tells the agent to write the `ASK:` line when it's stuck, to add its PRs to `prs`, and to end each session with a Log line.

## Tags and PR marks

Plans that need you come first, then the most recently touched. Drafts never get a tag. `agent asks` applies to ready and active plans; `hand over` to active ones. A plan that turns `agent asks`, `ci failed`, `changes requested`, `hand over`, `no log line` or `finish` sends a terminal notification.

A `blocked_by` plan counts as finished only when it is `done`: a dropped or missing one still blocks. A ready plan that waits on one shows `blocked by <slug>` on its row, and sends a notification when it gets the `run` tag.

Open PRs also show `✗ci` / `…ci` and `changes` / `approved`. A PR written as `owner/repo#n` is looked up in that repo. If `gh` fails, the last known state stays. A `?` now carries gh's reason (`gh: HTTP 401: ...`, `gh: API rate limit exceeded`, a timeout): the header shows `PRs ? <reason>`, the detail view lists it under the PR line, and `ls --json` has it as `error`. With no failure, the header shows the age of a kept state.

## Context size

Every few seconds underway reads the newest Claude transcript (`projects/<worktree path with every character outside letters, digits and `-` turned into `-`>/*.jsonl` in `CLAUDE_CONFIG_DIR`, or in `~/.claude` without it) of each plan that has an open pane and an existing worktree. The size is the input, cache-creation and cache-read tokens of the last main-thread assistant turn, read from the end of the file (the last 512 KiB, widened up to 8 MiB when one long line, such as a big tool result, fills that window; past that the size is unknown). After a handover the old session's transcript is ignored until the new session writes. It shows as `142k` at the end of the row's second line and as `context 142k / 150k` in the detail view, yellow at or over `handover_tokens`. An active plan at or over it gets the `hand over` tag, which ranks below `changes requested` and above `no log line`. A negative value is an error. Only Claude agents are read. Sessions of actions in a new pane, such as a review, are skipped: underway starts them with a `--session-id` of its own. A `/clear` in such a pane starts a session it can't tell apart.

## Keys

| Key | What it does |
|-----|--------------|
| `j` `k` / wheel | move |
| `/` | filter |
| `enter` / click | detail view (click selects, a second click opens) |
| `n` `e` `w` | new draft, edit, write with Claude |
| `r` `d` `x` `u` | set ready, done, dropped, draft |
| `z` | undo the last of those |
| `g` `G` | run in a pane, in the background |
| `a` `s` `v` `h` | focus pane, steward, review, hand over |
| `c` | finish: set done and clean up, step by step |
| `b` | open the PR in the browser, asking which when there are several |
| `i` | answer the agent's `ASK:` |
| `m` | monthly retro |
| `o` | group by project or status |
| `p` | hide the preview (140+ columns) |
| `A` | show done and dropped |
| `R` | refresh |
| `tab` | switch agent |
| `?` | all keys |

Plan keys also work in the detail view, where `ctrl+u` / `ctrl+d` scroll. `r` `d` `x` `u` ask in a popup first: `y` confirms, any other key cancels. `z` puts the plan back to the exact status it had, `active` included, without asking. It goes one change back, until you quit, and does nothing when the status changed again since or `c` ran on the plan. Shift-drag selects text (Option-drag in some macOS terminals).

## Config

`~/.config/underway/config.toml` is created on first run. `w`, `s`, `v` and `m` are prompt actions; change them or add your own:

```toml
plans_dir = "~/plans"       # PLANS_DIR wins
auto_run = 2                # start ready plans on their own; 0 is off
handover_tokens = 150000    # context size that tags a plan "hand over"; 0 is off

[[actions]]
key = "t"
name = "tests"
where = "agent-pane"        # or "new-pane"
prompt = "Run the tests for {path} and fix what fails."

[projects]                  # filled in by the folder picker; fix paths here
api = "~/src/api"
```

`agent-pane` sends the prompt into the plan's running pane; `new-pane` starts a fresh Claude in the plan's worktree, or its checkout. `{slug}` and `{path}` come from the selected plan, `{plans}` is the plans folder. An action on `w`, `s`, `v` or `m` overrides the fields it sets on the built-in one (`key = "w"` with `model = "opus"` is enough); `j k l f o q / ? n e r d x u z g G a R A c h p i b` are taken. New-pane actions accept `effort` and `model`.

## Auto-run

With `auto_run` set, underway open in Rex or tmux starts Claude in a pane for each `ready` plan whose blockers are done, that has a saved checkout and no worktree yet, while fewer than that many plan panes are open. It starts at most one plan every 3 seconds. A plan that already has a worktree ran and stopped, so it is never restarted. Each plan is tried once per session: one that started, by auto-run or by you, or whose check or start failed, is skipped until underway restarts. The header shows `auto N/M` and each start sends a notification. Setting a plan `ready` with `r` can start it within seconds.

## Other agents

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

Under another agent, actions without a prompt for it are refused. `g` runs the plan under the selected agent: underway makes the worktree (`worktree-<slug>`, from the remote default branch) and passes the plan-implement instructions as the prompt. `G` is claude-only, `h` restarts with the agent the pane runs, and `s` needs a prompt for that agent. `effort` goes to every agent, `model` only to Claude.

## Commands

```sh
underway ls [project] [-a] [--json]  # one line per plan with PR states and what needs you; -a adds done and dropped
underway log <plan> <text...>    # add a line with the date and time to the plan's Log
underway status <plan> <status>  # set draft or active; ready, done and dropped are refused
underway new <slug> [title...]   # create a draft, print its path
underway install-skills [-f]     # install or update the skills
underway doctor                  # check git, gh, claude, Rex or tmux 3.0+, that the `underway` on PATH knows `log` and `status`, the skills, the config, each project path and the plans folder; exits 1 on a failure
underway version                 # print the version (also -v and --version); the TUI shows it in its header
```

`ls` ends a line with `  <- <tag>` when the plan needs you, using the TUI's tags. It can't see panes, so `no log line` never shows there. Any other flag is an error.

`ls --json` prints one array sorted by `rel`, `[]` when empty. Each plan has `project`, `slug`, `path` (absolute), `rel`, `status`, `repo`, `blocked_by`, `prs` (`pr`, `state`, `checks`, `review`), `need` and `last_log`.

`<plan>` in `log` and `status` is a path to a `.md` file, `project/slug`, or a bare slug, with or without `.md` (done and dropped plans included; an ambiguous slug lists the matches). A path must be inside the plans folder or be the file a plan there links to, and a path to a missing file says `no plan file`. `status` only sets `draft` or `active`: `ready`, `done` and `dropped` fail with `<status> is set by you in the TUI (r, d, x)`, so an agent with a shell can't move a plan there. A done or dropped plan can't be changed either.

`doctor` checks that each `[projects]` path is the top of a git checkout (one `project <name>` line each) and that the plans folder exists. A plans folder that isn't a git repo is only noted: `c` skips the plan commit there.

The TUI also checks for missing skills at startup and shows `skills missing: underway install-skills` in the header when one is not installed. A skill you changed is left alone; `doctor` reports it.

`new` takes the project from the checkout's folder name and `repo` from `origin`, so it works from any worktree. Outside a git repo it uses the current folder's name and leaves `repo` empty.

## Good to know

- `git branch -d` refuses a squash-merged branch. In the finish checklist, `s` skips that step.
- A plan with no PRs can finish when its `worktree-<slug>` branch is on `origin/HEAD`. Finishing then deletes the branch with `-D`, after checking that again.
- Removing a worktree deletes its ignored files too, such as `.env`.
- If `~/plans` is a git repo, finishing commits that plan file. Commit other edits yourself.
