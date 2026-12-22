# Shared setup for the demo tapes: the demo plans, fake gh and rex, and a fresh config.
Require go
Set Shell "bash"
Set FontSize 20
Set Width 1300
Set Height 800
Set Padding 32
Set Theme "Catppuccin Mocha"
Set TypingSpeed 80ms

Hide
Type `export PATH="$PWD/docs/demo/bin:$PATH" XDG_CONFIG_HOME="$(mktemp -d)" REX_BLOCK=demo` Enter
# a copy: answering a question writes to the plan
Type `export PLANS_DIR="$XDG_CONFIG_HOME/plans" && cp -R docs/demo/plans "$PLANS_DIR"` Enter
Type `mkdir -p "$XDG_CONFIG_HOME/underway" && printf 'auto_run = 2\n[agents.agy]\ncmd = ["agy"]\n' > "$XDG_CONFIG_HOME/underway/config.toml"` Enter
Type `go build -o "$XDG_CONFIG_HOME/pd" ./cmd/underway && clear && "$XDG_CONFIG_HOME/pd"` Enter
Sleep 4s
Up 6
Sleep 300ms
Show
