# plandeck

**One screen for every plan you're working on, and one key press for every step of it.**

plandeck is a terminal app for working with Claude Code from plans. Each piece of work starts as a markdown plan file. Claude writes it with you, a Claude agent builds it in its own git worktree and opens the PRs, and you watch, steer and close it. plandeck shows all of those plans with live PR states, and it starts Claude for you with the right prompt, in the right directory, in a Rex pane next to the app.

You don't type shell commands or slash commands. The only typing left is talking to Claude inside its pane.

```
  plandeck                                                2 need you · 4 plans
  ╭─ ACTIVE 2 ───────────────────────────────────────────────────────────────╮
  │ Checkout retries                                               ci failed │
  │ web/checkout-retries    1d ago  #39 ● ✗ci                                │
  │                                                                          │
  │ Faster search index                                                      │
  │ api/search-index         today  2 merged  #44 ● …ci approved  ▶ pane     │
  ╰──────────────────────────────────────────────────────────────────────────╯
  ╭─ READY 1 ────────────────────────────────────────────────────────────────╮
  │ Billing export to CSV                                                run │
  │ api/billing-export      2w ago                                           │
  ╰──────────────────────────────────────────────────────────────────────────╯
  ╭─ DRAFT 1 ────────────────────────────────────────────────────────────────╮
  │ Onboarding checklist                                                     │
  │ web/onboarding          3d ago                                           │
  ╰──────────────────────────────────────────────────────────────────────────╯

  enter detail · g continue · v review · c close             ? help · q quit
```

## How it works

A plan is a file in `~/plans/<project>/<slug>.md`. Its front matter holds the state the app reads; the body is ordinary markdown.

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

There's no database and no cache. The plan files and GitHub are the only state, so anything you or an agent change shows up within a few seconds, open detail view included. Open PRs are checked again every minute, and `R` refetches everything. When a `gh` call fails, the last known state stays and the header says how old it is (`PRs 8m old`).

Plans that need you come first, then the most recently touched (the date of the last Log line), and the tag at the right of the title says why: `fix front matter`, `agent asks`, `close` (every PR merged), `ci failed`, `changes requested`, `no log line`, or `run` (ready and not blocked). Drafts never get a tag. When a plan changes into `agent asks`, `ci failed`, `changes requested`, `no log line` or `close` while plandeck runs, it sends a terminal notification (OSC 9, `plandeck: <project>/<slug>: <tag>`); what was already true at startup stays quiet.

`agent asks` means the last line of a ready or active plan's `## Log` is `- YYYY-MM-DD ASK: <question>`. It goes away once any later Log line is written. For agents to use it, add something like this to the Plans section of your CLAUDE.md: "Stuck on a decision only I can make: add `- YYYY-MM-DD ASK: <question>` to the plan's Log and stop. After I answer, add a Log line with the answer before going on."

`no log line` means the plan's agent pane (labelled `<project>/<slug>`) closed and the plan's last Log line is still the one it had when plandeck first saw the pane. It goes away when a Log line is written or the pane comes back. plandeck keeps this in memory only, so a restart forgets it. A row counts merged PRs (`2 merged`) and lists the rest; closed ones show only in the detail view, which lists every PR. Each PR shows `●` open, `✓` merged or `✕` closed; on open PRs `✗ci` means failed checks, `…ci` running checks, and `changes` or `approved` the review decision. The owner is left out when it's the plan repo's owner. A PR written as `owner/repo#n` is looked up in that repo. While you type a filter the order stays put.

A plan moves through these steps, and every arrow is a key in the app:

```mermaid
flowchart LR
    N["n<br/>new draft"] --> W["w<br/>Claude writes it with you"]
    W --> R["r<br/>mark ready"]
    R --> G["g<br/>agent builds it in a worktree"]
    G --> S["s / v<br/>steward the PR, review it"]
    S --> H["h<br/>hand over to a fresh session"]
    H --> S
    S --> C["c<br/>close: done, clean up"]
```

## A plan from start to finish

