# plandeck

TUI for the plans-and-agents workflow. Reads plan files from `$PLANS_DIR` (default `~/plans`), shows their GitHub PR states, and starts Claude in Rex panes for every lifecycle step, from draft to close.

```
go install github.com/hionay/plandeck/cmd/plandeck@latest
plandeck                     # the TUI
plandeck ls [project] [-a]   # same output as the `plans` shell function
plandeck new <slug> [title]  # create a draft, print its path (same as `plan`)
```

## The list

```
active   2026-12-02 web/checkout.md #41:OPEN ✗ci  → ci failed
ready    2026-11-20 api/rate-limits.md  → run
draft    2026-12-08 api/search.md
active   2026-11-28 web/auth.md #39:OPEN …ci approved o/infra#7:MERGED
```

Plans that need you come first, newest first after that, and the `→` tag says why: `fix front matter`, `close` (every PR merged), `ci failed`, `changes requested`, or `run` (ready and not blocked). Drafts never get a tag. PR marks: `✗ci` failed checks, `…ci` running, `changes` or `approved` from review. A PR written as `owner/repo#n` is looked up in that repo. While a filter is active the order stays put. `plandeck ls` keeps its alphabetical order.

## Keys

| Key | Action |
|-----|--------|
| `j` `k`, `/` | move, filter |
| `enter` | detail: Why, Decisions, PR states, Log tail, live pane tail |
| `n` | new draft |
| `e` | edit the plan in `$EDITOR` |
| `r` / `d` / `x` | set `ready` / `done` / `dropped`, with confirm |
| `w` | write: `/plan-write <slug>` in a new pane |
| `g` / `G` | run or continue in a pane / in the background |
| `a` | focus the plan's pane |
| `s` | steward: `/steward` sent into the plan's pane |
| `v` | review: one `code-reviewer` pass in a new pane |
| `h` | handover: the agent writes a Log line, its pane closes, a fresh pane continues |
| `m` | monthly retro: `/plan-retro` in a new pane (the title nudges on the 1st) |
| `c` | close: set done, remove worktree, delete branch, close pane, one confirmed step at a time |
| `R`, `A`, `?`, `q` | refresh, show done and dropped, help, quit |

Close never forces: a dirty worktree or an unmerged branch stops the checklist at that step, and nothing after it runs. Setting done needs every PR `MERGED`. A squash-merged branch fails `git branch -d`, so the checklist stops there with the pane still open; delete that branch by hand.

## Config

`~/.config/plandeck/config.toml`, created on first run. `plans_dir`, a `[projects]` table of project name to main checkout (the app asks for the folder the first time and saves it), and `[[actions]]` prompt actions. An action with a built-in key (`w` `s` `v` `m`) replaces it; a new key adds one:

```toml
[[actions]]
key = "t"
name = "test"
where = "agent-pane"   # send into the plan's pane; "new-pane" starts claude in its worktree or checkout
prompt = "run the tests for {path} and fix failures"
effort = "high"        # optional, new-pane only
model = "sonnet"       # optional, new-pane only
```

Needs `gh` on PATH for PR states (without it they show `?`), `rex` for panes (outside Rex, `claude` takes the terminal until it exits), and `claude`. macOS only.
