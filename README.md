# plandeck

TUI for the plans-and-agents workflow. Reads plan files from `$PLANS_DIR` (default `~/plans`) and shows their GitHub PR states.

```
go install github.com/hionay/plandeck/cmd/plandeck@latest
plandeck                    # the TUI
plandeck ls [project] [-a]  # same output as the `plans` shell function
```

Keys: `j`/`k` move, `/` filter, `enter` detail, `R` refresh, `A` show done and dropped, `?` help, `q` quit.

Needs `gh` on PATH for PR states; without it they show `?`. macOS only.