1. **Capture it.** Press `n`, pick the project, type a slug, a title and, if you like, the idea behind it, which goes under `## Why`. You get a draft in `~/plans/<project>/`.
2. **Write it.** Press `w`. A new pane opens with `claude "/plan-write <slug>"`, and Claude asks you what it needs before filling in Why, Decisions and the PR split. Press `e` whenever you want the file in `$EDITOR`.
3. **Approve it.** Press `r` to set it `ready`. Only you do this: agents never mark a plan ready, done or dropped.
4. **Run it.** Press `g`. plandeck checks the plan first (it must be ready, nothing in `blocked_by` can still be open, and the checkout's `origin` must match `repo`), asks for extra Claude args such as `--model sonnet`, then opens a pane labelled `<project>/<slug>` running `claude "implement <plan>" -w <slug>`. `G` runs the same thing in the background instead.
5. **Watch it.** The row shows `▶ pane` while the agent runs, and each PR's state fills in as GitHub answers. Press `enter` for the detail view: the plan's Why and Decisions, its PRs, the last Log lines, and a live tail of the agent's pane. Press `a` to jump into the pane and talk to it.
6. **Shepherd the PR.** Press `s` to send `/steward` into the agent's pane, so the session that opened the PR watches CI and review comments until it merges. Press `v` for a separate `code-reviewer` pass in a fresh pane.
7. **Hand over when context runs long.** Press `h`. The agent is asked to write one Log line with what's done and what's left, then stop. When that line appears, plandeck closes the pane and starts a fresh one that continues from it.
8. **Close it.** Once every PR is merged, press `c`. A checklist shows each step with the exact command before it runs:

   ```
   Close api/search-index.md

   ✓ set status: done in api/search-index.md
   > git -C ~/code/api worktree remove .claude/worktrees/search-index
     git -C ~/code/api branch -d worktree-search-index
     rex block close block:7

   enter run the > step · esc leave
   ```

   Each step runs when you press `enter`, and the checklist stops at the first failure. Nothing is forced: a worktree with uncommitted changes or a branch with unmerged commits is reported and left alone.

On the 1st of the month the list title reminds you to press `m`, which runs `/plan-retro` in a new pane.

## Install

```sh
go install github.com/hionay/plandeck/cmd/plandeck@latest
plandeck
```

Keep it running in a pinned Rex tab so you never have to start it again.

You need:

- **macOS** and **Rex** for panes. Outside Rex, plandeck still works: Claude takes over the terminal until it exits, then the app comes back.
- **`claude`** (Claude Code), with the `plan-write`, `plan-retro` and `steward` skills the prompts call.
- **`gh`**, logged in, for PR states. Without it, PRs show `?` and everything else works.
- **`git`**.

The first time you launch something for a project, plandeck asks you to pick the project's main checkout in a folder picker, checks that its `origin` matches the plan's `repo`, and remembers it.

## Keys

| Key | What it does |
|-----|--------------|
| `j` `k` | move |
| `/` | filter |
| `enter` | detail view, with a live tail of the agent's pane |
| `n` | new draft |
| `e` | open the plan in `$EDITOR` |
| `w` | write the plan with Claude (`/plan-write`) |
| `r` `d` `x` `u` | set ready, done, dropped or back to draft (asks first) |
| `g` | run, or continue if the worktree exists, in a pane |
| `G` | run in the background |
| `a` | focus the agent's pane |
| `s` | steward: send `/steward` to the agent |
| `v` | review the branch in a new pane |
| `h` | hand over to a fresh session |
| `m` | monthly retro |
| `tab` | switch the agent for new-pane actions (`claude`, then your `[agents]`) |
| `c` | close checklist |
| `R` | refresh plans, PRs and panes |
| `A` | show done and dropped plans too |
| `p` | hide or show the preview beside the list (terminals 140+ columns wide) |
| `o` | group the list by project or by status |
| `?` | all keys (esc closes) |
| `q` | quit |

The plan keys (`g` `G` `a` `c` `h` `e` `r` `d` `x` `u`, your actions and `tab`) also work in the detail view, on the open plan. There `ctrl+u` and `ctrl+d` scroll half a page. The bottom line shows the keys that fit the selected plan's status; `?` lists them all.

The mouse works too: the wheel moves the selection (or scrolls the detail view and help), a click selects a row, and a click on the selected row opens it. To select text while plandeck reads the mouse, hold Option (macOS) or Shift while dragging, whichever your terminal uses.

## Your own actions

The `w`, `s`, `v` and `m` keys are prompt actions, defined as data. You can change them or add your own in `~/.config/plandeck/config.toml`, which is created on first run:

```toml
plans_dir = "~/plans"       # PLANS_DIR wins when it's set

[projects]                  # filled in by the folder picker
api = "/Users/you/code/api"

[[actions]]
key = "t"
name = "tests"
where = "agent-pane"        # send into the running agent's pane
prompt = "Run the tests for {path} and fix what fails."

[[actions]]
key = "w"                   # same key as a built-in: replaces it
name = "write"
where = "new-pane"          # start a fresh claude in the plan's worktree, or its checkout
prompt = "/plan-write {slug}"
effort = "high"
model = "opus"
```

`{slug}` and `{path}` are filled in from the selected plan. When a new slash command joins your workflow, it's one `[[actions]]` entry, not a code change.

### Other agents

New-pane actions can start another agent CLI instead of Claude. Define it under `[agents]` and give each action you want to run there a prompt for it:

```toml
[agents.agy]
cmd = ["env", "GOOGLE_CLOUD_PROJECT=my-project", "agy", "-i"]   # the prompt is added last

[[actions]]
key = "v"
name = "review"
where = "new-pane"
prompt = "Review this branch against main for {path}: run one code-reviewer pass and report the findings. Do not fix anything."
[actions.agents]
agy = "Review this branch against main for {path}: read the plan, run git diff main...HEAD, and report findings ranked by severity. Change nothing."
```

`tab` cycles the agent and the list title shows it (`plandeck · agy`). Every start of the app begins on `claude`. Under another agent, an action without a prompt for that agent is refused rather than run with Claude, and `g`, `G` and `h` are refused too: they need `claude -w` and your CLAUDE.md plan rules. `s` and other `agent-pane` actions send into whatever is running in the pane. `effort` is passed to every agent, `model` only to Claude, and the pane is labelled `<project>/<slug>:<action>@<agent>`.

## For scripts and agents

Two commands work without the app, for shells, hooks and agents:

```sh
plandeck ls [project] [-a]       # one line per plan with PR states; -a includes done and dropped
plandeck new <slug> [title...]   # create a draft for the current repo or folder, print its path
```

`plandeck new` takes the project name from the checkout's directory and `repo` from its `origin`, so an agent can run it from any worktree. Outside a git repo it uses the current folder's name and leaves `repo` empty, so for a new idea you can `mkdir todo && cd todo && plandeck new mvp` and `git init` there later.

## Good to know

- **Squash merges:** `git branch -d` refuses a squash-merged branch, so the close checklist stops at that step. Press `s` to skip it and go on to the pane close, then delete that branch yourself.
- **Ignored files:** removing a worktree also deletes its gitignored files, such as a local `.env`.
- **Handover timing:** the pane closes on the first change to the plan's Log. Avoid editing that plan by hand while a handover is waiting.
- **Plan edits are committed only on close:** if `~/plans` is a git repo, the close checklist commits that plan file (and only it). Commit other edits yourself.
